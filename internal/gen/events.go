package gen

import (
	"strings"

	"github.com/howarddierking/event-model-binding-axon/internal/model"
)

// event writes a domain event record.
//
// The class name and the stored name are both the label in PascalCase ("Room Booked" ->
// RoomBooked), under the configured namespace. The stored name is permanent (INV-1): renaming the
// label renames the stored type, which emb diff reports as breaking.
func (g *generator) event(e *model.Element) {
	name := pascal(e.Label)
	f := newFile(g.eventsPackage())
	f.use("org.axonframework.messaging.eventhandling.annotation.Event", "org.axonframework.messaging.core.QualifiedName")

	f.line("/**")
	f.line(" * %s.", e.Label)
	f.line(" *")
	var who []string
	if w := g.writers(e.ID); len(w) > 0 {
		who = append(who, "Written by "+codeList(w)+".")
	}
	if r := g.readers(e.ID); len(r) > 0 {
		who = append(who, "Read by "+codeList(r)+".")
	}
	if len(who) > 0 {
		f.doc("", "<p>"+strings.Join(who, " "))
	}
	f.line(" */")
	f.line("@Event(namespace = %s.NAMESPACE, name = %s.NAME)", name, name)
	f.line("public record %s(", name)
	for i, fld := range e.Fields {
		f.useType(fld.Type)
		if fld.Tag {
			f.use("org.axonframework.eventsourcing.annotation.EventTag", g.sharedPackage()+"."+g.tagsClass())
			f.line("        @EventTag(key = %s.%s)", g.tagsClass(), constant(fld.Name))
		}
		sep := ","
		if i == len(e.Fields)-1 {
			sep = ""
		}
		f.line("        %s %s%s", javaType[fld.Type], fld.Name, sep)
	}
	f.line(") {")
	f.line("")
	f.line("    public static final String NAMESPACE = %q;", g.opt.Namespace)
	f.line("    public static final String NAME = %q;", name)
	f.line("")
	f.line("    /** The stored type. Use this in event criteria, never the class name. */")
	f.line("    public static final QualifiedName TYPE = new QualifiedName(NAMESPACE, NAME);")
	f.line("}")
	g.emit(f, name)
}

// writers are the slices with an edge from a command into this event.
func (g *generator) writers(eventID string) []string {
	var out []string
	for _, s := range g.m.Slices {
		for _, e := range s.Edges {
			if e.To == eventID {
				if from, ok := g.m.Element(e.From); ok && from.Kind == model.KindCommand && !contains(out, s.ID) {
					out = append(out, s.ID)
				}
			}
		}
	}
	return out
}

// readers are the slices that fold the event into a read model, or whose command's boundary
// reads it.
func (g *generator) readers(eventID string) []string {
	var out []string
	for _, s := range g.m.Slices {
		for _, e := range s.Edges {
			if e.From == eventID && !contains(out, s.ID) {
				out = append(out, s.ID)
			}
		}
		for _, id := range s.Members {
			cmd, ok := g.m.Element(id)
			if !ok || cmd.Kind != model.KindCommand {
				continue
			}
			for _, b := range cmd.Reads {
				if contains(b.Events, eventID) && !contains(out, s.ID) {
					out = append(out, s.ID)
				}
			}
		}
	}
	return out
}

// externalEvent writes the record for a message from outside, in the package of the slice it
// triggers. It is not stored: an external event becomes a command, never an event of ours.
func (g *generator) externalEvent(e *model.Element) {
	name := pascal(e.Label)
	f := newFile(g.pkg(g.owner[e.ID]))
	f.line("/**")
	f.doc("", e.Label+", from outside the system. Not stored: it becomes a command, and the domain decides. "+
		"Like a command, it is total: it arrives from outside, so every reference field is checked here.")
	f.line(" */")
	g.record(f, "public record "+name, e.Fields, guardRequired)
	g.emit(f, name)
}

// readModel writes the row record for a read model, in the package of the View slice that
// writes it. A read model with a * key is a table of rows, so its record is <Label>Row; one
// without is a single value, so its record is just <Label>.
func (g *generator) readModel(e *model.Element) {
	name := RowName(e)
	var keys []string
	for _, fld := range e.Fields {
		if fld.Tag {
			keys = append(keys, fld.Name)
		}
	}
	f := newFile(g.pkg(g.owner[e.ID]))
	f.line("/**")
	if len(keys) > 0 {
		f.line(" * One row of %s, keyed by %s.", e.Label, strings.Join(keys, " and "))
	} else {
		f.line(" * %s: a single value, not a table.", e.Label)
	}
	f.line(" */")
	g.record(f, "public record "+name, e.Fields, guardNone)
	g.emit(f, name)
}

// RowName is the record a read model's rows are generated as: <Label>Row when the read model has
// a * key, so it is a table of rows, and <Label> when it is a single value.
func RowName(e *model.Element) string {
	for _, fld := range e.Fields {
		if fld.Tag {
			return pascal(e.Label) + "Row"
		}
	}
	return pascal(e.Label)
}

func codeList(ids []string) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = "{@code " + id + "}"
	}
	switch len(parts) {
	case 1:
		return parts[0]
	case 2:
		return parts[0] + " and " + parts[1]
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
