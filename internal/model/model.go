// Package model holds the binding's view of an event model: what `emb parse` produces from the
// DSL and the slice specs, and what every later step (diff, generation, conformance) reads.
//
// It is written out as JSON, so the struct tags are a contract. A change that would make an
// older snapshot read differently is a change to SchemaVersion.
package model

// SchemaVersion identifies the shape of the JSON below. Bump it when a field changes meaning or
// goes away; adding an optional field does not need a bump.
const SchemaVersion = 1

// Element kinds, as the eventModel DSL spells them.
const (
	KindUI            = "ui"
	KindCommand       = "command"
	KindDomainEvent   = "domainEvent"
	KindExternalEvent = "externalEvent"
	KindReadModel     = "readModel"
	KindAutomation    = "automation"
)

// Kinds that exist only in sliceTests, plus the parser's marker for a line it could not read.
const (
	KindError        = "error"
	KindNone         = "none"
	KindClock        = "clock"
	KindResponse     = "response"
	KindUnrecognized = "unrecognized"
)

// FieldTypes are the types the DSL allows on a field.
var FieldTypes = map[string]bool{
	"string": true, "int": true, "float": true, "decimal": true,
	"boolean": true, "date": true, "timestamp": true, "UUID": true,
}

// Slice patterns: the four canonical Event Modeling patterns, derived from a slice's edges.
const (
	PatternCommand      = "Command"
	PatternView         = "View"
	PatternAutomation   = "Automation"
	PatternTranslation  = "Translation"
	PatternUnclassified = "Unclassified"
)

// Model is a whole event model: its elements, the edges between them, and its slices.
type Model struct {
	SchemaVersion int       `json:"schemaVersion"`
	Source        string    `json:"source"`   // the model file, relative to where emb ran
	SpecsDir      string    `json:"specsDir"` // the <model>-slices directory, if there is one
	Actors        []string  `json:"actors"`   //
	Aggregates    []string  `json:"aggregates,omitempty"`
	Elements      []Element `json:"elements"` // in the order they are declared
	Edges         []Edge    `json:"edges"`    // every edge, top-level and inside slices
	Slices        []Slice   `json:"slices"`   // in the order they are declared
}

// Element is one declared node: a ui, command, event, read model or automation.
type Element struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"`
	Label     string   `json:"label"`               // the id when the model gives no label
	Actor     string   `json:"actor,omitempty"`     // ui and automation: the owning actor
	Aggregate string   `json:"aggregate,omitempty"` // domainEvent:<Aggregate>, in aggregate-style models
	Fields    []Field  `json:"fields,omitempty"`
	Reads     []Branch `json:"reads,omitempty"` // command only: its consistency boundary
	Line      int      `json:"line"`
}

// Field is a typed field in a data section. Tag is the leading `*`: on an event it marks a tag
// axis a boundary can select on; on a read model it marks part of the row key.
type Field struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Tag  bool   `json:"tag,omitempty"`
}

// Branch is one `reads [...] by ...` clause. A command's boundary is the OR of its branches; the
// axes within one branch are AND'd.
type Branch struct {
	Events  []string `json:"events"`
	By      []string `json:"by"`
	Derived bool     `json:"derived,omitempty"` // true when `by` was omitted and worked out
}

// Edge is a flow edge, `from --> to`.
type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Slice is a declared slice, its derived pattern, and its spec file when it has one.
type Slice struct {
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	Pattern     string   `json:"pattern"`
	Abbreviated bool     `json:"abbreviated,omitempty"` // event --> command with no view or automation
	Edges       []Edge   `json:"edges"`
	Members     []string `json:"members"` // element ids, in order of first appearance in Edges
	Spec        *Spec    `json:"spec,omitempty"`
	Line        int      `json:"line"`
}

// Spec is what a slice's spec file adds to the model: prose, service calls and tests.
type Spec struct {
	File        string `json:"file"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Services    []Call `json:"services,omitempty"`
	Tests       []Test `json:"tests"`
}

// Call is one request/reply call to an outside service, from the spec's `## Services`.
type Call struct {
	Name    string  `json:"name"`
	Service string  `json:"service"`
	Caller  string  `json:"caller"`
	When    string  `json:"when"`
	Request []Field `json:"request"`
	Reply   []Field `json:"reply"`
}

// Test is one Given/When/Then case. When is empty for a View test, which has no action; Then is
// empty for a test asserting that nothing happened.
type Test struct {
	Title string `json:"title"`
	Given []Item `json:"given"`
	When  []Item `json:"when"`
	Then  []Item `json:"then"`
	Line  int    `json:"line"`
}

// Item is one box in a test.
type Item struct {
	Kind   string  `json:"kind"`
	Label  string  `json:"label,omitempty"`
	Code   string  `json:"code,omitempty"` // error only: the stable error code
	Ref    string  `json:"ref,omitempty"`  // the element id, or the call name for a response
	Fields []Value `json:"fields,omitempty"`
	Raw    string  `json:"raw,omitempty"` // unrecognized only: the line as written
	Line   int     `json:"line"`
}

// Value is a field in a test item. Value is the example exactly as written after `=`, quotes and
// all (`"bk-001"`, `101`, `2026-08-10`); nil when the test gives only the type.
type Value struct {
	Name  string  `json:"name"`
	Type  string  `json:"type"`
	Value *string `json:"value,omitempty"`
}

// Element looks up an element by id.
func (m *Model) Element(id string) (*Element, bool) {
	for i := range m.Elements {
		if m.Elements[i].ID == id {
			return &m.Elements[i], true
		}
	}
	return nil, false
}

// Field looks up a field by name.
func (e *Element) Field(name string) (Field, bool) {
	for _, f := range e.Fields {
		if f.Name == name {
			return f, true
		}
	}
	return Field{}, false
}
