package gen

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/howarddierking/event-model-cli/model"
)

// Options is what generation needs besides the model.
type Options struct {
	Package   string // the domain's base package, e.g. com.hotel.core
	Namespace string // the stored events' namespace, e.g. hotel
	Source    string // the model file, named in each file's header
}

// Generated is the set of files one run produces: path (relative to the generated source root)
// to contents.
type Generated map[string]string

// Generate works out every file the model fixes. It returns an error when the model can't be
// laid out as Java, such as a command that belongs to no slice.
func Generate(m *model.Model, opt Options) (Generated, error) {
	g := &generator{m: m, opt: opt, out: Generated{}, owner: map[string]string{}}
	if err := g.assignPackages(); err != nil {
		return nil, err
	}
	g.tags()
	for i := range m.Elements {
		e := &m.Elements[i]
		switch e.Kind {
		case model.KindDomainEvent:
			g.event(e)
		case model.KindCommand:
			g.command(e)
		case model.KindExternalEvent:
			g.externalEvent(e)
		case model.KindReadModel:
			g.readModel(e)
		}
	}
	g.services()
	return g.out, nil
}

type generator struct {
	m     *model.Model
	opt   Options
	out   Generated
	owner map[string]string // element id -> the slice package its code goes in
}

func (g *generator) pkg(sub string) string {
	if sub == "" {
		return g.opt.Package
	}
	return g.opt.Package + "." + sub
}

func (g *generator) eventsPackage() string { return g.pkg("events") }
func (g *generator) sharedPackage() string { return g.pkg("shared") }
func (g *generator) tagsClass() string     { return pascal(g.opt.Namespace) + "Tags" }

func (g *generator) emit(f *file, class string) {
	path := filepath.Join(strings.ReplaceAll(f.pkg, ".", string(filepath.Separator)), class+".java")
	g.out[path] = f.String(g.opt.Source)
}

// assignPackages decides which slice's package each command, external event and read model
// belongs in. A command goes with the slice that issues it; an external event with the slice it
// triggers; a read model with the View slice that writes it.
func (g *generator) assignPackages() error {
	for _, s := range g.m.Slices {
		for _, e := range s.Edges {
			to, _ := g.m.Element(e.To)
			from, _ := g.m.Element(e.From)
			if to != nil && to.Kind == model.KindCommand {
				g.claim(to.ID, s.ID)
			}
			if from != nil && from.Kind == model.KindExternalEvent {
				g.claim(from.ID, s.ID)
			}
			if to != nil && to.Kind == model.KindReadModel && s.Pattern == model.PatternView {
				g.claim(to.ID, s.ID)
			}
		}
	}
	// A read model no View slice writes still needs a home: the first slice that mentions it.
	for _, s := range g.m.Slices {
		for _, id := range s.Members {
			if e, ok := g.m.Element(id); ok && e.Kind == model.KindReadModel {
				g.claim(id, s.ID)
			}
		}
	}
	var orphans []string
	for _, e := range g.m.Elements {
		if (e.Kind == model.KindCommand || e.Kind == model.KindReadModel || e.Kind == model.KindExternalEvent) && g.owner[e.ID] == "" {
			orphans = append(orphans, e.Kind+" "+e.ID)
		}
	}
	if len(orphans) > 0 {
		return fmt.Errorf("these belong to no slice, so there is no package to put them in: %s", strings.Join(orphans, ", "))
	}
	return nil
}

func (g *generator) claim(id, sliceID string) {
	if g.owner[id] == "" {
		g.owner[id] = slicePackage(sliceID)
	}
}

// tags writes the tag vocabulary: one constant for every field marked * on any event. Keeping
// every key in one generated place means a boundary and an event can't disagree about one.
func (g *generator) tags() {
	var names []string
	seen := map[string]bool{}
	for _, e := range g.m.Elements {
		if e.Kind != model.KindDomainEvent {
			continue
		}
		for _, f := range e.Fields {
			if f.Tag && !seen[f.Name] {
				seen[f.Name] = true
				names = append(names, f.Name)
			}
		}
	}
	sort.Strings(names)

	f := newFile(g.sharedPackage())
	f.line("/**")
	f.line(" * The tag keys: every field the model marks * on an event. A boundary selects events by these")
	f.line(" * keys, and an event is written with them, so both sides use these constants (INV-4).")
	f.line(" */")
	f.line("public final class %s {", g.tagsClass())
	for _, n := range names {
		f.line("")
		f.line("    /** Events that carry *%s: %s. */", n, strings.Join(g.eventsTagged(n), ", "))
		f.line("    public static final String %s = %q;", constant(n), n)
	}
	f.line("")
	f.line("    private %s() {", g.tagsClass())
	f.line("    }")
	f.line("}")
	g.emit(f, g.tagsClass())
}

func (g *generator) eventsTagged(field string) []string {
	var out []string
	for _, e := range g.m.Elements {
		if e.Kind != model.KindDomainEvent {
			continue
		}
		if fld, ok := e.Field(field); ok && fld.Tag {
			out = append(out, e.Label)
		}
	}
	return out
}
