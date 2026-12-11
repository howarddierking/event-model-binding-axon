package compile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/howarddierking/event-model-binding-axon/internal/model"
)

// writeModel puts a model, and any slice specs, in a temporary directory and returns the model's
// path. specs maps a file name to its contents.
func writeModel(t *testing.T, body string, specs map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "model.md")
	text := "# test\n\n```mermaid\neventModel\n" + body + "\n```\n"
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if len(specs) > 0 {
		sdir := SpecsDir(path)
		if err := os.Mkdir(sdir, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, text := range specs {
			if err := os.WriteFile(filepath.Join(sdir, name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	return path
}

// messages returns every diagnostic as file-free text, one per line, for matching.
func messages(t *testing.T, path string) (*model.Model, string) {
	t.Helper()
	m, diags := Load(path)
	var b strings.Builder
	for _, d := range diags.Sorted() {
		b.WriteString(string(d.Severity) + ": " + d.Message + "\n")
	}
	return m, b.String()
}

const registerModel = `
	actor Guest
	ui:Guest reg_ui["Registration UI"] {
		email: string
	}
	command Register {
		email: string
		name: string
	}
		reads [Registered]
	domainEvent Registered {
		*email: string
		name: string
	}
	slice register["Register"]
		reg_ui-->Register
		Register-->Registered
`

func TestDerivesTheAxisWhenExactlyOneFits(t *testing.T) {
	m, msgs := messages(t, writeModel(t, registerModel, nil))
	if msgs != "" {
		t.Fatalf("unexpected diagnostics:\n%s", msgs)
	}
	cmd, _ := m.Element("Register")
	if got := cmd.Reads[0]; len(got.By) != 1 || got.By[0] != "email" || !got.Derived {
		t.Errorf("reads = %+v, want by email, derived", got)
	}
	if s := m.Slices[0]; s.Pattern != model.PatternCommand || strings.Join(s.Members, ",") != "reg_ui,Register,Registered" {
		t.Errorf("slice = %s %v", s.Pattern, s.Members)
	}
}

// Each case is a model that breaks one rule, and the message that must say so.
func TestRefusesModelsThatBreakTheGrammar(t *testing.T) {
	cases := []struct {
		name, body, want string
	}{
		{"ambiguous axis",
			`command c {
				a: string
				b: string
			}
				reads [e]
			domainEvent e {
				*a: string
				*b: string
			}`,
			"more than one axis fits (a, b)"},
		{"no axis",
			`command c {
				a: string
			}
				reads [e]
			domainEvent e {
				b: string
			}`,
			"no field of c is a tag axis on every event"},
		{"axis not tagged on the event",
			`command c {
				a: string
			}
				reads [e] by a
			domainEvent e {
				a: string
			}`,
			"e has no *a tag axis"},
		{"axis not on the command",
			`command c {
				b: string
			}
				reads [e] by a
			domainEvent e {
				*a: string
			}`,
			"c reads by a, but has no a field"},
		{"reads an undeclared event",
			`command c {
				a: string
			}
				reads [nope] by a`,
			"c reads nope, which is not declared"},
		{"edge to nothing",
			`command c
			c --> nowhere`,
			"names nowhere, which is not declared"},
		{"type outside the DSL",
			`command c {
				a: integer
			}`,
			`has type "integer", which is not a DSL type`},
		{"star on a command",
			`command c {
				*a: string
			}`,
			"only an event's tag axes and a read model's row key are"},
		{"reads after something other than a command",
			`domainEvent e {
				*a: string
			}
				reads [e] by a`,
			"a reads clause must follow a command"},
		{"unclosed data section",
			`command c {
				a: string`,
			"never closed"},
		{"line outside the grammar",
			`command c
			event e`,
			`not part of the eventModel grammar: "event e"`},
		{"ui without an actor",
			`ui screen`,
			"needs an owning actor"},
		{"duplicate id",
			`command c
			command c`,
			"c is already declared"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, msgs := messages(t, writeModel(t, "\tactor A\n"+tc.body, nil))
			if !strings.Contains(msgs, tc.want) {
				t.Errorf("want a diagnostic containing %q, got:\n%s", tc.want, msgs)
			}
		})
	}
}

func TestKeepsLabelsWrittenInsideReads(t *testing.T) {
	body := `command c {
		a: string
	}
		reads [e["Something Happened"]] by a
	domainEvent e {
		*a: string
	}`
	m, msgs := messages(t, writeModel(t, body, nil))
	if msgs != "" {
		t.Fatalf("unexpected diagnostics:\n%s", msgs)
	}
	if got := m.Elements[0].Reads[0].Events; len(got) != 1 || got[0] != "e" {
		t.Errorf("events = %v, want [e]", got)
	}
}

const bookingSpec = "# Register\n\n<!-- slice id: register -->\n\n## Description\n\nRegisters a guest.\n\n" +
	"## Services\n\n```yaml\ncalls:\n  - name: Check Email\n    service: Email Verifier\n    caller: Register\n" +
	"    when: Always.\n    request:\n      email: string\n    reply:\n      valid: boolean\n      reason: string\n```\n\n" +
	"## Tests\n\n```mermaid\nsliceTests\n" + `	test["Registers a guest"]
		given
			response["Check Email"] {
				valid: boolean = true
			}
		when
			command["Register"] {
				email: string = "ada@example.com"
			}
		then
			domainEvent["Registered"] {
				email: string = "ada@example.com"
			}

	# A comment is skipped.
	test["Refuses a second registration"]
		given
			domainEvent["Registered"] { email: string = "ada@example.com" }
		when
			command["Register"]
		then
			error guest-already-registered["A guest cannot be registered more than once"]

	test["Does nothing"]
		given
		when
			command["Register"]
		then
` + "```\n"

func TestReadsAndResolvesASpec(t *testing.T) {
	m, msgs := messages(t, writeModel(t, registerModel, map[string]string{"register.md": bookingSpec}))
	if msgs != "" {
		t.Fatalf("unexpected diagnostics:\n%s", msgs)
	}
	spec := m.Slices[0].Spec
	if spec == nil {
		t.Fatal("the slice has no spec")
	}
	if spec.Title != "Register" || spec.Description != "Registers a guest." {
		t.Errorf("title %q, description %q", spec.Title, spec.Description)
	}
	call := spec.Services[0]
	if call.Name != "Check Email" || call.Caller != "Register" || len(call.Reply) != 2 || call.Reply[0].Name != "valid" || call.Reply[1].Name != "reason" {
		t.Errorf("call = %+v (reply fields must keep their declared order)", call)
	}
	if len(spec.Tests) != 3 {
		t.Fatalf("tests = %d, want 3", len(spec.Tests))
	}
	first := spec.Tests[0]
	if first.Given[0].Kind != model.KindResponse || first.Given[0].Ref != "Check Email" {
		t.Errorf("response = %+v", first.Given[0])
	}
	if first.When[0].Ref != "Register" || first.Then[0].Ref != "Registered" {
		t.Errorf("when/then refs = %q, %q", first.When[0].Ref, first.Then[0].Ref)
	}
	if v := first.When[0].Fields[0]; v.Value == nil || *v.Value != `"ada@example.com"` {
		t.Errorf("example value = %v, want the raw text", v.Value)
	}
	refusal := spec.Tests[1]
	if refusal.Given[0].Fields[0].Name != "email" {
		t.Errorf("one-line data section not read: %+v", refusal.Given[0])
	}
	if e := refusal.Then[0]; e.Kind != model.KindError || e.Code != "guest-already-registered" {
		t.Errorf("error = %+v", e)
	}
	if nothing := spec.Tests[2]; len(nothing.Then) != 0 || len(nothing.Given) != 0 {
		t.Errorf("an empty then asserts nothing happened, got %+v", nothing.Then)
	}
}

func TestRefusesTestsThatContradictTheModel(t *testing.T) {
	cases := []struct {
		name, from, to, want string
	}{
		{"response to an undeclared call", `response["Check Email"]`, `response["Check Phone"]`, `names no call in this spec's ## Services`},
		{"response field not in the reply", `valid: boolean = true`, `score: int = 3`, "which the reply of Check Email does not declare"},
		{"field the event doesn't declare", "domainEvent[\"Registered\"] {\n\t\t\t\temail: string = \"ada@example.com\"", "domainEvent[\"Registered\"] {\n\t\t\t\tphone: string = \"555\"", "which Registered does not declare"},
		{"field with the wrong type", "command[\"Register\"] {\n\t\t\t\temail: string", "command[\"Register\"] {\n\t\t\t\temail: int", "declares it string"},
		{"element that doesn't exist", `command["Register"]`, `command["Sign Up"]`, `names no declared command`},
		{"misspelled kind", `domainEvent["Registered"] { email`, `domianEvent["Registered"] { email`, "unrecognized test item"},
		{"caller outside the slice", `caller: Register`, `caller: Someone`, "which is not an element of slice register"},
		{"code on something other than an error", `command["Register"]`, `command bad-code["Register"]`, "only an error item carries a code"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(bookingSpec, tc.from) {
				t.Fatalf("test setup: %q is not in the spec", tc.from)
			}
			spec := strings.Replace(bookingSpec, tc.from, tc.to, 1)
			_, msgs := messages(t, writeModel(t, registerModel, map[string]string{"register.md": spec}))
			if !strings.Contains(msgs, tc.want) {
				t.Errorf("want a diagnostic containing %q, got:\n%s", tc.want, msgs)
			}
		})
	}
}

func TestWarnsAboutMissingAndOrphanSpecs(t *testing.T) {
	orphan := "# Gone\n\n<!-- slice id: gone -->\n"
	_, msgs := messages(t, writeModel(t, registerModel, map[string]string{"gone.md": orphan}))
	for _, want := range []string{"warning: slice register has no spec", "warning: spec for slice gone, which the model does not declare"} {
		if !strings.Contains(msgs, want) {
			t.Errorf("want %q, got:\n%s", want, msgs)
		}
	}
}

// The hotel model is the binding's reference: a complete model that a working application was
// built from. It must read with no diagnostics at all.
func TestReadsTheHotelModel(t *testing.T) {
	m, msgs := messages(t, filepath.Join("..", "..", "testdata", "hotel", "blueprint_dsl_dcb.md"))
	if msgs != "" {
		t.Fatalf("the hotel model should be clean, got:\n%s", msgs)
	}
	if len(m.Slices) != 21 || len(m.Elements) != 47 {
		t.Errorf("slices %d, elements %d; want 21 and 47", len(m.Slices), len(m.Elements))
	}

	tests, withSpec := 0, 0
	for _, s := range m.Slices {
		if s.Spec != nil {
			withSpec++
			tests += len(s.Spec.Tests)
		}
	}
	if withSpec != 21 || tests != 141 {
		t.Errorf("specs %d, tests %d; want 21 and 141", withSpec, tests)
	}

	book, _ := m.Element("bookRoom")
	if got := branches(book.Reads); got != "[roomAdded booked checkedOut] by roomNumber; [Registered] by email" {
		t.Errorf("Book Room's boundary = %s", got)
	}
}

func branches(bs []model.Branch) string {
	var parts []string
	for _, b := range bs {
		parts = append(parts, "["+strings.Join(b.Events, " ")+"] by "+strings.Join(b.By, "+"))
	}
	return strings.Join(parts, "; ")
}
