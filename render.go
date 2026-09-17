package main

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"

	"github.com/alecthomas/chroma/v2"
	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	goldmarkhtml "github.com/yuin/goldmark/renderer/html"
)

// Renderer turns markdown and source files into HTML fragments. Both themes are
// class-based, so a single stylesheet drives light and dark without re-lexing.
type Renderer struct {
	md goldmark.Markdown
	// Only used to satisfy the formatter signature. With class-based output the
	// HTML is byte-identical whichever style is passed, which is what lets the
	// theme be swapped by stylesheet alone, with no re-render and no cache
	// invalidation.
	style *chroma.Style

	lineCache   *cache[[]template.HTML]
	sourceCache *cache[template.HTML]
}

func NewRenderer() *Renderer {
	style := styles.Get("github")

	md := goldmark.New(
		goldmark.WithExtensions(
			extension.GFM,
			extension.Footnote,
			highlighting.NewHighlighting(
				highlighting.WithCustomStyle(style),
				highlighting.WithFormatOptions(
					chromahtml.WithClasses(true),
					chromahtml.TabWidth(4),
				),
			),
		),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		goldmark.WithRendererOptions(goldmarkhtml.WithUnsafe()),
	)
	return &Renderer{
		md:          md,
		style:       style,
		lineCache:   newCache[[]template.HTML](32),
		sourceCache: newCache[template.HTML](32),
	}
}

// Markdown renders a markdown document.
func (r *Renderer) Markdown(src []byte) (template.HTML, error) {
	var buf bytes.Buffer
	if err := r.md.Convert(src, &buf); err != nil {
		return "", err
	}
	return template.HTML(buf.String()), nil
}

// lexerFor picks a lexer by filename, falling back to content analysis and then
// to plain text. Coalesce merges adjacent same-type tokens, which keeps the
// emitted span count down.
func lexerFor(filename, src string) chroma.Lexer {
	l := lexers.Match(filename)
	if l == nil {
		l = lexers.Analyse(src)
	}
	if l == nil {
		l = lexers.Fallback
	}
	return chroma.Coalesce(l)
}

// Source renders a whole file as a highlighted block with linkable line
// numbers, so file.go#L42 anchors work.
func (r *Renderer) Source(filename, src string) (template.HTML, error) {
	key := contentKey(filename, src)
	if v, ok := r.sourceCache.get(key); ok {
		return v, nil
	}

	it, err := lexerFor(filename, src).Tokenise(nil, src)
	if err != nil {
		return "", err
	}
	f := chromahtml.New(
		chromahtml.WithClasses(true),
		chromahtml.WithLineNumbers(true),
		chromahtml.WithLinkableLineNumbers(true, "L"),
		chromahtml.LineNumbersInTable(true),
		chromahtml.TabWidth(4),
	)
	var buf bytes.Buffer
	if err := f.Format(&buf, r.style, it); err != nil {
		return "", err
	}
	out := template.HTML(buf.String())
	r.sourceCache.put(key, out)
	return out, nil
}

// Lines splits a file into per-line highlighted HTML. The whole file is lexed
// in one pass so that multi-line constructs (block comments, raw strings) are
// tokenised correctly, and only then is the token stream cut on line
// boundaries — chroma's own output can't be split by line, because a single
// token may span several.
func (r *Renderer) Lines(filename, src string) []template.HTML {
	key := contentKey(filename, src)
	if v, ok := r.lineCache.get(key); ok {
		return v
	}

	want := len(splitLines(src))
	out := make([]template.HTML, 0, want)

	it, err := lexerFor(filename, src).Tokenise(nil, src)
	if err == nil {
		for _, line := range chroma.SplitTokensIntoLines(it.Tokens()) {
			var sb strings.Builder
			for _, tok := range line {
				text := strings.TrimSuffix(tok.Value, "\n")
				if text == "" {
					continue
				}
				if cls := tokenClass(tok.Type); cls != "" {
					fmt.Fprintf(&sb, `<span class="%s">%s</span>`, cls, template.HTMLEscapeString(text))
				} else {
					sb.WriteString(template.HTMLEscapeString(text))
				}
			}
			out = append(out, template.HTML(sb.String()))
		}
	}

	// Guarantee one entry per source line so row alignment can index safely.
	for len(out) < want {
		out = append(out, "")
	}
	out = out[:want]
	r.lineCache.put(key, out)
	return out
}

// tokenClass mirrors chroma's class lookup: fall back from the exact token type
// to its sub-category and then its category.
func tokenClass(t chroma.TokenType) string {
	if c, ok := chroma.StandardTypes[t]; ok {
		return c
	}
	if c, ok := chroma.StandardTypes[t.SubCategory()]; ok {
		return c
	}
	if c, ok := chroma.StandardTypes[t.Category()]; ok {
		return c
	}
	return ""
}

// splitLines splits on newlines, dropping the empty element produced by a
// trailing newline so line counts match what an editor shows.
func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
