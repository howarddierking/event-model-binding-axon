package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/howarddierking/event-model-binding-axon/internal/gen"
	"github.com/howarddierking/event-model-cli/compile"
	"github.com/howarddierking/event-model-cli/plugin"
)

const settings = `{
  "java": {"package": "com.hotel.core", "generatedSources": "gen", "sources": "main", "testSources": "test"},
  "events": {"namespace": "hotel"}
}`

func request(t *testing.T, command string) *plugin.Request {
	t.Helper()
	root, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "hotel"))
	m, diags := compile.Load(filepath.Join(root, "blueprint_dsl_dcb.md"))
	if diags.HasErrors() {
		t.Fatalf("hotel model: %v", diags.Sorted())
	}
	return &plugin.Request{Protocol: plugin.Version, Command: command, Root: root, Config: json.RawMessage(settings), Model: m}
}

func TestGenerateAnswersWithOneOwnedJavaRoot(t *testing.T) {
	resp, err := handle(request(t, plugin.Generate))
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Outputs) != 1 {
		t.Fatalf("outputs: %d", len(resp.Outputs))
	}
	out := resp.Outputs[0]
	if out.Dir != "gen" || out.Mode != plugin.Owned || out.Header != gen.Header || len(out.Files) != 63 {
		t.Errorf("output %s %s %q with %d files", out.Dir, out.Mode, out.Header, len(out.Files))
	}
	text, ok := out.Files["com/hotel/core/events/Registered.java"]
	if !ok {
		t.Fatal("no Registered.java, or its path isn't slash-separated")
	}
	if !strings.Contains(text, "blueprint_dsl_dcb.md") || strings.Contains(text, string(filepath.Separator)+"Users") {
		t.Error("the header should name the model relative to emb.yaml")
	}
}

func TestCheckAnswersWithFindings(t *testing.T) {
	// The test data has no Java at all, so every slice lacks its written code.
	resp, err := handle(request(t, plugin.Check))
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Diagnostics) == 0 {
		t.Fatal("no findings for an application with no code")
	}
}

func TestUnknownSettingsAreRefused(t *testing.T) {
	req := request(t, plugin.Generate)
	req.Config = json.RawMessage(`{"jaava": {}}`)
	if _, err := handle(req); err == nil || !strings.Contains(err.Error(), "jaava") {
		t.Errorf("err = %v", err)
	}
}
