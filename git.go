package main

import (
	"bytes"
	"errors"
	"hash/fnv"
	"os/exec"
	"path"
	"strings"
	"sync"
	"time"
)

// Entry is a single path reported by `git status` as differing from HEAD.
// X is the index-vs-HEAD status, Y the worktree-vs-index status; "??" means
// untracked. Orig is set for renames and copies.
type Entry struct {
	X, Y byte
	Orig string
}

func (e Entry) Untracked() bool { return e.X == '?' }
func (e Entry) Deleted() bool   { return e.X == 'D' || e.Y == 'D' }

// Code is the single-letter badge shown next to a path.
func (e Entry) Code() string {
	switch {
	case e.Untracked():
		return "?"
	case e.Deleted():
		return "D"
	case e.X == 'R' || e.X == 'C':
		return "R"
	case e.X == 'A':
		return "A"
	}
	if e.Y != ' ' && e.Y != 0 {
		return string(e.Y)
	}
	return string(e.X)
}

func (e Entry) Label() string {
	switch e.Code() {
	case "?":
		return "untracked"
	case "D":
		return "deleted"
	case "R":
		return "renamed"
	case "A":
		return "added"
	case "M":
		return "modified"
	}
	return "changed"
}

// Staged reports whether the change is (at least partly) in the index.
func (e Entry) Staged() bool {
	return !e.Untracked() && e.X != ' ' && e.X != 0
}

// Status is a snapshot of the worktree against HEAD. Paths are repo-relative
// and slash-separated.
type Status struct {
	Changed map[string]Entry // files that differ from HEAD
	Touched map[string]bool  // every ancestor directory of a changed file
	Sum     uint64           // hash of the raw output, so pages can tell it moved
}

func (s *Status) IsChanged(rel string) bool {
	if s == nil {
		return false
	}
	_, ok := s.Changed[rel]
	return ok
}

func (s *Status) IsTouched(rel string) bool {
	if s == nil {
		return false
	}
	return s.Touched[rel]
}

// Repo runs git commands against a single repository and caches the status
// snapshot briefly, so that a page pulling in many assets doesn't fan out into
// a `git status` per request.
type Repo struct {
	Root string // absolute path to the repository top level

	mu     sync.Mutex
	cache  *Status
	cached time.Time
	ttl    time.Duration

	ignMu    sync.Mutex
	ignCache map[string]ignoreEntry
}

type ignoreEntry struct {
	paths map[string]bool
	at    time.Time
}

// OpenRepo locates the repository containing dir. It returns nil (without
// error) when dir is not inside a git repository.
func OpenRepo(dir string) *Repo {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return nil
	}
	root := strings.TrimSpace(string(out))
	if root == "" {
		return nil
	}
	return &Repo{Root: root, ttl: time.Second, ignCache: map[string]ignoreEntry{}}
}

func (r *Repo) run(args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", r.Root}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return stdout.Bytes(), errors.New(strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// Status returns the current worktree-vs-HEAD snapshot, recomputing it at most
// once per TTL.
func (r *Repo) Status() *Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cache != nil && time.Since(r.cached) < r.ttl {
		return r.cache
	}
	st, err := r.loadStatus()
	if err != nil {
		// Keep serving the previous snapshot rather than losing the filter
		// entirely if a single git invocation fails.
		if r.cache != nil {
			return r.cache
		}
		return &Status{Changed: map[string]Entry{}, Touched: map[string]bool{}}
	}
	r.cache, r.cached = st, time.Now()
	return st
}

func (r *Repo) loadStatus() (*Status, error) {
	// -z avoids git's path quoting; -uall expands untracked directories into
	// individual files so every entry can carry its own badge.
	out, err := r.run("status", "--porcelain", "-z", "-uall")
	if err != nil {
		return nil, err
	}

	sum := fnv.New64a()
	sum.Write(out)
	st := &Status{Changed: map[string]Entry{}, Touched: map[string]bool{}, Sum: sum.Sum64()}
	fields := strings.Split(string(out), "\x00")
	for i := 0; i < len(fields); i++ {
		rec := fields[i]
		if len(rec) < 4 {
			continue
		}
		e := Entry{X: rec[0], Y: rec[1]}
		p := rec[3:]
		// A rename or copy is followed by a second NUL-terminated field
		// holding the original path.
		if e.X == 'R' || e.X == 'C' || e.Y == 'R' || e.Y == 'C' {
			if i+1 < len(fields) {
				i++
				e.Orig = fields[i]
			}
		}
		st.Changed[p] = e
		for d := path.Dir(p); d != "." && d != "/" && d != ""; d = path.Dir(d) {
			st.Touched[d] = true
		}
	}
	return st, nil
}

// HeadFile returns the committed content of a repo-relative path.
func (r *Repo) HeadFile(rel string) ([]byte, error) {
	return r.run("show", "HEAD:"+rel)
}

// UnifiedDiff returns `git diff HEAD` for one path. HEAD (not the index) is the
// base, so staged changes still show as differences from the last commit.
func (r *Repo) UnifiedDiff(rel string) ([]byte, error) {
	return r.run("diff", "HEAD", "--", rel)
}

// IgnoredIn is Ignored for the children of one directory, memoised for the
// same interval as the status snapshot. Building a sidebar tree expands several
// directories per request, and each would otherwise cost a subprocess.
func (r *Repo) IgnoredIn(dir string, paths []string) map[string]bool {
	r.ignMu.Lock()
	if e, ok := r.ignCache[dir]; ok && time.Since(e.at) < r.ttl {
		r.ignMu.Unlock()
		return e.paths
	}
	r.ignMu.Unlock()

	res := r.Ignored(paths)

	r.ignMu.Lock()
	if len(r.ignCache) > 512 {
		r.ignCache = map[string]ignoreEntry{}
	}
	r.ignCache[dir] = ignoreEntry{paths: res, at: time.Now()}
	r.ignMu.Unlock()
	return res
}

// Ignored reports which of the given repo-relative paths git ignores. Paths are
// checked in one batch, and a non-zero exit (meaning "nothing matched") is not
// an error.
func (r *Repo) Ignored(paths []string) map[string]bool {
	res := map[string]bool{}
	if len(paths) == 0 {
		return res
	}
	cmd := exec.Command("git", "-C", r.Root, "check-ignore", "-z", "--stdin")
	cmd.Stdin = strings.NewReader(strings.Join(paths, "\x00") + "\x00")
	out, _ := cmd.Output() // exit 1 simply means no path was ignored
	for _, p := range strings.Split(string(out), "\x00") {
		if p != "" {
			res[p] = true
		}
	}
	return res
}
