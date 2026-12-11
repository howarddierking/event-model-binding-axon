package parse

import (
	"regexp"
	"strings"

	"github.com/howarddierking/event-model-binding-axon/internal/diag"
	"github.com/howarddierking/event-model-binding-axon/internal/model"
)

// EventModel is the result of reading an eventModel diagram, before any cross-checking.
type EventModel struct {
	Model model.Model
	// ReadLabels holds labels written inside reads entries (`reads [booked["Room Booked"]]`).
	// A slice spec's Model snippet writes them for events it doesn't declare; a full model
	// never needs them.
	ReadLabels map[string]string
	// EdgeLines records where each edge was first written, for diagnostics. Edges themselves
	// carry no line, so the same edge written twice is still one edge.
	EdgeLines map[model.Edge]int
}

var (
	declRe  = regexp.MustCompile(`^(ui|command|domainEvent|externalEvent|readModel|automation)(?::(\w+))?\s+(\w+)(?:\["([^"]*)"\])?\s*(.*)$`)
	actorRe = regexp.MustCompile(`^(actor|aggregate)\s+(\w+)$`)
	edgeRe  = regexp.MustCompile(`^(\w+)\s*-->\s*(\w+)$`)
	sliceRe = regexp.MustCompile(`^slice\s+(\w+)(?:\["([^"]*)"\])?$`)
	fieldRe = regexp.MustCompile(`^(\*)?(\w+)\s*:\s*(\w+)$`)
	entryRe = regexp.MustCompile(`^(\w+)(?:\["([^"]*)"\])?$`)
	wordRe  = regexp.MustCompile(`^\w+$`)
)

// ParseEventModel reads the eventModel diagram in a markdown file: the first ```mermaid block
// whose diagram type is eventModel, or the whole text if it is raw DSL.
func ParseEventModel(text, file string) (*EventModel, diag.List) {
	var diags diag.List
	lines := splitLines(text)

	body, start := []string(nil), 0
	for _, f := range Fences(lines) {
		if f.Info == "mermaid" && firstWord(f.Lines) == "eventModel" {
			body, start = f.Lines, f.Start
			break
		}
	}
	if body == nil && firstWord(lines) == "eventModel" {
		body, start = lines, 1
	}
	if body == nil {
		diags.Errorf(file, 0, "no eventModel diagram: expected a ```mermaid block starting with eventModel")
		return nil, diags
	}

	p := &emParser{file: file, diags: &diags, out: &EventModel{ReadLabels: map[string]string{}, EdgeLines: map[model.Edge]int{}}, last: -1, slice: -1}
	p.out.Model.SchemaVersion = model.SchemaVersion
	p.out.Model.Source = file
	seenHeader := false
	for i, raw := range body {
		lineNo := start + i
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !seenHeader {
			seenHeader = true
			if line == "eventModel" {
				continue
			}
		}
		p.line(raw, line, lineNo)
	}
	if p.block != nil {
		diags.Errorf(file, p.block.Line, "data section of %s is never closed with }", p.block.ID)
	}
	return p.out, diags
}

// emParser holds the state that carries from one line to the next.
type emParser struct {
	file  string
	diags *diag.List
	out   *EventModel

	block *model.Element // an element whose { data section } is still open
	last  int            // index of the element a `reads` continuation line would attach to, or -1
	slice int            // index of the slice whose indented edges are being read, or -1

	sliceIndent int
}

func (p *emParser) line(raw, line string, lineNo int) {
	m := &p.out.Model

	// Inside a data section, every line is a field until the closing brace.
	if p.block != nil {
		p.fields(line, lineNo)
		return
	}

	// An edge either belongs to the slice above it (indented deeper) or stands on its own.
	if g := edgeRe.FindStringSubmatch(line); g != nil {
		e := model.Edge{From: g[1], To: g[2]}
		if p.slice >= 0 && indentWidth(raw) > p.sliceIndent {
			m.Slices[p.slice].Edges = append(m.Slices[p.slice].Edges, e)
		} else {
			p.slice = -1
		}
		p.addEdge(e, lineNo)
		p.last = -1
		return
	}
	p.slice = -1

	if strings.HasPrefix(line, "reads") {
		if p.last < 0 || m.Elements[p.last].Kind != model.KindCommand {
			p.diags.Errorf(p.file, lineNo, "a reads clause must follow a command")
			return
		}
		rest := p.reads(&m.Elements[p.last], line, lineNo)
		if strings.TrimSpace(rest) != "" {
			p.diags.Errorf(p.file, lineNo, "unexpected text after reads clause: %q", rest)
		}
		return
	}
	p.last = -1

	if g := actorRe.FindStringSubmatch(line); g != nil {
		if g[1] == "actor" {
			m.Actors = append(m.Actors, g[2])
		} else {
			m.Aggregates = append(m.Aggregates, g[2])
		}
		return
	}

	if g := sliceRe.FindStringSubmatch(line); g != nil {
		label := g[2]
		if label == "" {
			label = g[1]
		}
		m.Slices = append(m.Slices, model.Slice{ID: g[1], Label: label, Line: lineNo})
		p.slice = len(m.Slices) - 1
		p.sliceIndent = indentWidth(raw)
		return
	}

	if g := declRe.FindStringSubmatch(line); g != nil {
		p.declare(g, lineNo)
		return
	}

	p.diags.Errorf(p.file, lineNo, "not part of the eventModel grammar: %q", line)
}

// declare handles `<kind>[:<qualifier>] <id>["Label"] [reads [...] [by ...]] [{ ...`.
func (p *emParser) declare(g []string, lineNo int) {
	kind, qual, id, label, rest := g[1], g[2], g[3], g[4], strings.TrimSpace(g[5])
	if label == "" {
		label = id
	}
	e := model.Element{ID: id, Kind: kind, Label: label, Line: lineNo}
	switch kind {
	case model.KindUI, model.KindAutomation:
		if qual == "" {
			p.diags.Errorf(p.file, lineNo, "%s %s needs an owning actor: %s:<Actor>", kind, id, kind)
		}
		e.Actor = qual
	case model.KindDomainEvent:
		e.Aggregate = qual
	default:
		if qual != "" {
			p.diags.Errorf(p.file, lineNo, "%s does not take a :%s qualifier", kind, qual)
		}
	}

	if strings.HasPrefix(rest, "reads") {
		if kind != model.KindCommand {
			p.diags.Errorf(p.file, lineNo, "only a command has a reads clause")
		}
		rest = strings.TrimSpace(p.reads(&e, rest, lineNo))
	}

	m := &p.out.Model
	m.Elements = append(m.Elements, e)
	idx := len(m.Elements) - 1
	if kind == model.KindCommand {
		p.last = idx
	}

	switch {
	case rest == "":
	case strings.HasPrefix(rest, "{"):
		p.block = &m.Elements[idx]
		// Anything after the brace on the same line is the start of the data section.
		if inline := strings.TrimSpace(rest[1:]); inline != "" {
			p.fields(inline, lineNo)
		}
	default:
		p.diags.Errorf(p.file, lineNo, "unexpected text after %s %s: %q", kind, id, rest)
	}
}

// fields reads one line of an open data section.
func (p *emParser) fields(line string, lineNo int) {
	closing := false
	if i := strings.Index(line, "}"); i >= 0 {
		if strings.TrimSpace(line[i+1:]) != "" {
			p.diags.Errorf(p.file, lineNo, "unexpected text after }: %q", line[i+1:])
		}
		line, closing = line[:i], true
	}
	for _, part := range strings.Split(line, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		g := fieldRe.FindStringSubmatch(part)
		if g == nil {
			p.diags.Errorf(p.file, lineNo, "not a field (name: type): %q", part)
			continue
		}
		p.block.Fields = append(p.block.Fields, model.Field{Name: g[2], Type: g[3], Tag: g[1] == "*"})
	}
	if closing {
		el := p.block
		p.block = nil
		// A command's reads clauses may follow its data section on their own lines.
		if el.Kind == model.KindCommand {
			p.last = len(p.out.Model.Elements) - 1
		}
	}
}

// reads parses `reads [e1, e2["Label"]] [by axis | by [a, b]]` from the start of s and adds the
// branch to the command. It returns whatever follows the clause.
func (p *emParser) reads(cmd *model.Element, s string, lineNo int) string {
	s = strings.TrimSpace(strings.TrimPrefix(s, "reads"))
	entries, rest, ok := bracketList(s)
	if !ok {
		p.diags.Errorf(p.file, lineNo, "reads needs a bracketed list of events: reads [a, b]")
		return ""
	}
	var b model.Branch
	for _, entry := range entries {
		g := entryRe.FindStringSubmatch(entry)
		if g == nil {
			p.diags.Errorf(p.file, lineNo, "not an event reference: %q", entry)
			continue
		}
		b.Events = append(b.Events, g[1])
		if g[2] != "" {
			p.out.ReadLabels[g[1]] = g[2]
		}
	}
	if len(b.Events) == 0 {
		p.diags.Errorf(p.file, lineNo, "reads lists no events")
	}

	rest = strings.TrimSpace(rest)
	if strings.HasPrefix(rest, "by") && (len(rest) == 2 || rest[2] == ' ' || rest[2] == '\t' || rest[2] == '[') {
		rest = strings.TrimSpace(rest[2:])
		if strings.HasPrefix(rest, "[") {
			axes, after, ok := bracketList(rest)
			if !ok || len(axes) == 0 {
				p.diags.Errorf(p.file, lineNo, "by needs an axis, or a bracketed list of axes")
			}
			b.By, rest = axes, after
		} else {
			word := strings.Fields(rest)
			if len(word) == 0 || !wordRe.MatchString(word[0]) {
				p.diags.Errorf(p.file, lineNo, "by needs an axis name")
				return ""
			}
			b.By, rest = []string{word[0]}, strings.TrimSpace(rest[len(word[0]):])
		}
	}
	cmd.Reads = append(cmd.Reads, b)
	return rest
}

func (p *emParser) addEdge(e model.Edge, lineNo int) {
	if _, seen := p.out.EdgeLines[e]; seen {
		return
	}
	p.out.EdgeLines[e] = lineNo
	p.out.Model.Edges = append(p.out.Model.Edges, e)
}

// bracketList reads `[a, b["x, y"], c]` from the start of s, splitting on commas that are
// neither inside quotes nor inside a nested bracket. It returns the trimmed entries and the text
// after the closing bracket.
func bracketList(s string) (entries []string, rest string, ok bool) {
	if !strings.HasPrefix(s, "[") {
		return nil, s, false
	}
	depth, inQuote, start := 0, false, 1
	for i, r := range s {
		switch {
		case r == '"':
			inQuote = !inQuote
		case inQuote:
		case r == '[':
			depth++
		case r == ']':
			depth--
			if depth == 0 {
				if e := strings.TrimSpace(s[start:i]); e != "" {
					entries = append(entries, e)
				}
				return entries, s[i+1:], true
			}
		case r == ',' && depth == 1:
			entries = append(entries, strings.TrimSpace(s[start:i]))
			start = i + 1
		}
	}
	return nil, s, false
}
