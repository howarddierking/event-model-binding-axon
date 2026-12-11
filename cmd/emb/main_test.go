package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const hotel = "../../testdata/hotel/blueprint_dsl_dcb.md"

func TestParsePrintsTheModel(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"parse", hotel}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"schemaVersion": 1`) || errOut.Len() != 0 {
		t.Errorf("stdout starts %.80q, stderr %q", out.String(), errOut.String())
	}
}

func TestParseFailsOnAnInvalidModel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.md")
	os.WriteFile(path, []byte("```mermaid\neventModel\n\tcommand c\n\tc --> nowhere\n```\n"), 0o644)
	var out, errOut bytes.Buffer
	if code := run([]string{"parse", path}, &out, &errOut); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "bad.md:4: error:") || out.Len() != 0 {
		t.Errorf("stderr %q, stdout %q", errOut.String(), out.String())
	}
}

func TestDiffAgainstItsOwnSnapshotFindsNothing(t *testing.T) {
	var snap, errOut bytes.Buffer
	run([]string{"parse", hotel}, &snap, &errOut)
	path := filepath.Join(t.TempDir(), "snapshot.json")
	os.WriteFile(path, snap.Bytes(), 0o644)

	var out bytes.Buffer
	if code := run([]string{"diff", path, hotel}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if strings.TrimSpace(out.String()) != "No changes." {
		t.Errorf("got %q", out.String())
	}
}

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{{}, {"frobnicate"}, {"parse"}, {"diff", "only-one"}} {
		var out, errOut bytes.Buffer
		if code := run(args, &out, &errOut); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
}

// A one-slice application: a View folding Registered into Guest List.
const viewModel = "```mermaid\neventModel\n" + `
	domainEvent Registered {
		*email: string
	}
	readModel guests["Guest List"] {
		*email: string
	}
	slice list_guests["List Guests"]
		Registered-->guests
` + "```\n"

const projection = `package com.app.listguests;
class GuestListProjection {
    static final ModelSlice SLICE = ModelSlice.handling("list_guests", "List Guests");
    @EventHandler
    void on(Registered event) { repository.save(new GuestListRow(event.email())); }
}`

// newApp writes emb.yaml and the model into a temporary directory, and returns emb.yaml's path.
func newApp(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "model.md"), []byte(viewModel), 0o644)
	os.WriteFile(filepath.Join(dir, "emb.yaml"), []byte(`model: model.md
java:
  package: com.app
  generatedSources: generated
  sources: main
  testSources: test
events:
  namespace: app
`), 0o644)
	return dir, filepath.Join(dir, "emb.yaml")
}

func runEmb(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errs bytes.Buffer
	code := run(args, &out, &errs)
	return code, out.String(), errs.String()
}

func TestSnapshotOnlyAfterTheCodeMatchesTheModel(t *testing.T) {
	dir, cfg := newApp(t)
	snap := filepath.Join(dir, ".emb", "model.json")

	// Before any snapshot, every slice is new.
	code, out, errs := runEmb(t, "diff", "-config", cfg)
	if code != 0 || !strings.Contains(out, "list_guests") || !strings.Contains(errs, "no snapshot") {
		t.Fatalf("diff: %d\n%s\n%s", code, out, errs)
	}

	// Nothing is generated or written yet, so there is nothing to snapshot.
	if code, _, errs := runEmb(t, "snapshot", "-config", cfg); code != 1 || !strings.Contains(errs, "no snapshot was taken") {
		t.Fatalf("snapshot of unbuilt code: %d\n%s", code, errs)
	}
	if _, err := os.Stat(snap); !os.IsNotExist(err) {
		t.Fatal("a snapshot was written anyway")
	}

	// Generate, write the projection, and the snapshot is taken.
	if code, _, errs := runEmb(t, "generate", "-config", cfg); code != 0 {
		t.Fatalf("generate: %s", errs)
	}
	path := filepath.Join(dir, "main", "com", "app", "listguests", "GuestListProjection.java")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(projection), 0o644)
	app := filepath.Join(dir, "main", "com", "app", "AppConfiguration.java")
	os.WriteFile(app, []byte("package com.app;\nfinal class AppConfiguration { void configure() { GuestListProjection.register(); } }\n"), 0o644)
	if code, out, errs := runEmb(t, "snapshot", "-config", cfg); code != 0 || !strings.Contains(out, "snapshot of 1 slices") {
		t.Fatalf("snapshot: %d\n%s\n%s", code, out, errs)
	}

	// Against its own snapshot, the model has no changes.
	code, out, _ = runEmb(t, "diff", "-config", cfg, "--json")
	if code != 0 || !strings.Contains(out, `"slices": []`) || !strings.Contains(out, `"changes": []`) {
		t.Fatalf("diff after snapshot: %d\n%s", code, out)
	}
}
