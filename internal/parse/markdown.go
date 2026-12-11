// Package parse reads the three things the DSL contract defines: the eventModel diagram, the
// sliceTests diagram, and the slice spec file that carries a slice's prose, services and tests.
//
// It knows the grammar and nothing else. Cross-references (does this edge name a declared
// element? does this test's event exist?) are checked by package compile, which sees everything.
package parse

import (
	"strings"
)

// Fence is one fenced code block in a markdown file.
type Fence struct {
	Info  string   // the text after the opening ```, e.g. "mermaid" or "yaml"
	Lines []string // the block's lines, without the fences
	Start int      // the 1-based line number of the first line inside the block
}

// Fences returns every fenced code block in a markdown document, in order.
func Fences(lines []string) []Fence {
	var out []Fence
	var cur *Fence
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if cur == nil {
			if strings.HasPrefix(trimmed, "```") {
				// Line i+1 holds the opening fence, so the block's content starts on line i+2.
				cur = &Fence{Info: strings.TrimSpace(strings.TrimPrefix(trimmed, "```")), Start: i + 2}
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") {
			out = append(out, *cur)
			cur = nil
			continue
		}
		cur.Lines = append(cur.Lines, line)
	}
	return out
}

// Section is a `## Heading` section of a markdown document.
type Section struct {
	Heading string
	Lines   []string
	Start   int // the 1-based line number of the first line after the heading
}

// Sections splits a document at its `## ` headings. Text before the first heading is returned
// as a section with an empty Heading.
func Sections(lines []string) []Section {
	out := []Section{{Start: 1}}
	inFence := false
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
		}
		if !inFence && strings.HasPrefix(line, "## ") {
			out = append(out, Section{Heading: strings.TrimSpace(line[3:]), Start: i + 2})
			continue
		}
		out[len(out)-1].Lines = append(out[len(out)-1].Lines, line)
	}
	return out
}

// firstWord returns the first whitespace-separated word of the first non-blank line, which is
// how a mermaid block says what kind of diagram it is.
func firstWord(lines []string) string {
	for _, l := range lines {
		if f := strings.Fields(l); len(f) > 0 {
			return f[0]
		}
	}
	return ""
}

// indentWidth measures leading whitespace, counting a tab as 4 so mixed indentation still
// compares sensibly.
func indentWidth(line string) int {
	w := 0
	for _, r := range line {
		switch r {
		case ' ':
			w++
		case '\t':
			w += 4
		default:
			return w
		}
	}
	return w
}

// splitLines splits text into lines, dropping a trailing carriage return from each.
func splitLines(text string) []string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}
	return lines
}
