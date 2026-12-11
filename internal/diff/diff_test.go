package diff

import (
	"strings"
	"testing"

	"github.com/howarddierking/event-model-binding-axon/internal/model"
)

// base is a two-slice model: a command that books, and a view that lists bookings.
func base() *model.Model {
	return &model.Model{
		SchemaVersion: model.SchemaVersion,
		Elements: []model.Element{
			{ID: "book", Kind: model.KindCommand, Label: "Book", Fields: []model.Field{{Name: "room", Type: "int"}},
				Reads: []model.Branch{{Events: []string{"added", "booked"}, By: []string{"room"}}}},
			{ID: "added", Kind: model.KindDomainEvent, Label: "Room Added", Fields: []model.Field{{Name: "room", Type: "int", Tag: true}}},
			{ID: "booked", Kind: model.KindDomainEvent, Label: "Room Booked", Fields: []model.Field{{Name: "room", Type: "int", Tag: true}}},
			{ID: "list", Kind: model.KindReadModel, Label: "Bookings", Fields: []model.Field{{Name: "room", Type: "int", Tag: true}}},
		},
		Slices: []model.Slice{
			{ID: "book_room", Pattern: model.PatternCommand, Edges: []model.Edge{{From: "book", To: "booked"}}, Members: []string{"book", "booked"},
				Spec: &model.Spec{Tests: []model.Test{{Title: "Books", Given: []model.Item{{Kind: model.KindDomainEvent, Label: "Room Added", Ref: "added"}}}}}},
			{ID: "list_bookings", Pattern: model.PatternView, Edges: []model.Edge{{From: "booked", To: "list"}}, Members: []string{"booked", "list"}},
		},
	}
}

func element(m *model.Model, id string) *model.Element {
	e, _ := m.Element(id)
	return e
}

func impacted(r *Result) string {
	var ids []string
	for _, im := range r.Slices {
		ids = append(ids, im.Slice)
	}
	return strings.Join(ids, ",")
}

func TestNoChanges(t *testing.T) {
	r := Compare(base(), base())
	if len(r.Changes) != 0 || len(r.Slices) != 0 {
		t.Errorf("want nothing, got %+v", r)
	}
}

func TestEventChangesAndWhatTheyMeanForStoredEvents(t *testing.T) {
	cases := []struct {
		name      string
		change    func(m *model.Model)
		evolution string
		slices    string // the slices that must be regenerated
	}{
		{"field added", func(m *model.Model) {
			e := element(m, "booked")
			e.Fields = append(e.Fields, model.Field{Name: "price", Type: "decimal"})
		}, NeedsDefault, "book_room,list_bookings"},
		{"tagged field added", func(m *model.Model) {
			e := element(m, "booked")
			e.Fields = append(e.Fields, model.Field{Name: "guest", Type: "string", Tag: true})
		}, Breaking, "book_room,list_bookings"},
		{"field removed", func(m *model.Model) {
			e := element(m, "booked")
			e.Fields = nil
		}, Compatible, "book_room,list_bookings"},
		{"field type changed", func(m *model.Model) {
			element(m, "booked").Fields[0].Type = "string"
		}, Breaking, "book_room,list_bookings"},
		{"tag added to a field", func(m *model.Model) {
			element(m, "added").Fields = append(element(m, "added").Fields, model.Field{Name: "x", Type: "int"})
			element(m, "added").Fields[1].Tag = true
		}, Breaking, "book_room"},
		{"label changed", func(m *model.Model) {
			element(m, "booked").Label = "Room Reserved"
		}, Breaking, "book_room,list_bookings"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cur := base()
			tc.change(cur)
			r := Compare(base(), cur)
			if len(r.StoredEvents) == 0 {
				t.Fatalf("no stored-event change reported: %+v", r.Changes)
			}
			if got := r.StoredEvents[0].Evolution; got != tc.evolution {
				t.Errorf("evolution = %s, want %s", got, tc.evolution)
			}
			if got := impacted(r); got != tc.slices {
				t.Errorf("slices = %s, want %s", got, tc.slices)
			}
		})
	}
}

// Room Added is not a member of book_room, but its command reads it and its tests give it.
func TestTracesAnEventToTheCommandsThatReadIt(t *testing.T) {
	cur := base()
	element(cur, "added").Fields = append(element(cur, "added").Fields, model.Field{Name: "floor", Type: "int"})
	r := Compare(base(), cur)
	if got := impacted(r); got != "book_room" {
		t.Fatalf("slices = %s, want book_room", got)
	}
	reasons := strings.Join(r.Slices[0].Reasons, "\n")
	for _, want := range []string{"its boundary reads added: field added floor: int", "its tests use added: field added floor: int"} {
		if !strings.Contains(reasons, want) {
			t.Errorf("want reason %q, got:\n%s", want, reasons)
		}
	}
}

func TestSliceAndSpecChanges(t *testing.T) {
	cur := base()
	cur.Slices[0].Spec.Tests[0].Then = []model.Item{{Kind: model.KindError, Code: "room-taken"}}
	cur.Slices[0].Spec.Tests = append(cur.Slices[0].Spec.Tests, model.Test{Title: "Refuses"})
	cur.Slices = append(cur.Slices[:1], model.Slice{ID: "new_slice", Pattern: model.PatternView}) // list_bookings is gone

	r := Compare(base(), cur)
	byID := map[string]Impact{}
	for _, im := range r.Slices {
		byID[im.Slice] = im
	}
	if byID["new_slice"].Status != "added" || byID["list_bookings"].Status != "removed" || byID["book_room"].Status != "changed" {
		t.Fatalf("impacts = %+v", r.Slices)
	}
	reasons := strings.Join(byID["book_room"].Reasons, "\n")
	for _, want := range []string{"test changed Books", "test added Refuses"} {
		if !strings.Contains(reasons, want) {
			t.Errorf("want %q in:\n%s", want, reasons)
		}
	}
}

func TestMovingATestIsNotAChange(t *testing.T) {
	cur := base()
	cur.Slices[0].Spec.Tests[0].Line = 99
	cur.Slices[0].Spec.Tests[0].Given[0].Line = 100
	if r := Compare(base(), cur); len(r.Changes) != 0 {
		t.Errorf("line numbers alone changed, got %+v", r.Changes)
	}
}

func TestAnExplicitAndADerivedAxisAreTheSameBoundary(t *testing.T) {
	cur := base()
	element(cur, "book").Reads[0].Derived = true
	if r := Compare(base(), cur); len(r.Changes) != 0 {
		t.Errorf("want no change, got %+v", r.Changes)
	}
}
