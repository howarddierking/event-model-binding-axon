// Package config reads the Axon binding's settings: the keys of emb.yaml that emb passes on.
//
//	java:
//	  package: com.hotel.core
//	  generatedSources: modules/hotel-core/src/generated/java
//	  sources: modules/hotel-core/src/main/java
//	  testSources: modules/hotel-core/src/test/java
//	  edgeSources: [modules/hotel-api/src/main/java]
//	events:
//	  namespace: hotel
package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
)

// Config is the binding's part of emb.yaml.
type Config struct {
	Java struct {
		// Package is the domain's base package. Slices go in sub-packages named for them.
		Package string `json:"package"`
		// GeneratedSources is the source root emb owns. Everything generated goes here, and
		// nothing else should: every run replaces what is there.
		GeneratedSources string `json:"generatedSources"`
		// Sources and TestSources are the domain's written code and its tests. The binding
		// never writes to them; its check reads them.
		Sources     string `json:"sources"`
		TestSources string `json:"testSources"`
		// EdgeSources are where the delivery layer lives, such as the HTTP routes. A model
		// refusal may be enforced there instead of in the domain, when it rejects a malformed
		// request before any command exists. Optional.
		EdgeSources []string `json:"edgeSources"`
	} `json:"java"`
	Events struct {
		// Namespace is the first half of every stored event name (INV-1), e.g. hotel.RoomBooked.
		Namespace string `json:"namespace"`
	} `json:"events"`

	root string
}

var (
	packageRe   = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$`)
	namespaceRe = regexp.MustCompile(`^[a-z][a-z0-9]*$`)
)

// Parse reads the settings emb passed on. root is the directory emb.yaml is in; relative paths
// are relative to it. An unknown key is an error, not a silent default.
func Parse(data []byte, root string) (*Config, error) {
	c := &Config{root: root}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(c); err != nil {
		return nil, fmt.Errorf("emb.yaml: %w", err)
	}
	switch {
	case !packageRe.MatchString(c.Java.Package):
		return nil, fmt.Errorf("emb.yaml: java.package %q is not a Java package name", c.Java.Package)
	case c.Java.GeneratedSources == "":
		return nil, fmt.Errorf("emb.yaml: java.generatedSources is required")
	case c.Java.Sources == "" || c.Java.TestSources == "":
		return nil, fmt.Errorf("emb.yaml: java.sources and java.testSources are required")
	case !namespaceRe.MatchString(c.Events.Namespace):
		return nil, fmt.Errorf("emb.yaml: events.namespace %q must be lower-case letters and digits", c.Events.Namespace)
	}
	return c, nil
}

// GeneratedDir is the generated source root's path.
func (c *Config) GeneratedDir() string { return c.resolve(c.Java.GeneratedSources) }

// SourcesDir is the written source root's path.
func (c *Config) SourcesDir() string { return c.resolve(c.Java.Sources) }

// TestSourcesDir is the test source root's path.
func (c *Config) TestSourcesDir() string { return c.resolve(c.Java.TestSources) }

// EdgeSourcesDirs are the delivery layer's source roots.
func (c *Config) EdgeSourcesDirs() []string {
	out := make([]string, len(c.Java.EdgeSources))
	for i, p := range c.Java.EdgeSources {
		out[i] = c.resolve(p)
	}
	return out
}

func (c *Config) resolve(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(c.root, p)
}
