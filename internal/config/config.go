// Package config reads emb.yaml, the file at the root of an application repository that tells
// the binding where the model is and where generated code goes.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"gopkg.in/yaml.v3"
)

// Config is emb.yaml. Paths in it are relative to the file itself.
//
//	model: model.md
//	java:
//	  package: com.hotel.core
//	  generatedSources: modules/hotel-core/src/generated/java
//	  sources: modules/hotel-core/src/main/java
//	  testSources: modules/hotel-core/src/test/java
//	  edgeSources: [modules/hotel-api/src/main/java]
//	events:
//	  namespace: hotel
type Config struct {
	Model string `yaml:"model"`
	// Snapshot is where emb snapshot keeps the model as of the last good build, for emb diff to
	// compare against. Optional; .emb/model.json by default. Commit it with the code.
	Snapshot string `yaml:"snapshot"`
	Java     struct {
		// Package is the domain's base package. Slices go in sub-packages named for them.
		Package string `yaml:"package"`
		// GeneratedSources is the source root emb owns. Everything emb writes goes here, and
		// nothing else should: every run replaces what is there.
		GeneratedSources string `yaml:"generatedSources"`
		// Sources and TestSources are the domain's written code and its tests. emb never writes
		// to them; emb check reads them.
		Sources     string `yaml:"sources"`
		TestSources string `yaml:"testSources"`
		// EdgeSources are where the delivery layer lives, such as the HTTP routes. A model refusal
		// may be enforced there instead of in the domain, when it rejects a malformed request
		// before any command exists. Optional.
		EdgeSources []string `yaml:"edgeSources"`
	} `yaml:"java"`
	Events struct {
		// Namespace is the first half of every stored event name (INV-1), e.g. hotel.RoomBooked.
		Namespace string `yaml:"namespace"`
	} `yaml:"events"`

	dir string // the directory emb.yaml is in
}

var (
	packageRe   = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$`)
	namespaceRe = regexp.MustCompile(`^[a-z][a-z0-9]*$`)
)

// Load reads and checks an emb.yaml.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	dec := yaml.NewDecoder(bytesReader(data))
	dec.KnownFields(true) // a misspelled key is an error, not a silent default
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	c.dir = filepath.Dir(path)

	switch {
	case c.Model == "":
		return nil, fmt.Errorf("%s: model is required", path)
	case !packageRe.MatchString(c.Java.Package):
		return nil, fmt.Errorf("%s: java.package %q is not a Java package name", path, c.Java.Package)
	case c.Java.GeneratedSources == "":
		return nil, fmt.Errorf("%s: java.generatedSources is required", path)
	case c.Java.Sources == "" || c.Java.TestSources == "":
		return nil, fmt.Errorf("%s: java.sources and java.testSources are required", path)
	case !namespaceRe.MatchString(c.Events.Namespace):
		return nil, fmt.Errorf("%s: events.namespace %q must be lower-case letters and digits", path, c.Events.Namespace)
	}
	return &c, nil
}

// ModelPath is the model file's path.
func (c *Config) ModelPath() string { return c.resolve(c.Model) }

// SnapshotPath is the snapshot's path.
func (c *Config) SnapshotPath() string {
	if c.Snapshot == "" {
		return c.resolve(filepath.Join(".emb", "model.json"))
	}
	return c.resolve(c.Snapshot)
}

// Dir is the directory emb.yaml is in, which relative paths in it are relative to.
func (c *Config) Dir() string { return c.dir }

// GeneratedDir is the generated source root's path.
func (c *Config) GeneratedDir() string { return c.resolve(c.Java.GeneratedSources) }

// SourcesDir is the written source root's path.
func (c *Config) SourcesDir() string { return c.resolve(c.Java.Sources) }

// EdgeSourcesDirs are the delivery layer's source roots.
func (c *Config) EdgeSourcesDirs() []string {
	out := make([]string, len(c.Java.EdgeSources))
	for i, p := range c.Java.EdgeSources {
		out[i] = c.resolve(p)
	}
	return out
}

// TestSourcesDir is the test source root's path.
func (c *Config) TestSourcesDir() string { return c.resolve(c.Java.TestSources) }

// resolve makes a path from emb.yaml usable: relative to the file, unless it is absolute.
func (c *Config) resolve(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(c.dir, p)
}
