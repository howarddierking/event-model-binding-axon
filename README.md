# event-model-binding-axon

A **binding** turns an event model, written in the
[mermaid-event-model](https://github.com/howarddierking/mermaid-event-model) DSL, into a running
application on one stack, and keeps the application in step as the model changes.

This binding's stack is the one proved out by the hotel application (`blueprint-dcb-axoniq`):

| Layer | Technology |
|---|---|
| Domain | Java 25, Axon Framework 5 with Dynamic Consistency Boundaries |
| Event store | Axon Server |
| HTTP | Javalin |
| Read models | PostgreSQL, Flyway |
| Integration | Kafka (Redpanda locally) |
| Observability | OpenTelemetry, Aspire Dashboard |
| UI | React, TypeScript, Vite |
| Build | Gradle |

## The contract

The only thing this binding depends on from mermaid-event-model is the **DSL**, as its README
defines it:

- the `eventModel` diagram, in a markdown file at the root of an application repository;
- the slice spec files in the sibling `<model>-slices/` directory: `## Description`,
  `## Services` (a yaml block of service calls) and `## Tests` (a `sliceTests` diagram).

It does not use mermaid-event-model's parser, renderer or skills. Everything here reads the DSL
with its own code, so the DSL stays the single contract between a model and its bindings.

## The loop

Each turn of the loop takes the application from the model as it was last built to the model as
it is now:

1. **Parse.** Every command reads the model and its specs and checks them first. `emb parse`
   does only that, and prints the model as JSON.
2. **Diff.** `emb diff` compares the model with the snapshot of the last good build. It lists the
   slices to work on and why, and says what each change to a domain event means for events
   already stored.
3. **Generate shapes.** `emb generate` writes the Java the model fixes completely into a source
   root it owns, and replaces it on every turn. See
   [docs/generated-and-written.md](docs/generated-and-written.md) for what is generated and what
   is written by hand.
4. **Write behaviour.** The `build-from-model` skill implements each affected slice: its
   decision, refusals, projection, queries, adapters, routes, screens and tests.
5. **Check.** `emb check` confirms the code still matches the model: the generated code is
   current, every slice has its written parts, every refusal is implemented and every model test
   has a Java test. Then the application's own tests run.
6. **Snapshot.** `emb snapshot` records the model in `.emb/model.json`, but only while
   `emb check` passes. Run it after the build passes, and commit it with the code it matches.

The skill runs the whole turn: `/build-from-model` after changing the model, or
`/build-from-model <slice-id>` for one slice. Install this repository as a Claude Code plugin
to get it, the same way as mermaid-event-model's authoring skills.

## emb

```bash
go build -o emb ./cmd/emb

./emb parse path/to/model.md > model.json        # check the model; print it as JSON
./emb diff                                       # what changed since the last good build
./emb diff --json                                # the same, for a skill to read
./emb diff model.json path/to/model.md           # what changed between any two models
./emb generate                                   # write the generated Java, per emb.yaml
./emb check                                      # does the code still match the model?
./emb snapshot                                   # after a good build: record the model
```

`emb generate`, `check`, `snapshot` and `diff` without files read `emb.yaml` at the
application's root:

```yaml
model: model.md                     # relative to emb.yaml
snapshot: .emb/model.json           # optional; this is the default
java:
  package: com.hotel.core           # the domain's base package; slices go in sub-packages
  generatedSources: modules/hotel-core/src/generated/java   # emb owns this directory
  sources: modules/hotel-core/src/main/java       # written code; emb only reads it
  testSources: modules/hotel-core/src/test/java
  edgeSources: [modules/hotel-api/src/main/java]  # optional: where malformed requests are refused
events:
  namespace: hotel                  # stored event names are <namespace>.<EventName>
```

The domain module adds the generated root as a second source directory:

```kotlin
sourceSets {
    main {
        java.srcDir("src/generated/java")
    }
}
```

Diagnostics go to stderr as `file:line: severity: message`. `emb parse` exits 1 if the model has
errors, so a broken model stops the loop before anything is generated.

### What `emb parse` checks

These are the DSL's own rules:

- Every edge, `reads` entry and test item names a declared element. Every `response[...]` names
  a call in the spec's `## Services`.
- A `reads` branch's axis is a field on the command and a `*` tag axis on every event it reads.
  When `by` is left out, it is derived if exactly one axis fits; none or several is an error.
- Field types are the DSL's types, and `*` appears only on events and read models.
- A test field is one the element (or the call's reply) declares, with the same type. A test
  lists only the fields its case turns on, so leaving a field out is fine.
- A service call's caller is an element of its slice.

It also derives each slice's pattern (Command, View, Automation or Translation) from its edges.

### What `emb diff` reports

- **Slices to regenerate**, each with its reasons: its own elements, edges, prose, services or
  tests changed; its command's boundary reads an event that changed; or its tests use an element
  that changed.
- **Changes to stored events**, each classed as:
  - `compatible`: events already stored still read correctly;
  - `needs-default`: stored events lack a new field;
  - `breaking`: stored events no longer read as the new shape, or a boundary would stop finding
    them. This needs an upcaster, a new event version, or, only on a local stack, a reset.

### What `emb check` checks

| Rule | Fails when |
|---|---|
| Generated code is current | the generated source root differs from what `emb generate` would write now |
| Nothing generated is copied by hand | a written class has the name of a generated one |
| Every slice is traced as itself (INV-10) | no `ModelSlice` in the slice's package names the slice id |
| Every slice is registered | nothing outside the slice's package uses the class declaring its `ModelSlice` |
| A Command slice decides | there is no `<Command>CommandHandler`, or it doesn't use `<Command>Boundary` |
| An Automation or Translation acts | nothing in the slice's package issues its command (`new <Command>(`) |
| A View folds every event the model feeds it | an `event --> readModel` edge has no `@EventHandler` taking that event |
| A View uses the model's row | no written code uses a read model's generated row (`<Label>Row`, or `<Label>` for a single value) |
| Every refusal is implemented | a model `error <code>` has no class extending `DomainRuleViolatedException` with that code, and no edge source raises it |
| Every model test is transcribed | a model test has no `@Test` method named for its title (`TestMethod`), and no `@DisplayName` with its exact title |

Two findings are warnings, not errors: a refusal code no model test uses, and a package under
the domain's base package that no slice owns, which is usually a slice the model dropped.

A model test maps to a method name by camelCasing its title, dropping apostrophes and spelling
out `%`, `&` and `+`: "Books a room and holds 75% of the stay's cost" becomes
`booksARoomAndHolds75PercentOfTheStaysCost`. When a title makes a poor method name, keep any name
and add `@DisplayName("<the exact title>")`.

`emb check --json` prints the findings as JSON, for a skill to act on. It exits 1 if there is any
error.

## Layout

```
cmd/emb/            the CLI
internal/parse/     the DSL grammar: eventModel, sliceTests, slice spec files
internal/compile/   cross-checks, axis derivation, pattern classification
internal/diff/      model comparison and stored-event evolution
internal/gen/       the Java the model fixes: events, tags, commands, boundaries, rows, ports
internal/conform/   emb check: the code against the model
internal/config/    emb.yaml
internal/snapshot/  the model as of the last good build
skills/             build-from-model, the skill that runs the loop
.claude-plugin/     the plugin manifest
internal/model/     the model as JSON: the contract between emb and everything after it
testdata/hotel/     the hotel model, the binding's reference model
```

## Development

```bash
go test ./...
```

The hotel model in `testdata/hotel` is a copy of the model the reference application was built
from. It must always parse with no diagnostics.
