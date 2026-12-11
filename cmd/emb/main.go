// Command emb is the event-model binding's tool: it reads an event model written in the
// mermaid-event-model DSL and tells the rest of the binding what the model says.
//
//	emb parse <model.md>                 check the model and print it as JSON
//	emb diff <snapshot.json> <model.md>  what changed since the snapshot, and which slices it touches
//	emb generate [-config emb.yaml]      write the Java the model fixes into the generated source root
//	emb check [-config emb.yaml]         check the code still matches the model
//
// Diagnostics go to stderr as file:line: severity: message. Exit status is 1 when the model has
// errors, and 2 when emb was used wrongly.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/howarddierking/event-model-binding-axon/internal/compile"
	"github.com/howarddierking/event-model-binding-axon/internal/config"
	"github.com/howarddierking/event-model-binding-axon/internal/conform"
	"github.com/howarddierking/event-model-binding-axon/internal/diag"
	"github.com/howarddierking/event-model-binding-axon/internal/diff"
	"github.com/howarddierking/event-model-binding-axon/internal/gen"
	"github.com/howarddierking/event-model-binding-axon/internal/model"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	switch args[0] {
	case "parse":
		return parseCmd(args[1:], stdout, stderr)
	case "diff":
		return diffCmd(args[1:], stdout, stderr)
	case "generate":
		return generateCmd(args[1:], stdout, stderr)
	case "check":
		return checkCmd(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		usage(stdout)
		return 0
	}
	fmt.Fprintf(stderr, "emb: unknown command %q\n", args[0])
	usage(stderr)
	return 2
}

func usage(w io.Writer) {
	fmt.Fprint(w, `usage:
  emb parse <model.md>                  check the model and its slice specs; print the model as JSON
  emb diff [--json] <snapshot.json> <model.md>
                                        compare the model with a snapshot written by emb parse
  emb generate [-config emb.yaml]       write the Java the model fixes into java.generatedSources
  emb check [-config emb.yaml] [--json] check that the code still matches the model
`)
}

func parseCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("parse", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil || fs.NArg() != 1 {
		usage(stderr)
		return 2
	}
	m, diags := compile.Load(fs.Arg(0))
	report(stderr, diags)
	if m == nil || diags.HasErrors() {
		return 1
	}
	return writeJSON(stdout, m)
}

func diffCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print the result as JSON")
	if err := fs.Parse(args); err != nil || fs.NArg() != 2 {
		usage(stderr)
		return 2
	}

	data, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		fmt.Fprintf(stderr, "emb: %v\n", err)
		return 2
	}
	var base model.Model
	if err := json.Unmarshal(data, &base); err != nil {
		fmt.Fprintf(stderr, "emb: %s is not a snapshot: %v\n", fs.Arg(0), err)
		return 2
	}
	if base.SchemaVersion != model.SchemaVersion {
		fmt.Fprintf(stderr, "emb: %s is schema version %d; this emb reads %d. Re-run emb parse on the old model.\n",
			fs.Arg(0), base.SchemaVersion, model.SchemaVersion)
		return 2
	}

	current, diags := compile.Load(fs.Arg(1))
	report(stderr, diags)
	if current == nil || diags.HasErrors() {
		return 1
	}

	result := diff.Compare(&base, current)
	if *asJSON {
		return writeJSON(stdout, result)
	}
	result.WriteText(stdout)
	return 0
}

func generateCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("generate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "emb.yaml", "the binding's configuration")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		usage(stderr)
		return 2
	}
	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "emb: %v\n", err)
		return 2
	}

	m, diags := compile.Load(cfg.ModelPath())
	report(stderr, diags)
	if m == nil || diags.HasErrors() {
		fmt.Fprintln(stderr, "emb: the model has errors, so nothing was generated")
		return 1
	}

	files, err := gen.Generate(m, gen.Options{
		Package:   cfg.Java.Package,
		Namespace: cfg.Events.Namespace,
		Source:    cfg.Model,
	})
	if err != nil {
		fmt.Fprintf(stderr, "emb: %v\n", err)
		return 1
	}
	written, removed, err := gen.Write(cfg.GeneratedDir(), files)
	if err != nil {
		fmt.Fprintf(stderr, "emb: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "%d files generated in %s: %d written, %d unchanged, %d removed\n",
		len(files), cfg.Java.GeneratedSources, written, len(files)-written, removed)
	return 0
}

func checkCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "emb.yaml", "the binding's configuration")
	asJSON := fs.Bool("json", false, "print the findings as JSON on stdout")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		usage(stderr)
		return 2
	}
	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "emb: %v\n", err)
		return 2
	}
	m, diags := compile.Load(cfg.ModelPath())
	if m == nil || diags.HasErrors() {
		report(stderr, diags)
		fmt.Fprintln(stderr, "emb: the model has errors, so the code wasn't checked")
		return 1
	}

	findings := conform.Check(m, conform.Options{
		Gen:          gen.Options{Package: cfg.Java.Package, Namespace: cfg.Events.Namespace, Source: cfg.Model},
		GeneratedDir: cfg.GeneratedDir(),
		SourcesDir:   cfg.SourcesDir(),
		TestsDir:     cfg.TestSourcesDir(),
		EdgeDirs:     cfg.EdgeSourcesDirs(),
	})
	diags.Add(findings)
	sorted := diags.Sorted()
	if *asJSON {
		if sorted == nil {
			sorted = []diag.Diagnostic{}
		}
		writeJSON(stdout, sorted)
	} else {
		report(stdout, diags)
		errors := 0
		for _, d := range sorted {
			if d.Severity == diag.Error {
				errors++
			}
		}
		fmt.Fprintf(stdout, "%d errors, %d warnings\n", errors, len(sorted)-errors)
	}
	if diags.HasErrors() {
		return 1
	}
	return 0
}

func report(w io.Writer, diags diag.List) {
	for _, d := range diags.Sorted() {
		fmt.Fprintln(w, d)
	}
}

func writeJSON(w io.Writer, v any) int {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(os.Stderr, "emb: %v\n", err)
		return 1
	}
	return 0
}
