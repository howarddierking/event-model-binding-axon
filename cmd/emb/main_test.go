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
