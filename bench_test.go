package main

import (
	"fmt"
	"html/template"
	"io"
	"strings"
	"testing"
)

// synthSource builds a Go-like file of n lines. Highlighting cost scales with
// token density, and Go is on the dense end.
func synthSource(n int) string {
	var sb strings.Builder
	sb.WriteString("package pkg\n\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&sb, "func f%d(a int) int { return a + %d } // note %d\n", i, i, i)
	}
	return sb.String()
}

func BenchmarkHighlightLines(b *testing.B) {
	r := NewRenderer()
	src := synthSource(5000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// Vary the content so the cache never hits.
		r.Lines("perf.go", src+strings.Repeat("\n", i+1))
	}
}

func BenchmarkHighlightLinesCached(b *testing.B) {
	r := NewRenderer()
	src := synthSource(5000)
	r.Lines("perf.go", src)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.Lines("perf.go", src)
	}
}

func BenchmarkDiffLines(b *testing.B) {
	lines := splitLines(synthSource(5000))
	mod := append([]string(nil), lines...)
	for i := 0; i < len(mod); i += 25 {
		mod[i] = "// touched"
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		diffLines(lines, mod)
	}
}

func BenchmarkRenderRows(b *testing.B) {
	r := NewRenderer()
	src := synthSource(5000)
	lines := splitLines(src)
	html := r.Lines("perf.go", src)
	rows := buildRows(diffLines(lines, lines), html, html)
	tpl := template.Must(template.ParseFS(assetFS, "assets/*.html"))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := tpl.ExecuteTemplate(io.Discard, "diff.html", diffData{Rows: rows}); err != nil {
			b.Fatal(err)
		}
	}
}
