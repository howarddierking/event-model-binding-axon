package conform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/howarddierking/event-model-binding-axon/internal/gen"
	"github.com/howarddierking/event-model-cli/compile"
	"github.com/howarddierking/event-model-cli/model"
)

// A three-slice application: a command (register), a view (list_guests) and an automation
// (welcome). app() writes it out conforming; each test then breaks one thing.
const appModel = "```mermaid\neventModel\n" + `
	actor Guest
	actor System
	ui:Guest reg_ui["Registration UI"] {
		email: string
	}
	command Register {
		email: string
	}
		reads [Registered] by email
	domainEvent Registered {
		*email: string
	}
	readModel guests["Guest List"] {
		*email: string
	}
	automation:System welcomer["Welcomer"]
	command sendWelcome["Send Welcome"] {
		email: string
	}
		reads [welcomed] by email
	domainEvent welcomed["Welcome Sent"] {
		*email: string
	}
	slice register["Register"]
		reg_ui-->Register
		Register-->Registered
	slice list_guests["List Guests"]
		Registered-->guests
	slice welcome["Welcome"]
		guests-->welcomer
		welcomer-->sendWelcome
		sendWelcome-->welcomed
` + "```\n"

const registerSpec = "# Register\n\n<!-- slice id: register -->\n\n## Tests\n\n```mermaid\nsliceTests\n" + `
	test["Registers a guest"]
		when
			command["Register"]
		then
			domainEvent["Registered"]
	test["Refuses a second registration"]
		given
			domainEvent["Registered"]
		when
			command["Register"]
		then
			error guest-already-registered["Already registered"]
	test["Registers 100% of guests"]
		when
			command["Register"]
		then
			domainEvent["Registered"]
` + "```\n"

// The written code, by path under the source roots. main/ and test/ are the two roots.
func conformingSources() map[string]string {
	return map[string]string{
		"main/com/app/register/RegisterCommandHandler.java": `package com.app.register;
class RegisterCommandHandler {
    @CommandHandler
    void handle(Register command, @InjectEntity @Nullable RegisterBoundary boundary) { }
}`,
		"main/com/app/register/RegisterConfiguration.java": `package com.app.register;
public final class RegisterConfiguration {
    public static final ModelSlice SLICE = ModelSlice.handling("register", "Register", Register.class);
}`,
		"main/com/app/register/GuestAlreadyRegistered.java": `package com.app.register;
public class GuestAlreadyRegistered extends DomainRuleViolatedException {
    public GuestAlreadyRegistered() { super("guest-already-registered", "Already registered", HISTORY); }
}`,
		"main/com/app/listguests/GuestListProjection.java": `package com.app.listguests;
class GuestListProjection {
    static final ModelSlice SLICE = ModelSlice.handling("list_guests", "List Guests");
    @EventHandler
    void on(Registered event) { repository.save(new GuestListRow(event.email())); }
}`,
		"main/com/app/welcome/Welcomer.java": `package com.app.welcome;
public final class Welcomer {
    static final ModelSlice SLICE = ModelSlice.handling("welcome", "Welcome", SendWelcome.class);
    int sweep() { gateway.send(new SendWelcome("x")); return 1; }
}`,
		"main/com/app/welcome/SendWelcomeCommandHandler.java": `package com.app.welcome;
class SendWelcomeCommandHandler {
    @CommandHandler
    void handle(SendWelcome command, @InjectEntity @Nullable SendWelcomeBoundary boundary) { }
}`,
		"main/com/app/AppConfiguration.java": `package com.app;
final class AppConfiguration {
    static void configure(Configurer c) {
        RegisterConfiguration.configure(c);
        GuestListProjection.register(c);
        Welcomer.register(c);
    }
}`,
		"test/com/app/register/RegisterTest.java": `package com.app.register;
class RegisterTest {
    @Test
    void registersAGuest() { }

    @Test
    @DisplayName("Refuses a second registration")
    void refusal() { }

    @Test
    void registers100PercentOfGuests() { }
}`,
	}
}

type app struct {
	dir  string
	opts Options
}

// newApp writes the model, generates its code, and writes the given sources.
func newApp(t *testing.T, sources map[string]string) *app {
	t.Helper()
	dir := t.TempDir()
	modelPath := filepath.Join(dir, "model.md")
	os.WriteFile(modelPath, []byte(appModel), 0o644)
	os.Mkdir(compile.SpecsDir(modelPath), 0o755)
	os.WriteFile(filepath.Join(compile.SpecsDir(modelPath), "register.md"), []byte(registerSpec), 0o644)

	a := &app{dir: dir, opts: Options{
		Gen:          gen.Options{Package: "com.app", Namespace: "app", Source: "model.md"},
		GeneratedDir: filepath.Join(dir, "generated"),
		SourcesDir:   filepath.Join(dir, "main"),
		TestsDir:     filepath.Join(dir, "test"),
		EdgeDirs:     []string{filepath.Join(dir, "edge")},
	}}
	m := a.model(t)
	files, err := gen.Generate(m, a.opts.Gen)
	if err != nil {
		t.Fatal(err)
	}
	for rel, text := range files {
		path := filepath.Join(a.opts.GeneratedDir, rel)
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, []byte(text), 0o644)
	}
	for rel, text := range sources {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, []byte(text), 0o644)
	}
	return a
}

func (a *app) model(t *testing.T) *model.Model {
	t.Helper()
	m, diags := compile.Load(filepath.Join(a.dir, "model.md"))
	if diags.HasErrors() {
		t.Fatalf("model: %v", diags.Sorted())
	}
	return m
}

// findings runs the check and returns each finding as "severity: message", one per line.
func (a *app) findings(t *testing.T) string {
	t.Helper()
	d := Check(a.model(t), a.opts)
	var b strings.Builder
	for _, x := range d.Sorted() {
		b.WriteString(string(x.Severity) + ": " + x.Message + "\n")
	}
	return b.String()
}

func TestAConformingAppHasNoFindings(t *testing.T) {
	if got := newApp(t, conformingSources()).findings(t); got != "" {
		t.Errorf("want no findings, got:\n%s", got)
	}
}

func TestFindings(t *testing.T) {
	cases := []struct {
		name   string
		change func(src map[string]string)
		want   string
	}{
		{"handler doesn't use the generated boundary", func(s map[string]string) {
			s["main/com/app/register/RegisterCommandHandler.java"] = strings.Replace(s["main/com/app/register/RegisterCommandHandler.java"], "RegisterBoundary", "State", 1)
		}, "error: RegisterCommandHandler doesn't use RegisterBoundary"},
		{"no handler", func(s map[string]string) {
			delete(s, "main/com/app/register/RegisterCommandHandler.java")
		}, "error: slice register: no RegisterCommandHandler in com.app.register"},
		{"no ModelSlice", func(s map[string]string) {
			delete(s, "main/com/app/register/RegisterConfiguration.java")
		}, `error: slice register: no ModelSlice names "register"`},
		{"projection misses an event", func(s map[string]string) {
			s["main/com/app/listguests/GuestListProjection.java"] = strings.Replace(s["main/com/app/listguests/GuestListProjection.java"], "Registered event", "Other event", 1)
		}, "error: slice list_guests: no @EventHandler for Registered"},
		{"automation never issues its command", func(s map[string]string) {
			s["main/com/app/welcome/Welcomer.java"] = strings.Replace(s["main/com/app/welcome/Welcomer.java"], "new SendWelcome(", "skip(", 1)
		}, "error: slice welcome: nothing in com.app.welcome issues Send Welcome"},
		{"model test with no Java test", func(s map[string]string) {
			s["test/com/app/register/RegisterTest.java"] = strings.Replace(s["test/com/app/register/RegisterTest.java"], "registersAGuest", "somethingElse", 1)
		}, `error: model test "Registers a guest" has no Java test in com.app.register: name it registersAGuest()`},
		{"refusal with no class", func(s map[string]string) {
			delete(s, "main/com/app/register/GuestAlreadyRegistered.java")
		}, "error: refusal guest-already-registered has no class"},
		{"refusal code the model doesn't have", func(s map[string]string) {
			s["main/com/app/register/Extra.java"] = `package com.app.register;
class Extra extends DomainRuleViolatedException { Extra() { super("made-up-rule", "x", HISTORY); } }`
		}, "warning: refusal code made-up-rule appears in no model test"},
		{"a written copy of a generated class", func(s map[string]string) {
			s["main/com/app/register/Register.java"] = "package com.app.register;\npublic record Register(String email) { }"
		}, "error: com.app.register.Register is generated from the model; delete this copy"},
		{"a View keeps its own row type", func(s map[string]string) {
			s["main/com/app/listguests/GuestListProjection.java"] = strings.Replace(s["main/com/app/listguests/GuestListProjection.java"], "GuestListRow", "Guest", 1)
		}, "error: no written code uses GuestListRow, the row the model declares for Guest List"},
		{"a slice never registered", func(s map[string]string) {
			s["main/com/app/AppConfiguration.java"] = strings.Replace(s["main/com/app/AppConfiguration.java"], "RegisterConfiguration.configure(c);", "", 1)
		}, "error: slice register: nothing outside com.app.register uses RegisterConfiguration, so the slice is never registered"},
		{"a package no slice owns", func(s map[string]string) {
			s["main/com/app/oldslice/Old.java"] = "package com.app.oldslice;\nclass Old { }"
		}, "warning: package com.app.oldslice belongs to no slice in the model"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := conformingSources()
			tc.change(src)
			if got := newApp(t, src).findings(t); !strings.Contains(got, tc.want) {
				t.Errorf("want %q, got:\n%s", tc.want, got)
			}
		})
	}
}

func TestARefusalAtTheEdgeCounts(t *testing.T) {
	src := conformingSources()
	delete(src, "main/com/app/register/GuestAlreadyRegistered.java")
	src["edge/com/app/api/Routes.java"] = `package com.app.api;
class Routes { void check() { throw new BadRequestException("Already registered", "guest-already-registered"); } }`
	if got := newApp(t, src).findings(t); got != "" {
		t.Errorf("want no findings, got:\n%s", got)
	}
}

func TestStaleGeneratedCode(t *testing.T) {
	a := newApp(t, conformingSources())
	path := filepath.Join(a.opts.GeneratedDir, "com", "app", "events", "Registered.java")
	os.WriteFile(path, []byte(gen.Header+" by hand\n"), 0o644)
	if got := a.findings(t); !strings.Contains(got, "generated code is out of date with the model (1 files") {
		t.Errorf("got:\n%s", got)
	}
}

func TestTestMethod(t *testing.T) {
	cases := map[string]string{
		"Refuses a booking that doesn't exist":                      "refusesABookingThatDoesntExist",
		"Refuses an email that isn’t the booking’s":                 "refusesAnEmailThatIsntTheBookings",
		"Books a room and holds 75% of the stay's cost on the card": "booksARoomAndHolds75PercentOfTheStaysCostOnTheCard",
		"Checks out a guest on their check-out day":                 "checksOutAGuestOnTheirCheckOutDay",
	}
	for title, want := range cases {
		if got := TestMethod(title); got != want {
			t.Errorf("TestMethod(%q) = %q, want %q", title, got, want)
		}
	}
}
