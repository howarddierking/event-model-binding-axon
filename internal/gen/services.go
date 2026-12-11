package gen

import (
	"sort"

	"github.com/howarddierking/event-model-binding-axon/internal/model"
)

// services writes one interface per outside service, gathering its calls from every slice's
// spec. Each call is a method taking a request record and returning that record's nested Reply.
//
// A call whose caller is a ui is made by the user's browser, straight to the service (card
// tokenization, say), so the server never makes it and the interface leaves it out.
func (g *generator) services() {
	type entry struct {
		call  model.Call
		slice string
	}
	byService := map[string][]entry{}
	for _, s := range g.m.Slices {
		if s.Spec == nil {
			continue
		}
		for _, c := range s.Spec.Services {
			if caller, ok := g.m.Element(c.Caller); ok && caller.Kind == model.KindUI {
				continue
			}
			byService[c.Service] = append(byService[c.Service], entry{c, s.ID})
		}
	}
	names := make([]string, 0, len(byService))
	for n := range byService {
		names = append(names, n)
	}
	sort.Strings(names)

	for _, service := range names {
		iface := pascal(service)
		f := newFile(g.pkg("services"))
		f.line("/**")
		f.line(" * Port for %s, a request/reply service outside the system. One method per call the", service)
		f.line(" * model's slices make. An adapter outside the domain implements it.")
		f.line(" */")
		f.line("public interface %s {", iface)
		for _, e := range byService[service] {
			c := e.call
			f.line("")
			f.line("    /** %s, called by {@code %s} in {@code %s}. */", c.Name, c.Caller, e.slice)
			f.line("    %s.Reply %s(%s request);", pascal(c.Name), camel(c.Name), pascal(c.Name))
		}
		for _, e := range byService[service] {
			c := e.call
			f.line("")
			g.recordWith(f, "    ", "record "+pascal(c.Name), c.Request, guardRequired, func() {
				f.line("")
				f.line("        /** The reply. Which fields are filled depends on the outcome. */")
				g.recordWith(f, "        ", "public record Reply", c.Reply, guardNullable, nil)
			})
		}
		f.line("}")
		g.emit(f, iface)
	}
}
