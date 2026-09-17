package main

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// newTestRepo builds a small git repository and returns a Server rooted at
// serveSub (relative to the repo, "." for the top level).
func newTestRepo(t *testing.T, serveSub string) *Server {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dir := t.TempDir()

	files := map[string]string{
		"README.md":          "# root\n",
		"src/api/handler.go": "package api\n\nfunc H() int { return 1 }\n",
		"src/api/router.go":  "package api\n\nfunc R() {}\n",
		"src/core/engine.go": "package core\n\nfunc E() {}\n",
		"docs/guide.md":      "# guide\n",
		"build/artifact.bin": "ignored\n",
		".gitignore":         "build/\n",
	}
	for name, body := range files {
		full := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "t@example.com"},
		{"config", "user.name", "t"},
		{"add", "-A"},
		{"commit", "-qm", "init"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	// One committed file edited, one brand new.
	write(t, filepath.Join(dir, "src/api/handler.go"), "package api\n\nfunc H() int { return 2 }\n")
	write(t, filepath.Join(dir, "src/core/new.go"), "package core\n")

	srv, err := NewServer(filepath.Join(dir, serveSub), "github", "github-dark", 12000, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if srv.repo == nil {
		t.Fatal("expected a git repository")
	}
	return srv
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// flatten collects every rendered path, so a test can assert on what the
// sidebar would actually show.
func flatten(nodes []treeNode, into map[string]treeNode) map[string]treeNode {
	if into == nil {
		into = map[string]treeNode{}
	}
	for _, n := range nodes {
		into[n.Rel] = n
		flatten(n.Children, into)
	}
	return into
}

func req(t *testing.T, cookies ...*http.Cookie) *http.Request {
	t.Helper()
	r, _ := http.NewRequest("GET", "/", nil)
	for _, c := range cookies {
		r.AddCookie(c)
	}
	return r
}

func TestTreeExpandsAncestorsOfCurrentFile(t *testing.T) {
	s := newTestRepo(t, ".")
	got := flatten(s.buildTree(req(t), "src/api/handler.go", false), nil)

	for _, want := range []string{"src", "src/api", "src/api/handler.go", "src/api/router.go"} {
		if _, ok := got[want]; !ok {
			t.Errorf("expected %q in the tree", want)
		}
	}
	if !got["src"].Open || !got["src/api"].Open {
		t.Error("ancestors of the current file should be expanded")
	}
	if !got["src/api/handler.go"].Current {
		t.Error("the current file should be marked")
	}
	// A sibling directory is listed but not expanded, so the tree stays small.
	if got["src/core"].Open {
		t.Error("unrelated directories should stay collapsed")
	}
	if _, ok := got["src/core/engine.go"]; ok {
		t.Error("collapsed directories should not render children")
	}
}

func TestTreeHidesIgnoredPaths(t *testing.T) {
	s := newTestRepo(t, ".")
	got := flatten(s.buildTree(req(t), ".", false), nil)
	if _, ok := got["build"]; ok {
		t.Error("gitignored directory should not appear in the tree")
	}
	if _, ok := got["docs"]; !ok {
		t.Error("ordinary directories should appear")
	}
}

func TestTreeChangedOnlyPrunesAndExpands(t *testing.T) {
	s := newTestRepo(t, ".")
	got := flatten(s.buildTree(req(t), ".", true), nil)

	// Everything on the path to a change is present and open...
	for _, want := range []string{"src", "src/api", "src/api/handler.go", "src/core", "src/core/new.go"} {
		if _, ok := got[want]; !ok {
			t.Fatalf("expected %q in the filtered tree, got %v", want, keys(got))
		}
	}
	if !got["src"].Open || !got["src/api"].Open || !got["src/core"].Open {
		t.Error("directories containing changes should auto-expand")
	}
	// ...and everything else is gone, including unchanged siblings.
	for _, unwanted := range []string{"docs", "README.md", "src/api/router.go", "src/core/engine.go"} {
		if _, ok := got[unwanted]; ok {
			t.Errorf("unchanged path %q should be filtered out", unwanted)
		}
	}
	if got["src/api/handler.go"].Badge != "M" {
		t.Errorf("expected a modified badge, got %q", got["src/api/handler.go"].Badge)
	}
	if got["src/core/new.go"].Badge != "?" {
		t.Errorf("expected an untracked badge, got %q", got["src/core/new.go"].Badge)
	}
}

func TestTreeOpenCookieExpandsServerSide(t *testing.T) {
	s := newTestRepo(t, ".")
	r := req(t, &http.Cookie{Name: openCookieName, Value: "docs"})
	got := flatten(s.buildTree(r, ".", false), nil)
	if !got["docs"].Open {
		t.Error("a directory named by the open cookie should render expanded")
	}
	if _, ok := got["docs/guide.md"]; !ok {
		t.Error("an expanded directory should render its children")
	}
}

// Serving a subdirectory of a repository must still resolve git state, which
// means translating repo-relative paths back to serve-relative ones.
func TestTreeWhenServeRootIsBelowRepoRoot(t *testing.T) {
	s := newTestRepo(t, "src")
	got := flatten(s.buildTree(req(t), ".", true), nil)

	if _, ok := got["api/handler.go"]; !ok {
		t.Fatalf("expected repo-relative paths rebased onto the serve root, got %v", keys(got))
	}
	if !got["api"].Open {
		t.Error("directories containing changes should auto-expand below a subdirectory root")
	}
	if _, ok := got["src"]; ok {
		t.Error("paths should not carry the serve root prefix")
	}
}

func keys(m map[string]treeNode) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
