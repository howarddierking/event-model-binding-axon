// Package snapshot keeps the model as it was at the application's last good build, so the next
// change to the model can be diffed against it.
//
// The snapshot is the compiled model as JSON, the same document emb parse prints. It is committed
// with the code it matches: when the model and the code move together through version control,
// the snapshot in a commit always describes the model that commit's code was built from.
package snapshot

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/howarddierking/event-model-binding-axon/internal/model"
)

// Read loads the snapshot at path. A missing snapshot is not an error: it is a project that has
// never had a good build, so Read returns an empty model and every slice in the current model
// is new.
func Read(path string) (*model.Model, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &model.Model{SchemaVersion: model.SchemaVersion}, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var m model.Model
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, false, fmt.Errorf("%s is not a snapshot: %w", path, err)
	}
	if m.SchemaVersion != model.SchemaVersion {
		return nil, false, fmt.Errorf("%s is schema version %d; this emb reads %d. Delete it and take a new snapshot from a good build",
			path, m.SchemaVersion, model.SchemaVersion)
	}
	return &m, true, nil
}

// Write stores m at path, creating its directory. File paths inside the model are made relative
// to root, the directory emb.yaml is in, so the snapshot is the same on every machine and its
// diff in version control shows only real changes.
func Write(path, root string, m *model.Model) error {
	c := *m
	c.Source = relative(root, c.Source)
	c.SpecsDir = relative(root, c.SpecsDir)
	c.Slices = make([]model.Slice, len(m.Slices))
	for i, s := range m.Slices {
		if s.Spec != nil {
			spec := *s.Spec
			spec.File = relative(root, spec.File)
			s.Spec = &spec
		}
		c.Slices[i] = s
	}

	data, err := json.MarshalIndent(&c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

func relative(root, path string) string {
	if path == "" {
		return path
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return path
	}
	rel, err := filepath.Rel(absRoot, abs)
	if err != nil {
		return path
	}
	return filepath.ToSlash(rel)
}
