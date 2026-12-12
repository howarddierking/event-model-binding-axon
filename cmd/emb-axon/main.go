// Command emb-axon is the Axon binding: emb runs it to generate the Java an event model fixes,
// and to check that an application's code still matches the model. It speaks the protocol in
// github.com/howarddierking/event-model-cli/plugin, and is not meant to be run by hand.
//
// The stack: Java, Axon Framework 5 with Dynamic Consistency Boundaries, Javalin, Postgres,
// Kafka and React. What is generated and what is written is described in
// docs/generated-and-written.md.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"

	"github.com/howarddierking/event-model-binding-axon/internal/config"
	"github.com/howarddierking/event-model-binding-axon/internal/conform"
	"github.com/howarddierking/event-model-binding-axon/internal/gen"
	"github.com/howarddierking/event-model-cli/plugin"
)

// version is set by the release build (-ldflags "-X main.version=...").
var version = ""

func main() {
	if len(os.Args) == 2 && (os.Args[1] == "version" || os.Args[1] == "--version") {
		v := version
		if v == "" {
			v = "dev"
			if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
				v = info.Main.Version
			}
		}
		fmt.Printf("emb-axon %s (protocol %d)\n", v, plugin.Version)
		return
	}
	plugin.Serve(handle)
}

func handle(req *plugin.Request) (*plugin.Response, error) {
	cfg, err := config.Parse(req.Config, req.Root)
	if err != nil {
		return nil, err
	}
	opt := gen.Options{
		Package:   cfg.Java.Package,
		Namespace: cfg.Events.Namespace,
		Source:    relative(req.Root, req.Model.Source),
	}

	switch req.Command {
	case plugin.Generate:
		files, err := gen.Generate(req.Model, opt)
		if err != nil {
			return nil, err
		}
		out := plugin.Output{
			Dir:        cfg.Java.GeneratedSources,
			Mode:       plugin.Owned,
			Header:     gen.Header,
			Extensions: []string{".java"},
			Files:      map[string]string{},
		}
		for path, text := range files {
			out.Files[filepath.ToSlash(path)] = text
		}
		return &plugin.Response{Outputs: []plugin.Output{out}}, nil

	case plugin.Check:
		findings := conform.Check(req.Model, conform.Options{
			Gen:          opt,
			GeneratedDir: cfg.GeneratedDir(),
			SourcesDir:   cfg.SourcesDir(),
			TestsDir:     cfg.TestSourcesDir(),
			EdgeDirs:     cfg.EdgeSourcesDirs(),
		})
		return &plugin.Response{Diagnostics: findings.Sorted()}, nil
	}
	return nil, fmt.Errorf("unknown command %q", req.Command)
}

// relative names the model file as the project does, relative to emb.yaml, for the header of
// each generated file.
func relative(root, path string) string {
	if r, err := filepath.Rel(root, path); err == nil {
		return filepath.ToSlash(r)
	}
	return path
}
