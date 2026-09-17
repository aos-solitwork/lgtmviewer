package main

import (
	"html"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

func poll(t *testing.T, s *Server, rel string) string {
	t.Helper()
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("GET", "/__rsrv/stamp?path="+url.QueryEscape(rel), nil))
	if w.Code != 200 {
		t.Fatalf("stamp for %q: status %d", rel, w.Code)
	}
	return w.Body.String()
}

var (
	pathAttr  = regexp.MustCompile(`data-path="([^"]*)"\s+data-stamp="([^"]*)"`)
	everyAttr = regexp.MustCompile(`data-every="(\d+)"`)
)

// A page must be stamped with exactly what a poll returns while nothing
// changes, or every page would reload on its first poll.
func TestPageStampMatchesPoll(t *testing.T) {
	s := newTestRepo(t, ".")
	for _, p := range []string{"/", "/src/api/", "/src/api/handler.go", "/README.md", "/src/api/handler.go?view=diff"} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		m := pathAttr.FindStringSubmatch(w.Body.String())
		if m == nil || m[2] == "" {
			t.Fatalf("%s: page carries no stamp", p)
		}
		if got := poll(t, s, html.UnescapeString(m[1])); got != m[2] {
			t.Errorf("%s: page stamped %s, poll says %s", p, m[2], got)
		}
		if e := everyAttr.FindStringSubmatch(w.Body.String()); e == nil || e[1] != "2000" {
			t.Errorf("%s: page does not carry the poll interval", p)
		}
	}
}

func TestStampTracksWhatThePageShows(t *testing.T) {
	s := newTestRepo(t, ".")
	s.repo.ttl = 0 // see every change at once instead of a second later
	root := s.root

	handler := poll(t, s, "src/api/handler.go")
	router := poll(t, s, "src/api/router.go")
	api := poll(t, s, "src/api")
	top := poll(t, s, ".")

	// handler.go is already modified, so editing it again leaves git status
	// alone; only its own size and mtime give it away.
	write(t, filepath.Join(root, "src/api/handler.go"), "package api\n\nfunc H() int { return 3000 }\n")
	if poll(t, s, "src/api/handler.go") == handler {
		t.Error("editing a file should change its page's stamp")
	}
	if poll(t, s, "src/api") == api {
		t.Error("the listing shows sizes, so its stamp should change too")
	}
	if poll(t, s, "src/api/router.go") != router {
		t.Error("an unrelated file's page should keep its stamp")
	}
	if poll(t, s, ".") != top {
		t.Error("a change two levels down is not on the top-level listing")
	}

	// Ignored output being rewritten is not on screen and must not count.
	// info/exclude is used so that .gitignore itself is not modified.
	exclude := filepath.Join(root, ".git", "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(exclude), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, exclude, "*.log\n")
	top = poll(t, s, ".")
	write(t, filepath.Join(root, "debug.log"), "one\n")
	write(t, filepath.Join(root, "debug.log"), "one two\n")
	if poll(t, s, ".") != top {
		t.Error("an ignored file should not change the listing's stamp")
	}

	// A new file shows up in git status, which every page depends on through
	// the sidebar's badges.
	write(t, filepath.Join(root, "src/core/other.go"), "package core\n")
	if poll(t, s, "src/api/router.go") == router {
		t.Error("a change in git status should change every stamp")
	}
}

func TestStampWithoutGit(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.txt"), "a\n")
	s, err := NewServer(dir, "github", "github-dark", 12000, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if s.repo != nil {
		t.Skip("temp dir is inside a git repository")
	}

	file, listing := poll(t, s, "a.txt"), poll(t, s, ".")
	write(t, filepath.Join(dir, "a.txt"), "ab\n")
	if poll(t, s, "a.txt") == file || poll(t, s, ".") == listing {
		t.Error("stamps should follow the file without git")
	}
	if poll(t, s, "gone.txt") == "" {
		t.Error("a missing path should still get a stamp")
	}
}

// With the interval at zero the page makes no polls at all: no stamp to
// compare against, and no auto toggle offered.
func TestRefreshDisabled(t *testing.T) {
	s := newTestRepo(t, ".")
	s.refresh = 0
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("GET", "/README.md", nil))
	body := w.Body.String()
	if m := everyAttr.FindStringSubmatch(body); m == nil || m[1] != "0" {
		t.Errorf("expected data-every=\"0\", got %v", m)
	}
	if regexp.MustCompile(`data-act="auto"`).MatchString(body) {
		t.Error("the auto toggle should not be offered when polling is off")
	}
	if !regexp.MustCompile(`data-act="reload"`).MatchString(body) {
		t.Error("the manual reload button should remain")
	}
}
