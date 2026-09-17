package main

import "html/template"

// lit is a test helper: plain (unhighlighted) per-line HTML.
func lit(lines []string) []template.HTML {
	out := make([]template.HTML, len(lines))
	for i, l := range lines {
		out[i] = template.HTML(template.HTMLEscapeString(l))
	}
	return out
}
