package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func viewReq(t *testing.T, query string, sticky bool) *http.Request {
	t.Helper()
	r, _ := http.NewRequest("GET", "/f.go"+query, nil)
	if sticky {
		r.AddCookie(&http.Cookie{Name: viewCookieName, Value: "diff"})
	}
	return r
}

func TestResolveView(t *testing.T) {
	changed := []string{"source", "raw", "diff"}
	unchanged := []string{"source", "raw"}
	markdown := []string{"rendered", "source", "diff"}

	cases := []struct {
		name    string
		query   string
		sticky  bool
		names   []string
		want    string
		wantSet string // "" for no Set-Cookie, otherwise the expected value
	}{
		{"no state falls back to the default", "", false, changed, "source", ""},
		{"explicit diff is honoured", "?view=diff", false, changed, "diff", "diff"},
		{"explicit diff turns the mode on", "?view=diff", false, markdown, "diff", "diff"},
		{"any other explicit view turns it off", "?view=source", true, changed, "source", ""},
		{"raw turns it off too", "?view=raw", true, changed, "raw", ""},
		// The point of the whole thing: a link that carries no view, followed
		// from a diff, stays on the diff.
		{"the mode carries across files", "", true, changed, "diff", ""},
		{"markdown in the mode shows its diff", "", true, markdown, "diff", ""},
		// ...but never at the cost of showing nothing useful.
		{"unchanged files fall back", "", true, unchanged, "source", ""},
		{"an unsupported explicit view falls back", "?view=diff", false, unchanged, "source", "diff"},
	}

	s := &Server{}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			got := s.resolveView(w, viewReq(t, c.query, c.sticky), c.names)
			if got != c.want {
				t.Errorf("resolveView = %q, want %q", got, c.want)
			}

			set := w.Header().Get("Set-Cookie")
			if c.query == "" {
				if set != "" {
					t.Errorf("a view-less request should not rewrite the mode, got %q", set)
				}
				return
			}
			if !strings.Contains(set, viewCookieName+"="+c.wantSet+";") {
				t.Errorf("Set-Cookie = %q, want value %q", set, c.wantSet)
			}
		})
	}
}

func TestStickyDiff(t *testing.T) {
	r, _ := http.NewRequest("GET", "/", nil)
	if stickyDiff(r) {
		t.Error("no cookie should mean no mode")
	}
	r.AddCookie(&http.Cookie{Name: viewCookieName, Value: ""})
	if stickyDiff(r) {
		t.Error("a cleared cookie should mean no mode")
	}

	r2, _ := http.NewRequest("GET", "/", nil)
	r2.AddCookie(&http.Cookie{Name: viewCookieName, Value: "diff"})
	if !stickyDiff(r2) {
		t.Error("the mode should be on")
	}
}
