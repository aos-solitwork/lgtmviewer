package main

import (
	"context"
	"fmt"
	"hash/fnv"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// refreshInfo is what a page needs to notice it has gone stale: the path it
// shows, the fingerprint it was rendered from, and how often to check.
type refreshInfo struct {
	Path  string
	Stamp string
	Every int // milliseconds; 0 turns change detection off
}

type refreshKey struct{}

// withStamp fingerprints a page before any of it is read. A change landing
// mid-render then leaves the page older than its own stamp and the next poll
// catches it; stamping afterwards could miss that change for good, and a cold
// diff of a large file takes long enough for that to happen.
func (s *Server) withStamp(r *http.Request, rel string) *http.Request {
	if s.refresh <= 0 {
		return r
	}
	info := refreshInfo{Path: rel, Stamp: s.stamp(rel)}
	return r.WithContext(context.WithValue(r.Context(), refreshKey{}, info))
}

func (s *Server) refreshFor(r *http.Request) refreshInfo {
	info, _ := r.Context().Value(refreshKey{}).(refreshInfo)
	info.Every = int(s.refresh.Milliseconds())
	return info
}

// stamp fingerprints everything the page at rel shows: the git status snapshot
// (badges, the tree, which tabs exist) plus the path itself — size and mtime
// for a file, and for a directory the same for each file it lists, since a
// listing shows sizes and renders the README. Subdirectory mtimes and ignored
// entries are left out: neither is on screen, and an ignored log file being
// written would otherwise reload the page on every poll.
//
// Nothing here is read beyond a stat, so a poll stays cheap however large the
// file is.
func (s *Server) stamp(rel string) string {
	h := fnv.New64a()
	if s.repo != nil {
		fmt.Fprintf(h, "status %x\n", s.repo.Status().Sum)
	}
	fi, err := s.fsRoot.Stat(rel)
	switch {
	case err != nil:
		io.WriteString(h, "missing\n")
	case !fi.IsDir():
		fmt.Fprintf(h, "%d %d\n", fi.Size(), fi.ModTime().UnixNano())
	default:
		dirents, _ := fs.ReadDir(s.fsRoot.FS(), rel)
		dirRepoRel := s.repoRel(rel)
		ignored := s.ignoredIn(dirRepoRel, dirents)
		for _, d := range dirents {
			name := d.Name()
			if name == ".git" || (dirRepoRel != "" && ignored[path.Join(dirRepoRel, name)]) {
				continue
			}
			if d.IsDir() {
				fmt.Fprintf(h, "%s/\n", name)
			} else if info, err := d.Info(); err == nil {
				fmt.Fprintf(h, "%s %d %d\n", name, info.Size(), info.ModTime().UnixNano())
			}
		}
	}
	return fmt.Sprintf("%016x", h.Sum64())
}

// serveStamp answers a page's poll with the current fingerprint of its path.
func (s *Server) serveStamp(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(path.Clean("/"+r.URL.Query().Get("path")), "/")
	if rel == "" {
		rel = "."
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	io.WriteString(w, s.stamp(rel))
}
