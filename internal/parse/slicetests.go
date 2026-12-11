package parse

import (
	"regexp"
	"strings"

	"github.com/howarddierking/event-model-binding-axon/internal/diag"
	"github.com/howarddierking/event-model-binding-axon/internal/model"
)

var (
	testRe  = regexp.MustCompile(`^test\["([^"]*)"\]$`)
	itemRe  = regexp.MustCompile(`^(\w+)(?:\s+([a-z0-9]+(?:-[a-z0-9]+)*))?\["([^"]*)"\]\s*(.*)$`)
	valueRe = regexp.MustCompile(`^(\w+)\s*:\s*(\w+)(?:\s*=\s*(.+))?$`)
)

// testKinds are the item kinds a sliceTests diagram may use.
var testKinds = map[string]bool{
	model.KindDomainEvent: true, model.KindExternalEvent: true, model.KindCommand: true,
	model.KindReadModel: true, model.KindAutomation: true, model.KindUI: true,
	model.KindError: true, model.KindNone: true, model.KindClock: true, model.KindResponse: true,
}

// ParseSliceTests reads the body of a sliceTests diagram. start is the file line number of
// lines[0], so diagnostics point into the spec file.
func ParseSliceTests(lines []string, start int, file string) ([]model.Test, diag.List) {
	var diags diag.List
	var tests []model.Test
	var section *[]model.Item
	var open *model.Item // an item whose { data section } is still open

	for i, raw := range lines {
		lineNo := start + i
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || line == "sliceTests" {
			continue
		}

		if open != nil {
			closing := false
			if j := strings.Index(line, "}"); j >= 0 && !insideQuotes(line, j) {
				line, closing = strings.TrimSpace(line[:j]), true
			}
			if line != "" {
				if g := valueRe.FindStringSubmatch(line); g != nil {
					v := model.Value{Name: g[1], Type: g[2]}
					if g[3] != "" {
						val := strings.TrimSpace(g[3])
						v.Value = &val
					}
					open.Fields = append(open.Fields, v)
				} else {
					diags.Errorf(file, lineNo, "not a test field (name: type [= example]): %q", line)
				}
			}
			if closing {
				open = nil
			}
			continue
		}

		if g := testRe.FindStringSubmatch(line); g != nil {
			tests = append(tests, model.Test{Title: g[1], Line: lineNo, Given: []model.Item{}, When: []model.Item{}, Then: []model.Item{}})
			section = nil
			continue
		}
		if line == "given" || line == "when" || line == "then" {
			if len(tests) == 0 {
				diags.Errorf(file, lineNo, "%s outside a test[...]", line)
				continue
			}
			t := &tests[len(tests)-1]
			section = map[string]*[]model.Item{"given": &t.Given, "when": &t.When, "then": &t.Then}[line]
			continue
		}
		if section == nil {
			diags.Errorf(file, lineNo, "not part of the sliceTests grammar here: %q", line)
			continue
		}

		g := itemRe.FindStringSubmatch(line)
		if g == nil || !testKinds[g[1]] {
			// The renderer shows such a line as an Unrecognized box. A generator can't transcribe
			// it, so here it is an error.
			*section = append(*section, model.Item{Kind: model.KindUnrecognized, Raw: line, Line: lineNo})
			diags.Errorf(file, lineNo, "unrecognized test item: %q", line)
			continue
		}
		item := model.Item{Kind: g[1], Code: g[2], Label: g[3], Line: lineNo}
		if item.Code != "" && item.Kind != model.KindError {
			diags.Errorf(file, lineNo, "only an error item carries a code")
		}
		*section = append(*section, item)
		rest := strings.TrimSpace(g[4])
		switch {
		case rest == "":
		case strings.HasPrefix(rest, "{"):
			open = &(*section)[len(*section)-1]
			if inner := strings.TrimSpace(rest[1:]); inner != "" {
				// A one-line data section, `{ roomNumber: int = 101 }`, holds a single field.
				closing := strings.HasSuffix(inner, "}")
				inner = strings.TrimSpace(strings.TrimSuffix(inner, "}"))
				if g := valueRe.FindStringSubmatch(inner); g != nil {
					v := model.Value{Name: g[1], Type: g[2]}
					if g[3] != "" {
						val := strings.TrimSpace(g[3])
						v.Value = &val
					}
					open.Fields = append(open.Fields, v)
				} else if inner != "" {
					diags.Errorf(file, lineNo, "not a test field (name: type [= example]): %q", inner)
				}
				if closing {
					open = nil
				}
			}
		default:
			diags.Errorf(file, lineNo, "unexpected text after test item: %q", rest)
		}
	}
	if open != nil {
		diags.Errorf(file, open.Line, "data section is never closed with }")
	}
	return tests, diags
}

// insideQuotes reports whether position i of s falls inside a double-quoted string.
func insideQuotes(s string, i int) bool {
	return strings.Count(s[:i], `"`)%2 == 1
}
