package parse

import (
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/howarddierking/event-model-binding-axon/internal/diag"
	"github.com/howarddierking/event-model-binding-axon/internal/model"
)

// SpecFile is what a slice spec file says about its slice.
type SpecFile struct {
	SliceID     string // from the `<!-- slice id: ... -->` marker
	Spec        model.Spec
	Line        int // where the slice id marker is
	ServiceLine int // where the Services yaml starts, for diagnostics
}

var sliceIDRe = regexp.MustCompile(`<!--\s*slice id:\s*(\w+)\s*-->`)

// The sections a spec file may have. Model is derived from the parent model and refreshed by
// the modelling tools, so the binding reads the parent model instead and ignores it here.
var specSections = map[string]bool{"Model": true, "Description": true, "Services": true, "Tests": true}

// ParseSpec reads a slice spec file.
func ParseSpec(text, file string) (*SpecFile, diag.List) {
	var diags diag.List
	lines := splitLines(text)
	out := &SpecFile{Spec: model.Spec{File: file, Tests: []model.Test{}}}

	for i, l := range lines {
		if g := sliceIDRe.FindStringSubmatch(l); g != nil {
			out.SliceID, out.Line = g[1], i+1
			break
		}
	}
	if out.SliceID == "" {
		diags.Errorf(file, 1, "no <!-- slice id: ... --> marker, so this spec belongs to no slice")
	}

	for _, sec := range Sections(lines) {
		switch {
		case sec.Heading == "":
			for _, l := range sec.Lines {
				if strings.HasPrefix(l, "# ") {
					out.Spec.Title = strings.TrimSpace(l[2:])
					break
				}
			}
		case !specSections[sec.Heading]:
			diags.Warnf(file, sec.Start-1, "unknown section ## %s is ignored", sec.Heading)
		case sec.Heading == "Description":
			out.Spec.Description = strings.TrimSpace(strings.Join(sec.Lines, "\n"))
		case sec.Heading == "Services":
			out.services(sec, &diags)
		case sec.Heading == "Tests":
			for _, f := range Fences(sec.Lines) {
				if f.Info != "mermaid" || firstWord(f.Lines) != "sliceTests" {
					continue
				}
				tests, d := ParseSliceTests(f.Lines, sec.Start-1+f.Start-1, file)
				out.Spec.Tests = append(out.Spec.Tests, tests...)
				diags.Add(d)
			}
		}
	}
	return out, diags
}

// rawCall mirrors one entry of the Services yaml. Request and reply stay as yaml nodes so their
// fields keep the order the spec declares them in.
type rawCall struct {
	Name    string    `yaml:"name"`
	Service string    `yaml:"service"`
	Caller  string    `yaml:"caller"`
	When    string    `yaml:"when"`
	Request yaml.Node `yaml:"request"`
	Reply   yaml.Node `yaml:"reply"`
}

func (out *SpecFile) services(sec Section, diags *diag.List) {
	file := out.Spec.File
	for _, f := range Fences(sec.Lines) {
		if f.Info != "yaml" {
			continue
		}
		out.ServiceLine = sec.Start - 1 + f.Start - 1
		var doc struct {
			Calls []rawCall `yaml:"calls"`
		}
		if err := yaml.Unmarshal([]byte(strings.Join(f.Lines, "\n")), &doc); err != nil {
			diags.Errorf(file, out.ServiceLine, "Services yaml does not parse: %v", err)
			return
		}
		for _, rc := range doc.Calls {
			c := model.Call{Name: rc.Name, Service: rc.Service, Caller: rc.Caller, When: strings.TrimSpace(rc.When)}
			c.Request = fieldMap(rc.Request, file, out.ServiceLine+rc.Request.Line-1, diags)
			c.Reply = fieldMap(rc.Reply, file, out.ServiceLine+rc.Reply.Line-1, diags)
			out.Spec.Services = append(out.Spec.Services, c)
		}
		return
	}
	diags.Errorf(file, sec.Start, "## Services has no ```yaml block")
}

// fieldMap turns a yaml mapping of `field: type` into fields, in order.
func fieldMap(n yaml.Node, file string, line int, diags *diag.List) []model.Field {
	if n.Kind == 0 {
		return []model.Field{}
	}
	if n.Kind != yaml.MappingNode {
		diags.Errorf(file, line, "expected field: type pairs")
		return []model.Field{}
	}
	out := []model.Field{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		out = append(out, model.Field{Name: n.Content[i].Value, Type: n.Content[i+1].Value})
	}
	return out
}
