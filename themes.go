package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/alecthomas/chroma/v2"
	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/styles"
)

const themeCookieName = "rsrv_theme"

// themePrefs is what the reader has chosen: which of the two syntax styles to
// use, and whether to follow the operating system or force one of them.
type themePrefs struct {
	Mode  string // "system", "light" or "dark"
	Light string
	Dark  string
}

func validStyle(name string) bool {
	// styles.Get returns a fallback rather than nil for an unknown name, so the
	// name has to be compared to tell a real hit from a miss.
	s := styles.Get(name)
	return s != nil && s.Name == name
}

// prefs resolves the theme cookie, falling back to the -theme/-dark-theme
// flags. Reading it server-side means the correct stylesheet is referenced in
// the very first response, so there is no flash of the wrong theme.
func (s *Server) prefs(r *http.Request) themePrefs {
	p := themePrefs{Mode: "system", Light: s.light, Dark: s.dark}
	c, err := r.Cookie(themeCookieName)
	if err != nil {
		return p
	}
	raw, err := url.QueryUnescape(c.Value)
	if err != nil {
		return p
	}
	parts := strings.Split(raw, "|")
	if len(parts) != 3 {
		return p
	}
	switch parts[0] {
	case "system", "light", "dark":
		p.Mode = parts[0]
	}
	if validStyle(parts[1]) {
		p.Light = parts[1]
	}
	if validStyle(parts[2]) {
		p.Dark = parts[2]
	}
	return p
}

// SyntaxHref names the stylesheet for this pair of styles. The style names are
// in the URL so that switching themes is a stylesheet swap, which the browser
// can do without a reload and without invalidating any rendered HTML.
func (p themePrefs) SyntaxHref() string {
	return assetPrefix + "/syntax.css?" + url.Values{
		"d": {p.Dark},
		"l": {p.Light},
	}.Encode()
}

// Attr is the value for the root element's data-theme, empty when following
// the system preference.
func (p themePrefs) Attr() string {
	if p.Mode == "light" || p.Mode == "dark" {
		return p.Mode
	}
	return ""
}

// cssRule matches one flat CSS rule. Chroma emits exactly this shape — no
// nesting, no at-rules — once CSS comments are turned off.
var cssRule = regexp.MustCompile(`(?m)^[ \t]*([^{}]+?)[ \t]*\{([^{}]*)\}`)

// scopeCSS prefixes every selector in a stylesheet, so the same generated rules
// can be applied under a media query, under an explicit attribute, or both.
func scopeCSS(css, scope string) string {
	return cssRule.ReplaceAllStringFunc(css, func(rule string) string {
		m := cssRule.FindStringSubmatch(rule)
		sels := strings.Split(m[1], ",")
		for i := range sels {
			sels[i] = scope + " " + strings.TrimSpace(sels[i])
		}
		return strings.Join(sels, ", ") + " {" + m[2] + "}"
	})
}

// themeCSS renders both styles into one stylesheet under four selectors: each
// palette once for an explicit choice and once for the matching system
// preference.
//
// Both palettes must be scoped. Leaving the light rules unscoped as a base
// layer looks equivalent, but styles do not cover the same token types: any
// type the dark style leaves undefined would keep the light style's colour and
// render dark-on-dark. Scoping both means an undefined type falls through to
// the active style's own default text colour instead. Only one style defines
// colours at a time.
func themeCSS(light, dark *chroma.Style) ([]byte, error) {
	f := chromahtml.New(chromahtml.WithClasses(true), chromahtml.WithCSSComments(false))

	var lightCSS, darkCSS bytes.Buffer
	if err := f.WriteCSS(&lightCSS, light); err != nil {
		return nil, err
	}
	if err := f.WriteCSS(&darkCSS, dark); err != nil {
		return nil, err
	}

	var out bytes.Buffer
	for _, block := range []struct {
		comment string
		media   string
		scope   string
		css     string
	}{
		{"light, chosen explicitly", "", `:root[data-theme="light"]`, lightCSS.String()},
		{"light, following the system preference", "light", `:root:not([data-theme="dark"])`, lightCSS.String()},
		{"dark, chosen explicitly", "", `:root[data-theme="dark"]`, darkCSS.String()},
		{"dark, following the system preference", "dark", `:root:not([data-theme="light"])`, darkCSS.String()},
	} {
		out.WriteString("\n/* " + block.comment + " */\n")
		if block.media != "" {
			out.WriteString("@media (prefers-color-scheme: " + block.media + ") {\n")
		}
		out.WriteString(scopeCSS(block.css, block.scope))
		if block.media != "" {
			out.WriteString("\n}\n")
		}
	}
	return out.Bytes(), nil
}

// serveSyntaxCSS generates the stylesheet for the requested pair of styles.
// Generation costs a few milliseconds, so results are kept.
func (s *Server) serveSyntaxCSS(w http.ResponseWriter, r *http.Request) {
	light, dark := s.light, s.dark
	if v := r.URL.Query().Get("l"); validStyle(v) {
		light = v
	}
	if v := r.URL.Query().Get("d"); validStyle(v) {
		dark = v
	}

	key := light + "|" + dark
	css, ok := s.cssCache.get(key)
	if !ok {
		var err error
		css, err = themeCSS(styles.Get(light), styles.Get(dark))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		s.cssCache.put(key, css)
	}

	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(css)
}

type themeOption struct {
	Name string `json:"name"`
	Mode string `json:"mode"` // "light" or "dark"
}

// serveThemes lists the available chroma styles, tagged by the background they
// are designed for, so the picker can group them. It is fetched once, when the
// panel is first opened, rather than inlined into every page.
func (s *Server) serveThemes(w http.ResponseWriter, r *http.Request) {
	names := styles.Names()
	sort.Strings(names)

	out := make([]themeOption, 0, len(names))
	for _, n := range names {
		out = append(out, themeOption{Name: n, Mode: styles.Get(n).Mode().String()})
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	json.NewEncoder(w).Encode(out)
}
