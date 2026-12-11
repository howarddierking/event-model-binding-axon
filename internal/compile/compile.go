// Package compile turns a model file and its slice specs into a checked model.Model.
//
// Parsing (package parse) knows the grammar line by line. This package knows the rules that
// need the whole model at once: that every reference resolves, that every boundary axis exists
// on both sides, and that every test talks about elements and fields the model declares. It also
// derives what the DSL leaves implicit: a branch's axis when only one fits, and each slice's
// pattern.
package compile

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/howarddierking/event-model-binding-axon/internal/diag"
	"github.com/howarddierking/event-model-binding-axon/internal/model"
	"github.com/howarddierking/event-model-binding-axon/internal/parse"
)

// SpecsDir returns where a model's slice specs live: a sibling directory named
// <model file without .md>-slices.
func SpecsDir(modelPath string) string {
	return strings.TrimSuffix(modelPath, filepath.Ext(modelPath)) + "-slices"
}

// Load reads and checks a model and its specs. The model is returned even when there are
// errors, so a caller can still show what was understood.
func Load(modelPath string) (*model.Model, diag.List) {
	var diags diag.List
	text, err := os.ReadFile(modelPath)
	if err != nil {
		diags.Errorf(modelPath, 0, "%v", err)
		return nil, diags
	}
	em, d := parse.ParseEventModel(string(text), modelPath)
	diags.Add(d)
	if em == nil {
		return nil, diags
	}
	m := &em.Model

	specs := map[string]*parse.SpecFile{}
	dir := SpecsDir(modelPath)
	if entries, err := os.ReadDir(dir); err == nil {
		m.SpecsDir = dir
		for _, e := range entries {
			if e.IsDir() || filepath.Ext(e.Name()) != ".md" {
				continue
			}
			path := filepath.Join(dir, e.Name())
			text, err := os.ReadFile(path)
			if err != nil {
				diags.Errorf(path, 0, "%v", err)
				continue
			}
			sf, d := parse.ParseSpec(string(text), path)
			diags.Add(d)
			if sf.SliceID == "" {
				continue
			}
			if prev, dup := specs[sf.SliceID]; dup {
				diags.Errorf(path, sf.Line, "slice %s already has a spec: %s", sf.SliceID, prev.Spec.File)
				continue
			}
			specs[sf.SliceID] = sf
		}
	}

	c := &checker{m: m, file: modelPath, diags: &diags, edgeLines: em.EdgeLines}
	c.elements()
	c.edges()
	c.boundaries()
	c.slices(specs)
	return m, diags
}

type checker struct {
	m         *model.Model
	file      string
	diags     *diag.List
	edgeLines map[model.Edge]int
}

func (c *checker) elements() {
	seen := map[string]int{}
	for _, e := range c.m.Elements {
		if line, dup := seen[e.ID]; dup {
			c.diags.Errorf(c.file, e.Line, "%s is already declared on line %d", e.ID, line)
		}
		seen[e.ID] = e.Line
		fields := map[string]bool{}
		for _, f := range e.Fields {
			if !model.FieldTypes[f.Type] {
				c.diags.Errorf(c.file, e.Line, "%s.%s has type %q, which is not a DSL type", e.ID, f.Name, f.Type)
			}
			if fields[f.Name] {
				c.diags.Errorf(c.file, e.Line, "%s declares %s twice", e.ID, f.Name)
			}
			fields[f.Name] = true
			if f.Tag && e.Kind != model.KindDomainEvent && e.Kind != model.KindReadModel {
				c.diags.Errorf(c.file, e.Line, "%s.%s is marked *, but only an event's tag axes and a read model's row key are", e.ID, f.Name)
			}
		}
		if (e.Kind == model.KindUI || e.Kind == model.KindAutomation) && e.Actor != "" && !contains(c.m.Actors, e.Actor) {
			c.diags.Errorf(c.file, e.Line, "%s belongs to actor %s, which is not declared", e.ID, e.Actor)
		}
	}
}

func (c *checker) edges() {
	for _, e := range c.m.Edges {
		for _, id := range []string{e.From, e.To} {
			if _, ok := c.m.Element(id); !ok {
				c.diags.Errorf(c.file, c.edgeLines[e], "edge %s --> %s names %s, which is not declared", e.From, e.To, id)
			}
		}
	}
}

// boundaries checks every reads branch, and derives `by` where the model leaves it out.
//
// The axis is a field on the command and a tag axis (*) on every event in the branch. Reading
// an event on an axis it doesn't declare would match nothing, silently, so that is an error.
func (c *checker) boundaries() {
	for i := range c.m.Elements {
		cmd := &c.m.Elements[i]
		for b := range cmd.Reads {
			branch := &cmd.Reads[b]
			var events []*model.Element
			for _, id := range branch.Events {
				ev, ok := c.m.Element(id)
				switch {
				case !ok:
					c.diags.Errorf(c.file, cmd.Line, "%s reads %s, which is not declared", cmd.ID, id)
				case ev.Kind != model.KindDomainEvent:
					c.diags.Errorf(c.file, cmd.Line, "%s reads %s, a %s; a boundary reads domain events", cmd.ID, id, ev.Kind)
				default:
					events = append(events, ev)
				}
			}
			if len(events) < len(branch.Events) {
				continue
			}

			if len(branch.By) > 0 {
				for _, axis := range branch.By {
					if _, ok := cmd.Field(axis); !ok {
						c.diags.Errorf(c.file, cmd.Line, "%s reads by %s, but has no %s field", cmd.ID, axis, axis)
					}
					for _, ev := range events {
						if f, ok := ev.Field(axis); !ok || !f.Tag {
							c.diags.Errorf(c.file, cmd.Line, "%s reads %s by %s, but %s has no *%s tag axis", cmd.ID, ev.ID, axis, ev.ID, axis)
						}
					}
				}
				continue
			}

			// No `by`: derive it when exactly one axis is common to the command and every event.
			var candidates []string
			for _, f := range cmd.Fields {
				common := true
				for _, ev := range events {
					if ef, ok := ev.Field(f.Name); !ok || !ef.Tag {
						common = false
						break
					}
				}
				if common {
					candidates = append(candidates, f.Name)
				}
			}
			switch len(candidates) {
			case 1:
				branch.By, branch.Derived = candidates, true
			case 0:
				c.diags.Errorf(c.file, cmd.Line, "%s reads [%s]: no field of %s is a tag axis on every event; write the axis with by",
					cmd.ID, strings.Join(branch.Events, ", "), cmd.ID)
			default:
				c.diags.Errorf(c.file, cmd.Line, "%s reads [%s]: more than one axis fits (%s); write the one you mean with by",
					cmd.ID, strings.Join(branch.Events, ", "), strings.Join(candidates, ", "))
			}
		}
	}
}

func (c *checker) slices(specs map[string]*parse.SpecFile) {
	seen := map[string]int{}
	for i := range c.m.Slices {
		s := &c.m.Slices[i]
		if line, dup := seen[s.ID]; dup {
			c.diags.Errorf(c.file, s.Line, "slice %s is already declared on line %d", s.ID, line)
		}
		seen[s.ID] = s.Line
		if len(s.Edges) == 0 {
			c.diags.Errorf(c.file, s.Line, "slice %s has no edges", s.ID)
		}
		s.Members = []string{}
		for _, e := range s.Edges {
			for _, id := range []string{e.From, e.To} {
				if !contains(s.Members, id) {
					s.Members = append(s.Members, id)
				}
			}
		}
		s.Pattern, s.Abbreviated = Classify(c.m, s)
		if s.Pattern == model.PatternUnclassified {
			c.diags.Warnf(c.file, s.Line, "slice %s fits none of the four patterns", s.ID)
		}

		sf, ok := specs[s.ID]
		if !ok {
			if c.m.SpecsDir != "" {
				c.diags.Warnf(c.file, s.Line, "slice %s has no spec in %s", s.ID, c.m.SpecsDir)
			}
			continue
		}
		delete(specs, s.ID)
		spec := sf.Spec
		s.Spec = &spec
		c.services(s, sf)
		c.tests(s)
	}

	// Whatever is left names a slice the model no longer has.
	orphans := make([]string, 0, len(specs))
	for id := range specs {
		orphans = append(orphans, id)
	}
	sort.Strings(orphans)
	for _, id := range orphans {
		c.diags.Warnf(specs[id].Spec.File, specs[id].Line, "spec for slice %s, which the model does not declare", id)
	}
}

func (c *checker) services(s *model.Slice, sf *parse.SpecFile) {
	file := s.Spec.File
	names := map[string]bool{}
	for _, call := range s.Spec.Services {
		if call.Name == "" || call.Service == "" || call.Caller == "" {
			c.diags.Errorf(file, sf.ServiceLine, "every call needs a name, a service and a caller")
		}
		if names[call.Name] {
			c.diags.Errorf(file, sf.ServiceLine, "call %q is declared twice", call.Name)
		}
		names[call.Name] = true
		if call.Caller != "" && !contains(s.Members, call.Caller) {
			c.diags.Errorf(file, sf.ServiceLine, "call %q is made by %s, which is not an element of slice %s", call.Name, call.Caller, s.ID)
		}
		for _, f := range append(append([]model.Field(nil), call.Request...), call.Reply...) {
			if !model.FieldTypes[f.Type] {
				c.diags.Errorf(file, sf.ServiceLine, "call %q: %s has type %q, which is not a DSL type", call.Name, f.Name, f.Type)
			}
		}
	}
}

// tests resolves each test item to the element (or call) it names, and checks its fields
// against the declaration. A model's tests list only the fields a case turns on, so a missing
// field is fine; a field the declaration doesn't have, or has with another type, is a
// contradiction in the model, and the declaration wins.
func (c *checker) tests(s *model.Slice) {
	file := s.Spec.File
	for t := range s.Spec.Tests {
		test := &s.Spec.Tests[t]
		if len(test.When) > 1 {
			c.diags.Errorf(file, test.Line, "test %q has %d items under when; a test has one action", test.Title, len(test.When))
		}
		for _, items := range [][]model.Item{test.Given, test.When, test.Then} {
			for i := range items {
				c.item(s, &items[i])
			}
		}
	}
}

func (c *checker) item(s *model.Slice, it *model.Item) {
	file := s.Spec.File
	switch it.Kind {
	case model.KindUnrecognized, model.KindNone:
		return
	case model.KindError:
		if it.Code == "" {
			c.diags.Warnf(file, it.Line, "error %q has no code, so a generator would have to invent one", it.Label)
		}
		return
	case model.KindClock:
		for _, v := range it.Fields {
			if !(v.Name == "date" && v.Type == "date") && !(v.Name == "time" && v.Type == "timestamp") {
				c.diags.Warnf(file, it.Line, "clock field %s: %s; a clock states date: date or time: timestamp", v.Name, v.Type)
			}
		}
		return
	case model.KindResponse:
		var call *model.Call
		for i := range s.Spec.Services {
			if s.Spec.Services[i].Name == it.Label {
				call = &s.Spec.Services[i]
			}
		}
		if call == nil {
			c.diags.Errorf(file, it.Line, "response[%q] names no call in this spec's ## Services", it.Label)
			return
		}
		it.Ref = call.Name
		c.fieldsMatch(file, it, "the reply of "+call.Name, call.Reply)
		return
	}

	el := c.lookup(it.Kind, it.Label)
	if el == nil {
		c.diags.Errorf(file, it.Line, "%s[%q] names no declared %s", it.Kind, it.Label, it.Kind)
		return
	}
	it.Ref = el.ID
	c.fieldsMatch(file, it, el.ID, el.Fields)
}

func (c *checker) lookup(kind, label string) *model.Element {
	var found *model.Element
	for i := range c.m.Elements {
		e := &c.m.Elements[i]
		if e.Kind == kind && e.Label == label {
			if found != nil {
				return nil
			}
			found = e
		}
	}
	return found
}

func (c *checker) fieldsMatch(file string, it *model.Item, owner string, declared []model.Field) {
	for _, v := range it.Fields {
		var decl *model.Field
		for i := range declared {
			if declared[i].Name == v.Name {
				decl = &declared[i]
			}
		}
		switch {
		case decl == nil:
			c.diags.Errorf(file, it.Line, "%s[%q] gives %s, which %s does not declare", it.Kind, it.Label, v.Name, owner)
		case decl.Type != v.Type:
			c.diags.Errorf(file, it.Line, "%s[%q] gives %s as %s, but %s declares it %s", it.Kind, it.Label, v.Name, v.Type, owner, decl.Type)
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
