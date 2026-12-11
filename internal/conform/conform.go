// Package conform checks that an application's code still matches its model: that what is
// generated is current, and that what people write exists wherever the model needs it.
//
// It is the loop's last gate. The model is the specification, so a check that fails here is
// either code that hasn't caught up with the model, or a model that should change.
package conform

import (
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/howarddierking/event-model-binding-axon/internal/diag"
	"github.com/howarddierking/event-model-binding-axon/internal/gen"
	"github.com/howarddierking/event-model-binding-axon/internal/model"
)

// Options says where the code is.
type Options struct {
	Gen          gen.Options
	GeneratedDir string
	SourcesDir   string
	TestsDir     string
	EdgeDirs     []string // the delivery layer, where a refusal of a malformed request may live
}

// Check runs every conformance rule and returns what fails.
func Check(m *model.Model, opt Options) diag.List {
	var d diag.List
	c := &checker{m: m, opt: opt, d: &d}

	var err error
	if c.generated, err = readSources(opt.GeneratedDir); err != nil {
		d.Errorf(opt.GeneratedDir, 0, "%v", err)
		return d
	}
	if c.written, err = readSources(opt.SourcesDir); err != nil {
		d.Errorf(opt.SourcesDir, 0, "%v", err)
		return d
	}
	if c.tests, err = readSources(opt.TestsDir); err != nil {
		d.Errorf(opt.TestsDir, 0, "%v", err)
		return d
	}
	for _, dir := range opt.EdgeDirs {
		edge, err := readSources(dir)
		if err != nil {
			d.Errorf(dir, 0, "%v", err)
			return d
		}
		c.edge = append(c.edge, edge...)
	}

	c.generatedIsCurrent()
	c.noShadowing()
	c.slices()
	c.rowsUsed()
	c.refusals()
	c.strayPackages()
	return d
}

type checker struct {
	m   *model.Model
	opt Options
	d   *diag.List

	generated, written, tests, edge []source
}

func (c *checker) pkg(sliceID string) string {
	return c.opt.Gen.Package + "." + gen.SlicePackage(sliceID)
}

// generatedIsCurrent regenerates in memory and compares with what is on disk.
func (c *checker) generatedIsCurrent() {
	want, err := gen.Generate(c.m, c.opt.Gen)
	if err != nil {
		c.d.Errorf(c.m.Source, 0, "%v", err)
		return
	}
	have := map[string]string{}
	for _, s := range c.generated {
		rel, _ := filepath.Rel(c.opt.GeneratedDir, s.path)
		have[rel] = s.text
	}
	var stale []string
	for rel, text := range want {
		if have[rel] != text {
			stale = append(stale, rel)
		}
	}
	for rel := range have {
		if _, ok := want[rel]; !ok {
			stale = append(stale, rel)
		}
	}
	if len(stale) > 0 {
		sort.Strings(stale)
		c.d.Errorf(c.opt.GeneratedDir, 0, "generated code is out of date with the model (%d files, first %s): run emb generate",
			len(stale), stale[0])
	}
}

// noShadowing: a written class with a generated class's name is a hand-made copy of something
// the model fixes. It is the drift generation exists to prevent, and the compiler would refuse
// the duplicate anyway.
func (c *checker) noShadowing() {
	generated := map[string]bool{}
	for _, s := range c.generated {
		generated[s.pkg+"."+className(s)] = true
	}
	for _, s := range c.written {
		if generated[s.pkg+"."+className(s)] {
			c.d.Errorf(s.path, 1, "%s.%s is generated from the model; delete this copy", s.pkg, className(s))
		}
	}
}

var (
	eventHandlerRe = regexp.MustCompile(`@EventHandler\b[^{;]*?\(\s*(?:final\s+)?(?:@[\w.]+\s+)*(\w+)\s+\w+`)
	sliceIDRe      = func(id string) *regexp.Regexp {
		return regexp.MustCompile(`ModelSlice[\s\S]*?"` + regexp.QuoteMeta(id) + `"`)
	}
)

func (c *checker) slices() {
	for i := range c.m.Slices {
		s := &c.m.Slices[i]
		pkg := c.pkg(s.ID)
		written := inPackage(c.written, pkg)

		if declaring := firstMatch(written, sliceIDRe(s.ID)); declaring == nil {
			c.d.Errorf(c.m.Source, s.Line, "slice %s: no ModelSlice names %q in %s, so its work isn't traced as the slice (INV-10)", s.ID, s.ID, pkg)
		} else {
			c.registered(s, declaring)
		}

		switch s.Pattern {
		case model.PatternCommand:
			for _, cmd := range c.commandsOf(s) {
				c.commandHandler(s, cmd, written)
			}
		case model.PatternAutomation, model.PatternTranslation:
			for _, cmd := range c.commandsOf(s) {
				if !anyContains(written, "new "+gen.Pascal(cmd.Label)+"(") {
					c.d.Errorf(c.m.Source, s.Line, "slice %s: nothing in %s issues %s", s.ID, pkg, cmd.Label)
				}
				c.commandHandler(s, cmd, written)
			}
		case model.PatternView:
			c.projection(s, written)
		}

		if s.Spec != nil {
			c.testsOf(s)
		}
	}
}

// rowsUsed: written code uses every generated read-model row. A View that keeps its own row type
// instead has a hand-made copy of the model's shape under another name, which drifts from the
// model without anything noticing. The edge counts, since an adapter may be the only user of a
// single-value read model.
func (c *checker) rowsUsed() {
	written := append(append([]source{}, c.written...), c.edge...)
	for i := range c.m.Elements {
		e := &c.m.Elements[i]
		if e.Kind != model.KindReadModel {
			continue
		}
		row := gen.RowName(e)
		if !anyMatch(written, regexp.MustCompile(`\b`+row+`\b`)) {
			c.d.Errorf(c.m.Source, e.Line, "no written code uses %s, the row the model declares for %s: the View should read and write it rather than a type of its own",
				row, e.Label)
		}
	}
}

// registered: the class declaring the slice's ModelSlice, normally <Slice>Configuration, is used
// from outside the slice's package. That use is what registers the slice with the application;
// without it the slice compiles and passes its own tests, but the running application never
// handles its command or folds its events.
func (c *checker) registered(s *model.Slice, declaring *source) {
	name := className(*declaring)
	use := regexp.MustCompile(`\b` + name + `\b`)
	for _, src := range c.written {
		if src.pkg != declaring.pkg && use.MatchString(src.text) {
			return
		}
	}
	c.d.Errorf(declaring.path, 1, "slice %s: nothing outside %s uses %s, so the slice is never registered with the application",
		s.ID, declaring.pkg, name)
}

// commandsOf are the commands a slice issues.
func (c *checker) commandsOf(s *model.Slice) []*model.Element {
	var out []*model.Element
	for _, id := range s.Members {
		if e, ok := c.m.Element(id); ok && e.Kind == model.KindCommand {
			out = append(out, e)
		}
	}
	return out
}

// commandHandler: the written handler exists and decides from the generated boundary.
func (c *checker) commandHandler(s *model.Slice, cmd *model.Element, written []source) {
	name := gen.Pascal(cmd.Label)
	var handler *source
	for i := range written {
		if className(written[i]) == name+"CommandHandler" {
			handler = &written[i]
		}
	}
	switch {
	case handler == nil:
		c.d.Errorf(c.m.Source, s.Line, "slice %s: no %sCommandHandler in %s", s.ID, name, c.pkg(s.ID))
	case !strings.Contains(handler.text, "@CommandHandler"):
		c.d.Errorf(handler.path, 1, "%sCommandHandler has no @CommandHandler method", name)
	case len(cmd.Reads) > 0 && !strings.Contains(handler.text, name+"Boundary"):
		c.d.Errorf(handler.path, 1, "%sCommandHandler doesn't use %sBoundary, the boundary the model declares", name, name)
	}
}

// projection: every event the model feeds into the slice's read models has a handler.
func (c *checker) projection(s *model.Slice, written []source) {
	handled := map[string]bool{}
	for _, src := range written {
		for _, g := range eventHandlerRe.FindAllStringSubmatch(src.text, -1) {
			handled[g[1]] = true
		}
	}
	for _, e := range s.Edges {
		from, ok := c.m.Element(e.From)
		to, ok2 := c.m.Element(e.To)
		if !ok || !ok2 || from.Kind != model.KindDomainEvent || to.Kind != model.KindReadModel {
			continue
		}
		if !handled[gen.Pascal(from.Label)] {
			c.d.Errorf(c.m.Source, s.Line, "slice %s: no @EventHandler for %s in %s, but the model folds it into %s",
				s.ID, gen.Pascal(from.Label), c.pkg(s.ID), to.Label)
		}
	}
}

var (
	testMethodRe  = regexp.MustCompile(`@Test\b[\s\S]*?void\s+(\w+)\s*\(`)
	displayNameRe = regexp.MustCompile(`@DisplayName\(\s*"((?:[^"\\]|\\.)*)"\s*\)`)
)

// testsOf: every model test has a Java test, named for its title or carrying it as its
// @DisplayName.
func (c *checker) testsOf(s *model.Slice) {
	methods, names := map[string]bool{}, map[string]bool{}
	for _, src := range inPackage(c.tests, c.pkg(s.ID)) {
		for _, g := range testMethodRe.FindAllStringSubmatch(src.text, -1) {
			methods[g[1]] = true
		}
		for _, g := range displayNameRe.FindAllStringSubmatch(src.text, -1) {
			names[strings.ReplaceAll(g[1], `\"`, `"`)] = true
		}
	}
	for _, t := range s.Spec.Tests {
		method := TestMethod(t.Title)
		if !methods[method] && !names[t.Title] {
			c.d.Errorf(s.Spec.File, t.Line, "model test %q has no Java test in %s: name it %s() or give it @DisplayName(%q)",
				t.Title, c.pkg(s.ID), method, t.Title)
		}
	}
}

// TestMethod is the method name a model test's title maps to: camelCase, with apostrophes
// dropped rather than splitting words, and %, & and + spelled out. "Refuses a booking that
// doesn't exist" -> refusesABookingThatDoesntExist; "Holds 75% of the cost" ->
// holds75PercentOfTheCost.
func TestMethod(title string) string {
	title = strings.NewReplacer("'", "", "’", "", "%", " percent ", "&", " and ", "+", " plus ").Replace(title)
	return gen.Camel(title)
}

var (
	refusalRe = regexp.MustCompile(`extends\s+DomainRuleViolatedException`)
	codeRe    = regexp.MustCompile(`super\(\s*"([a-z0-9]+(?:-[a-z0-9]+)*)"`)
)

// refusals: every error code in the model's tests has a refusal class, or is enforced at the edge,
// and every refusal class's code is one the model uses.
//
// The edge counts because a refusal of a malformed request is decided before a command exists:
// the HTTP layer rejects it with a 400 that carries the model's code.
func (c *checker) refusals() {
	inCode := map[string]source{}
	for _, s := range c.written {
		if !refusalRe.MatchString(s.text) {
			continue
		}
		for _, g := range codeRe.FindAllStringSubmatch(s.text, -1) {
			inCode[g[1]] = s
		}
	}

	inModel := map[string]bool{}
	for _, s := range c.m.Slices {
		if s.Spec == nil {
			continue
		}
		for _, t := range s.Spec.Tests {
			for _, it := range t.Then {
				if it.Kind != model.KindError || it.Code == "" {
					continue
				}
				if !inModel[it.Code] {
					if _, ok := inCode[it.Code]; !ok && !anyContains(c.edge, `"`+it.Code+`"`) {
						c.d.Errorf(s.Spec.File, it.Line, "refusal %s has no class extending DomainRuleViolatedException, and the edge doesn't raise it", it.Code)
					}
				}
				inModel[it.Code] = true
			}
		}
	}
	codes := make([]string, 0, len(inCode))
	for code := range inCode {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		if !inModel[code] {
			s := inCode[code]
			c.d.Warnf(s.path, 1, "refusal code %s appears in no model test", code)
		}
	}
}

// strayPackages: a written package under the domain's base package that no slice owns, and
// that isn't one of the binding's shared packages, is likely a slice the model dropped.
func (c *checker) strayPackages() {
	known := map[string]bool{
		c.opt.Gen.Package:               true,
		c.opt.Gen.Package + ".events":   true,
		c.opt.Gen.Package + ".shared":   true,
		c.opt.Gen.Package + ".services": true,
	}
	for _, s := range c.m.Slices {
		known[c.pkg(s.ID)] = true
	}
	reported := map[string]bool{}
	for _, s := range c.written {
		if strings.HasPrefix(s.pkg+".", c.opt.Gen.Package+".") && !known[s.pkg] && !reported[s.pkg] {
			reported[s.pkg] = true
			c.d.Warnf(s.path, 1, "package %s belongs to no slice in the model", s.pkg)
		}
	}
}

func anyContains(sources []source, s string) bool {
	for _, src := range sources {
		if strings.Contains(src.text, s) {
			return true
		}
	}
	return false
}

func firstMatch(sources []source, re *regexp.Regexp) *source {
	for i := range sources {
		if re.MatchString(sources[i].text) {
			return &sources[i]
		}
	}
	return nil
}

func anyMatch(sources []source, re *regexp.Regexp) bool {
	for _, src := range sources {
		if re.MatchString(src.text) {
			return true
		}
	}
	return false
}
