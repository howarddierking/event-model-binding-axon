// Package diff compares two versions of a model and works out what the binding has to do about
// it: which slices to regenerate, and which changes reach events already in the store.
//
// The slice is the unit of work. Every change is traced to the slices it touches: a slice whose
// own elements, edges or spec changed, a command whose boundary reads a changed event, and a
// slice whose tests use a changed element as a given.
package diff

import (
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"

	"github.com/howarddierking/event-model-binding-axon/internal/model"
)

// Evolution says what a change to a domain event means for events already stored.
const (
	// Compatible: stored events still read correctly as the new shape.
	Compatible = "compatible"
	// NeedsDefault: stored events lack a field the new shape has; reading them needs a default.
	NeedsDefault = "needs-default"
	// Breaking: stored events no longer read as the new shape, or a boundary would stop finding
	// them. Needs an upcaster, a new event version, or (locally only) a reset.
	Breaking = "breaking"
)

// Change is one difference between the two models.
type Change struct {
	Subject   string `json:"subject"`             // an element id or a slice id
	Kind      string `json:"kind"`                // the element's kind, or "slice"
	What      string `json:"what"`                // e.g. added, removed, field-added, reads, test-changed
	Detail    string `json:"detail,omitempty"`    // human-readable specifics
	Evolution string `json:"evolution,omitempty"` // domain events only; see the constants above
	// Consequence says what the change means for events already stored, when it isn't obvious.
	Consequence string `json:"consequence,omitempty"`
}

// Impact is one slice that needs regenerating, and why.
type Impact struct {
	Slice   string   `json:"slice"`
	Pattern string   `json:"pattern"`
	Status  string   `json:"status"` // added, removed or changed
	Reasons []string `json:"reasons"`
}

// Result is the whole comparison.
type Result struct {
	Slices       []Impact `json:"slices"`
	StoredEvents []Change `json:"storedEvents"` // changes to domain events, with their evolution
	Changes      []Change `json:"changes"`      // every change, for the record
}

// Compare works out what changed from base to current.
func Compare(base, current *model.Model) *Result {
	r := &Result{Slices: []Impact{}, StoredEvents: []Change{}, Changes: []Change{}}
	changedElements := map[string][]string{} // element id -> descriptions of its changes

	note := func(c Change) {
		r.Changes = append(r.Changes, c)
		if c.Evolution != "" {
			r.StoredEvents = append(r.StoredEvents, c)
		}
		if c.Kind != "slice" {
			changedElements[c.Subject] = append(changedElements[c.Subject], describe(c))
		}
	}

	compareElements(base, current, note)

	impacts := map[string]*Impact{}
	impact := func(s *model.Slice, status, reason string) {
		im, ok := impacts[s.ID]
		if !ok {
			im = &Impact{Slice: s.ID, Pattern: s.Pattern, Status: status}
			impacts[s.ID] = im
		}
		if !contains(im.Reasons, reason) {
			im.Reasons = append(im.Reasons, reason)
		}
	}

	baseSlices := map[string]*model.Slice{}
	for i := range base.Slices {
		baseSlices[base.Slices[i].ID] = &base.Slices[i]
	}
	for i := range current.Slices {
		s := &current.Slices[i]
		old, ok := baseSlices[s.ID]
		if !ok {
			note(Change{Subject: s.ID, Kind: "slice", What: "added"})
			impact(s, "added", "new slice")
			continue
		}
		delete(baseSlices, s.ID)
		for _, c := range compareSlice(old, s) {
			note(c)
			impact(s, "changed", describe(c))
		}
	}
	for i := range base.Slices {
		s := &base.Slices[i]
		if _, gone := baseSlices[s.ID]; gone {
			note(Change{Subject: s.ID, Kind: "slice", What: "removed"})
			impact(s, "removed", "slice removed from the model")
		}
	}

	// Trace element changes to the slices that depend on them. A new slice is regenerated in
	// full anyway, so it needs no further reasons.
	for i := range current.Slices {
		s := &current.Slices[i]
		if im, ok := impacts[s.ID]; ok && im.Status == "added" {
			continue
		}
		for _, id := range s.Members {
			for _, d := range changedElements[id] {
				impact(s, "changed", d)
			}
			if e, ok := current.Element(id); ok && e.Kind == model.KindCommand {
				for _, b := range e.Reads {
					for _, ev := range b.Events {
						if contains(s.Members, ev) {
							continue // already reported as a member
						}
						for _, d := range changedElements[ev] {
							impact(s, "changed", "its boundary reads "+d)
						}
					}
				}
			}
		}
		if s.Spec != nil {
			for _, id := range testRefs(s.Spec) {
				if contains(s.Members, id) {
					continue
				}
				for _, d := range changedElements[id] {
					impact(s, "changed", "its tests use "+d)
				}
			}
		}
	}

	for _, im := range impacts {
		r.Slices = append(r.Slices, *im)
	}
	sort.Slice(r.Slices, func(i, j int) bool { return r.Slices[i].Slice < r.Slices[j].Slice })
	return r
}

func compareElements(base, current *model.Model, note func(Change)) {
	old := map[string]*model.Element{}
	for i := range base.Elements {
		old[base.Elements[i].ID] = &base.Elements[i]
	}
	for i := range current.Elements {
		e := &current.Elements[i]
		o, ok := old[e.ID]
		if !ok {
			note(Change{Subject: e.ID, Kind: e.Kind, What: "added", Detail: e.Label})
			continue
		}
		delete(old, e.ID)
		compareElement(o, e, note)
	}
	for _, e := range base.Elements {
		if _, gone := old[e.ID]; !gone {
			continue
		}
		c := Change{Subject: e.ID, Kind: e.Kind, What: "removed", Detail: e.Label}
		if e.Kind == model.KindDomainEvent {
			c.Evolution = Breaking
			c.Consequence = "events of this type already stored stay in the store, and nothing reads them"
		}
		note(c)
	}
}

func compareElement(o, e *model.Element, note func(Change)) {
	stored := e.Kind == model.KindDomainEvent && o.Kind == model.KindDomainEvent
	evo := func(level string) string {
		if stored {
			return level
		}
		return ""
	}

	if o.Kind != e.Kind {
		note(Change{Subject: e.ID, Kind: e.Kind, What: "kind", Detail: o.Kind + " -> " + e.Kind, Evolution: evo(Breaking)})
		return
	}
	if o.Label != e.Label {
		c := Change{Subject: e.ID, Kind: e.Kind, What: "label", Detail: fmt.Sprintf("%q -> %q", o.Label, e.Label)}
		if stored {
			// This binding stores an event under its label (INV-1), so a new label is a new name.
			c.Evolution = Breaking
			c.Consequence = "the stored event name comes from the label, so stored events keep the old name"
		}
		note(c)
	}
	if o.Actor != e.Actor || o.Aggregate != e.Aggregate {
		note(Change{Subject: e.ID, Kind: e.Kind, What: "owner", Detail: fmt.Sprintf("%s%s -> %s%s", o.Actor, o.Aggregate, e.Actor, e.Aggregate)})
	}

	oldFields := map[string]model.Field{}
	for _, f := range o.Fields {
		oldFields[f.Name] = f
	}
	for _, f := range e.Fields {
		of, ok := oldFields[f.Name]
		if !ok {
			c := Change{Subject: e.ID, Kind: e.Kind, What: "field-added", Detail: f.Name + ": " + f.Type, Evolution: evo(NeedsDefault)}
			if stored {
				c.Consequence = "events already stored have no value for it"
				if f.Tag {
					c.Evolution = Breaking
					c.Consequence += ", and no *" + f.Name + " tag, so a boundary selecting on it won't find them"
				}
			}
			note(c)
			continue
		}
		delete(oldFields, f.Name)
		if of.Type != f.Type {
			note(Change{Subject: e.ID, Kind: e.Kind, What: "field-type", Detail: fmt.Sprintf("%s: %s -> %s", f.Name, of.Type, f.Type), Evolution: evo(Breaking)})
		}
		switch {
		case f.Tag && !of.Tag:
			c := Change{Subject: e.ID, Kind: e.Kind, What: "tag-added", Detail: "*" + f.Name}
			if stored {
				c.Evolution = Breaking
				c.Consequence = "events already stored aren't tagged with it, so a boundary selecting on it won't find them"
			}
			note(c)
		case !f.Tag && of.Tag:
			note(Change{Subject: e.ID, Kind: e.Kind, What: "tag-removed", Detail: f.Name, Evolution: evo(Compatible)})
		}
	}
	for _, f := range o.Fields {
		if _, gone := oldFields[f.Name]; gone {
			c := Change{Subject: e.ID, Kind: e.Kind, What: "field-removed", Detail: f.Name, Evolution: evo(Compatible)}
			if stored {
				c.Consequence = "events already stored keep it, and nothing reads it"
			}
			note(c)
		}
	}

	if !reflect.DeepEqual(branches(o.Reads), branches(e.Reads)) {
		note(Change{Subject: e.ID, Kind: e.Kind, What: "reads", Detail: strings.Join(branches(o.Reads), "; ") + " -> " + strings.Join(branches(e.Reads), "; ")})
	}
}

// branches renders a boundary as text, so two can be compared regardless of how `by` was
// written: an explicit axis and a derived one that come out the same are the same boundary.
func branches(bs []model.Branch) []string {
	out := []string{}
	for _, b := range bs {
		out = append(out, fmt.Sprintf("[%s] by %s", strings.Join(b.Events, ", "), strings.Join(b.By, "+")))
	}
	return out
}

func compareSlice(o, s *model.Slice) []Change {
	var out []Change
	add := func(what, detail string) {
		out = append(out, Change{Subject: s.ID, Kind: "slice", What: what, Detail: detail})
	}

	if o.Label != s.Label {
		add("label", fmt.Sprintf("%q -> %q", o.Label, s.Label))
	}
	if o.Pattern != s.Pattern || o.Abbreviated != s.Abbreviated {
		add("pattern", o.Pattern+" -> "+s.Pattern)
	}
	for _, e := range s.Edges {
		if !containsEdge(o.Edges, e) {
			add("edge-added", e.From+" --> "+e.To)
		}
	}
	for _, e := range o.Edges {
		if !containsEdge(s.Edges, e) {
			add("edge-removed", e.From+" --> "+e.To)
		}
	}

	switch {
	case o.Spec == nil && s.Spec == nil:
	case o.Spec == nil:
		add("spec-added", s.Spec.File)
	case s.Spec == nil:
		add("spec-removed", o.Spec.File)
	default:
		if o.Spec.Description != s.Spec.Description {
			add("description", "the prose changed")
		}
		compareNamed(o.Spec.Services, s.Spec.Services, func(c model.Call) string { return c.Name }, "service", add)
		compareNamed(normalized(o.Spec.Tests), normalized(s.Spec.Tests), func(t model.Test) string { return t.Title }, "test", add)
	}
	return out
}

// compareNamed compares two lists whose entries have names: tests by title, calls by name.
func compareNamed[T any](old, cur []T, name func(T) string, what string, add func(string, string)) {
	before := map[string]T{}
	for _, x := range old {
		before[name(x)] = x
	}
	for _, x := range cur {
		o, ok := before[name(x)]
		switch {
		case !ok:
			add(what+"-added", name(x))
		case !sameJSON(o, x):
			add(what+"-changed", name(x))
		}
		delete(before, name(x))
	}
	for _, x := range old {
		if _, gone := before[name(x)]; gone {
			add(what+"-removed", name(x))
		}
	}
}

// normalized drops line numbers from tests, so moving a test within its file isn't a change.
func normalized(tests []model.Test) []model.Test {
	out := make([]model.Test, len(tests))
	for i, t := range tests {
		t.Line = 0
		t.Given, t.When, t.Then = clearLines(t.Given), clearLines(t.When), clearLines(t.Then)
		out[i] = t
	}
	return out
}

func clearLines(items []model.Item) []model.Item {
	out := make([]model.Item, len(items))
	for i, it := range items {
		it.Line = 0
		out[i] = it
	}
	return out
}

func testRefs(spec *model.Spec) []string {
	var out []string
	for _, t := range spec.Tests {
		for _, items := range [][]model.Item{t.Given, t.When, t.Then} {
			for _, it := range items {
				if it.Ref != "" && it.Kind != model.KindResponse && !contains(out, it.Ref) {
					out = append(out, it.Ref)
				}
			}
		}
	}
	return out
}

func describe(c Change) string {
	s := c.Subject + ": " + strings.ReplaceAll(c.What, "-", " ")
	if c.Detail != "" {
		s += " " + c.Detail
	}
	return s
}

func sameJSON(a, b any) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

func containsEdge(list []model.Edge, e model.Edge) bool {
	for _, x := range list {
		if x == e {
			return true
		}
	}
	return false
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// WriteText prints the result for a person.
func (r *Result) WriteText(w io.Writer) {
	if len(r.Changes) == 0 {
		fmt.Fprintln(w, "No changes.")
		return
	}
	fmt.Fprintf(w, "Slices to regenerate (%d):\n", len(r.Slices))
	for _, im := range r.Slices {
		fmt.Fprintf(w, "  %s (%s, %s)\n", im.Slice, im.Pattern, im.Status)
		for _, reason := range im.Reasons {
			fmt.Fprintf(w, "      %s\n", reason)
		}
	}
	if len(r.StoredEvents) > 0 {
		fmt.Fprintf(w, "\nChanges to stored events (%d):\n", len(r.StoredEvents))
		for _, c := range r.StoredEvents {
			fmt.Fprintf(w, "  [%s] %s\n", c.Evolution, describe(c))
			if c.Consequence != "" {
				fmt.Fprintf(w, "      %s\n", c.Consequence)
			}
		}
	}
}
