package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/alecthomas/chroma/v2/styles"
)

func TestScopeCSS(t *testing.T) {
	cases := []struct{ name, in, scope, want string }{
		{
			"single rule",
			".chroma .k { color: #abc }",
			":root[data-theme=\"dark\"]",
			":root[data-theme=\"dark\"] .chroma .k { color: #abc }",
		},
		{
			// Chroma does not currently emit these, but a selector list must
			// have every part scoped or the unscoped ones leak across themes.
			"selector list",
			".a, .b .c { color: red }",
			"#s",
			"#s .a, #s .b .c { color: red }",
		},
		{
			"several rules",
			".a { x: 1 }\n.b { y: 2 }",
			"#s",
			"#s .a { x: 1 }\n#s .b { y: 2 }",
		},
		{
			"declarations are untouched",
			".a { background: url(data:image/png;base64,AAA); }",
			"#s",
			"#s .a { background: url(data:image/png;base64,AAA); }",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := scopeCSS(c.in, c.scope); got != c.want {
				t.Errorf("scopeCSS:\n got %q\nwant %q", got, c.want)
			}
		})
	}
}

func TestThemeCSSHasAllFourScopes(t *testing.T) {
	css, err := themeCSS(styles.Get("github"), styles.Get("dracula"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(css)

	if strings.Count(s, "{") != strings.Count(s, "}") {
		t.Errorf("unbalanced braces: %d open, %d close", strings.Count(s, "{"), strings.Count(s, "}"))
	}
	if n := strings.Count(s, "@media"); n != 2 {
		t.Errorf("expected two media queries, got %d", n)
	}
	for _, want := range []string{
		`:root[data-theme="light"] .chroma .k {`,       // forced light
		`:root:not([data-theme="dark"]) .chroma .k {`,  // system light
		`:root[data-theme="dark"] .chroma .k {`,        // forced dark
		`:root:not([data-theme="light"]) .chroma .k {`, // system dark
	} {
		if !strings.Contains(s, want) {
			t.Errorf("generated CSS is missing %q", want)
		}
	}
	// The dark rules must carry dark colours, not a copy of the light ones.
	if strings.Contains(s, `:root[data-theme="dark"] .chroma .k { color: #cf222e`) {
		t.Error("the explicit-dark block appears to hold the light palette")
	}
}

func themeReq(t *testing.T, cookie string) *http.Request {
	t.Helper()
	r, _ := http.NewRequest("GET", "/", nil)
	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: themeCookieName, Value: url.QueryEscape(cookie)})
	}
	return r
}

func TestThemePrefs(t *testing.T) {
	s := &Server{light: "github", dark: "github-dark"}

	cases := []struct {
		name         string
		cookie       string
		mode, lt, dk string
	}{
		{"no cookie", "", "system", "github", "github-dark"},
		{"full choice", "dark|vs|dracula", "dark", "vs", "dracula"},
		{"forced light", "light|vs|dracula", "light", "vs", "dracula"},
		{"unknown mode is ignored", "sideways|vs|dracula", "system", "vs", "dracula"},
		{"unknown styles fall back", "dark|nope|alsonope", "dark", "github", "github-dark"},
		{"malformed cookie", "garbage", "system", "github", "github-dark"},
		{"too many fields", "dark|vs|dracula|extra", "system", "github", "github-dark"},
		{"empty fields", "||", "system", "github", "github-dark"},
		// A style name is interpolated into a URL and, downstream, selects a
		// stylesheet; nothing but a known name may survive.
		{"path traversal", "dark|../../etc/passwd|dracula", "dark", "github", "dracula"},
		{"css injection", "dark|github|x{}body{display:none}", "dark", "github", "github-dark"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := s.prefs(themeReq(t, c.cookie))
			if p.Mode != c.mode || p.Light != c.lt || p.Dark != c.dk {
				t.Errorf("got {%s %s %s}, want {%s %s %s}", p.Mode, p.Light, p.Dark, c.mode, c.lt, c.dk)
			}
		})
	}
}

func TestThemeAttrAndHref(t *testing.T) {
	if got := (themePrefs{Mode: "system"}).Attr(); got != "" {
		t.Errorf("system mode should set no attribute, got %q", got)
	}
	for _, m := range []string{"light", "dark"} {
		if got := (themePrefs{Mode: m}).Attr(); got != m {
			t.Errorf("Attr() = %q, want %q", got, m)
		}
	}
	href := themePrefs{Light: "github", Dark: "dracula"}.SyntaxHref()
	if !strings.Contains(href, "l=github") || !strings.Contains(href, "d=dracula") {
		t.Errorf("href does not name both styles: %s", href)
	}
}

func TestValidStyleRejectsUnknownNames(t *testing.T) {
	// styles.Get returns a fallback rather than nil, so a naive nil check would
	// let anything through.
	for _, bad := range []string{"", "nope", "GitHub", "../github", "github "} {
		if validStyle(bad) {
			t.Errorf("validStyle(%q) should be false", bad)
		}
	}
	for _, good := range []string{"github", "github-dark", "dracula", "monokai"} {
		if !validStyle(good) {
			t.Errorf("validStyle(%q) should be true", good)
		}
	}
}

// Every rule must be scoped to one theme. An unscoped rule applies in both, so
// a token type the other style does not define keeps the wrong colour — which
// on a dark background means invisible text.
func TestNoRuleEscapesItsTheme(t *testing.T) {
	scopes := []string{
		`:root[data-theme="light"] `,
		`:root:not([data-theme="dark"]) `,
		`:root[data-theme="dark"] `,
		`:root:not([data-theme="light"]) `,
	}
	pairs := [][2]string{
		{"github", "dracula"},
		{"github", "monokai"},
		{"github", "swapoff"}, // the widest coverage gap of any pair
		{"vs", "solarized-dark"},
		{"solarized-light", "github-dark"},
	}
	for _, pair := range pairs {
		t.Run(pair[0]+"+"+pair[1], func(t *testing.T) {
			css, err := themeCSS(styles.Get(pair[0]), styles.Get(pair[1]))
			if err != nil {
				t.Fatal(err)
			}
			for _, line := range strings.Split(string(css), "\n") {
				line = strings.TrimSpace(line)
				brace := strings.Index(line, "{")
				if brace < 0 || strings.HasPrefix(line, "@media") ||
					strings.HasPrefix(line, "/*") || strings.HasPrefix(line, "}") {
					continue
				}
				sel := strings.TrimSpace(line[:brace])
				scoped := false
				for _, sc := range scopes {
					if strings.HasPrefix(sel, sc) {
						scoped = true
						break
					}
				}
				if !scoped {
					t.Errorf("unscoped rule would leak across themes: %q", sel)
				}
			}
		})
	}
}

// Whichever dark style is chosen, its scope must supply a default text colour,
// so token types it does not define still land on something readable.
func TestEveryDarkStyleSuppliesADefaultColour(t *testing.T) {
	light := styles.Get("github")
	for _, name := range styles.Names() {
		st := styles.Get(name)
		if st.Mode().String() != "dark" {
			continue
		}
		css, err := themeCSS(light, st)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		s := string(css)
		if strings.Count(s, "{") != strings.Count(s, "}") {
			t.Errorf("%s: unbalanced braces", name)
		}
		if !strings.Contains(s, `:root[data-theme="dark"] .chroma {`) {
			t.Errorf("%s: dark scope has no .chroma rule to supply a default text colour", name)
		}
	}
}
