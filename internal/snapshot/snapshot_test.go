package snapshot

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/howarddierking/event-model-binding-axon/internal/model"
)

func TestAMissingSnapshotIsAnEmptyModel(t *testing.T) {
	m, found, err := Read(filepath.Join(t.TempDir(), "none.json"))
	if err != nil || found || len(m.Slices) != 0 || m.SchemaVersion != model.SchemaVersion {
		t.Fatalf("m %+v, found %v, err %v", m, found, err)
	}
}

func TestWriteMakesPathsRelativeAndReadsBack(t *testing.T) {
	root := t.TempDir()
	m := &model.Model{
		SchemaVersion: model.SchemaVersion,
		Source:        filepath.Join(root, "model.md"),
		SpecsDir:      filepath.Join(root, "model-slices"),
		Slices:        []model.Slice{{ID: "a", Spec: &model.Spec{File: filepath.Join(root, "model-slices", "a.md")}}},
	}
	path := filepath.Join(root, ".emb", "model.json")
	if err := Write(path, root, m); err != nil {
		t.Fatal(err)
	}
	got, found, err := Read(path)
	if err != nil || !found {
		t.Fatalf("found %v, err %v", found, err)
	}
	if got.Source != "model.md" || got.SpecsDir != "model-slices" || got.Slices[0].Spec.File != "model-slices/a.md" {
		t.Errorf("paths not relative: %q %q %q", got.Source, got.SpecsDir, got.Slices[0].Spec.File)
	}
	if m.Slices[0].Spec.File != filepath.Join(root, "model-slices", "a.md") {
		t.Error("Write changed the model it was given")
	}
}

func TestAnOldSchemaIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.json")
	os.WriteFile(path, []byte(`{"schemaVersion": 0}`), 0o644)
	if _, _, err := Read(path); err == nil {
		t.Error("want an error")
	}
}
