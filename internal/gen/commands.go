package gen

import (
	"strings"

	"github.com/howarddierking/event-model-binding-axon/internal/model"
)

// command writes a command's record and, when it has a boundary, the key the boundary is
// selected by and the boundary itself.
func (g *generator) command(c *model.Element) {
	name := pascal(c.Label)
	pkg := g.pkg(g.owner[c.ID])
	axes := g.axes(c)

	f := newFile(pkg)
	f.line("/**")
	f.line(" * %s. Every field is required (INV-2).", c.Label)
	f.line(" */")
	var extra func()
	if len(axes) > 0 {
		f.use("org.axonframework.modelling.annotation.TargetEntityId")
		extra = func() {
			f.line("")
			f.line("    /** Selects this command's boundary: see {@link %sBoundary}. */", name)
			f.line("    @TargetEntityId")
			f.line("    private %sKey boundaryKey() {", name)
			f.line("        return new %sKey(%s);", name, strings.Join(fieldNames(axes), ", "))
			f.line("    }")
		}
	}
	g.recordWith(f, "", "public record "+name, c.Fields, guardRequired, extra)
	g.emit(f, name)

	if len(axes) == 0 {
		return
	}
	g.key(c, name, pkg, axes)
	g.boundary(c, name, pkg)
}

// axes are the command's fields its boundary selects on, in the order the branches name them.
func (g *generator) axes(c *model.Element) []model.Field {
	var out []model.Field
	for _, b := range c.Reads {
		for _, a := range b.By {
			if f, ok := c.Field(a); ok && !containsField(out, a) {
				out = append(out, f)
			}
		}
	}
	return out
}

func (g *generator) key(c *model.Element, name, pkg string, axes []model.Field) {
	f := newFile(pkg)
	f.line("/** The values %s's boundary selects events by. */", c.Label)
	g.record(f, "public record "+name+"Key", axes, guardNone)
	g.emit(f, name+"Key")
}

// boundary writes the command's consistency boundary as an event-sourced entity. It holds the
// events the model's reads clauses select, and nothing else: no decision, no derived state. The
// command handler, which people write, decides from them.
func (g *generator) boundary(c *model.Element, name, pkg string) {
	class := name + "Boundary"
	f := newFile(pkg)
	f.use(
		"org.axonframework.eventsourcing.annotation.EventCriteriaBuilder",
		"org.axonframework.eventsourcing.annotation.EventSourcedEntity",
		"org.axonframework.eventsourcing.annotation.EventSourcingHandler",
		"org.axonframework.eventsourcing.annotation.reflection.EntityCreator",
		"org.axonframework.eventsourcing.configuration.EventSourcedEntityModule",
		"org.axonframework.messaging.eventstreaming.EventCriteria",
		"org.axonframework.messaging.eventstreaming.Tag",
		"org.jspecify.annotations.Nullable",
		g.sharedPackage()+"."+g.tagsClass(),
		"java.util.ArrayList",
		"java.util.Collections",
		"java.util.List",
	)

	// Every event type the boundary reads, once, in the order the branches name them.
	var events []*model.Element
	for _, b := range c.Reads {
		for _, id := range b.Events {
			if e, ok := g.m.Element(id); ok && !containsElement(events, id) {
				events = append(events, e)
				f.use(g.eventsPackage() + "." + pascal(e.Label))
			}
		}
	}

	f.line("/**")
	f.line(" * The consistency boundary of %s, as the model declares it:", c.Label)
	f.line(" *")
	f.line(" * <pre>")
	for _, b := range c.Reads {
		f.line(" * reads [%s] by %s", strings.Join(b.Events, ", "), strings.Join(b.By, " and "))
	}
	f.line(" * </pre>")
	f.line(" *")
	f.line(" * <p>It holds every event the boundary selects, oldest first, and each type's events in a")
	f.line(" * list of their own. The command handler decides from them. When it appends, the event store")
	f.line(" * rejects the append if an event matching this boundary was stored after these were read.")
	f.line(" */")
	f.line("@EventSourcedEntity")
	f.line("public final class %s {", class)
	f.line("")
	f.line("    private final List<Object> events = new ArrayList<>();")
	for _, e := range events {
		f.line("    private final List<%s> %s = new ArrayList<>();", pascal(e.Label), camel(e.Label))
	}
	f.line("")
	f.line("    @EntityCreator")
	f.line("    %s() {", class)
	f.line("    }")
	f.line("")
	f.line("    /** Axon injects null for a boundary with no events yet. This is that boundary, empty. */")
	f.line("    public static %s orEmpty(@Nullable %s boundary) {", class, class)
	f.line("        return boundary != null ? boundary : new %s();", class)
	f.line("    }")
	f.line("")
	f.line("    /** Every event in the boundary, oldest first. */")
	f.line("    public List<Object> events() {")
	f.line("        return Collections.unmodifiableList(events);")
	f.line("    }")
	for _, e := range events {
		f.line("")
		f.line("    /** The %s events in the boundary, oldest first. */", e.Label)
		f.line("    public List<%s> %s() {", pascal(e.Label), camel(e.Label))
		f.line("        return Collections.unmodifiableList(%s);", camel(e.Label))
		f.line("    }")
	}
	for _, e := range events {
		f.line("")
		f.line("    @EventSourcingHandler")
		f.line("    void on(%s event) {", pascal(e.Label))
		f.line("        events.add(event);")
		f.line("        %s.add(event);", camel(e.Label))
		f.line("    }")
	}

	f.line("")
	f.line("    @EventCriteriaBuilder")
	f.line("    static EventCriteria criteria(%sKey key) {", name)
	branches := make([]string, len(c.Reads))
	for i, b := range c.Reads {
		var tags, types []string
		for _, a := range b.By {
			tags = append(tags, "Tag.of("+g.tagsClass()+"."+constant(a)+", String.valueOf(key."+a+"()))")
		}
		for _, id := range b.Events {
			if e, ok := g.m.Element(id); ok {
				types = append(types, pascal(e.Label)+".TYPE")
			}
		}
		branches[i] = "EventCriteria\n                .havingTags(" + strings.Join(tags, ", ") + ")\n                .andBeingOneOfTypes(" + strings.Join(types, ", ") + ")"
	}
	if len(branches) == 1 {
		f.line("        return %s;", branches[0])
	} else {
		f.line("        return EventCriteria.either(")
		for i, b := range branches {
			sep := ","
			if i == len(branches)-1 {
				sep = ");"
			}
			f.line("                %s%s", strings.ReplaceAll(b, "\n                .", "\n                        ."), sep)
		}
	}
	f.line("    }")
	f.line("")
	f.line("    /** Registers this boundary with Axon. */")
	f.line("    public static EventSourcedEntityModule<%sKey, %s> module() {", name, class)
	f.line("        return EventSourcedEntityModule.autodetected(%sKey.class, %s.class);", name, class)
	f.line("    }")
	f.line("}")
	g.emit(f, class)
}

func fieldNames(fields []model.Field) []string {
	out := make([]string, len(fields))
	for i, f := range fields {
		out[i] = f.Name
	}
	return out
}

func containsField(list []model.Field, name string) bool {
	for _, f := range list {
		if f.Name == name {
			return true
		}
	}
	return false
}

func containsElement(list []*model.Element, id string) bool {
	for _, e := range list {
		if e.ID == id {
			return true
		}
	}
	return false
}
