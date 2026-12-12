# event-model-binding-axon

[![CI](https://github.com/howarddierking/event-model-binding-axon/actions/workflows/ci.yml/badge.svg)](https://github.com/howarddierking/event-model-binding-axon/actions/workflows/ci.yml)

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

## How it fits

A binding is one half of the tooling. [event-model-cli](https://github.com/howarddierking/event-model-cli) provides `emb`, which
reads the DSL, checks and diffs the model, and keeps the snapshot. This repository provides
`emb-axon`, which emb runs to generate the Java the model fixes and to check a project's code
against the model, plus the `build-from-model` skill and the docs it follows.

`emb-axon` never reads the DSL. It works from the compiled model emb sends it, so that model,
and the grammar behind it, is the whole contract with mermaid-event-model.

## The loop

Each turn of the loop takes the application from the model as it was last built to the model as
it is now:

1. **Parse.** emb reads the model and its specs, and checks them, before anything else.
2. **Diff.** `emb diff` compares the model with the snapshot of the last good build. It lists the
   slices to work on and why, and says what each change to a domain event means for events
   already stored.
3. **Generate shapes.** `emb generate` asks `emb-axon` for the Java the model fixes completely,
   and writes it into a source root the binding owns, replacing it on every turn. See
   [docs/generated-and-written.md](docs/generated-and-written.md) for what is generated and what
   is written by hand.
4. **Write behaviour.** The `build-from-model` skill implements each affected slice: its
   decision, refusals, projection, queries, adapters, routes, screens and tests.
5. **Check.** `emb check` asks `emb-axon` whether the code still matches the model: the generated code is
   current, every slice has its written parts, every refusal is implemented and every model test
   has a Java test. Then the application's own tests run.
6. **Snapshot.** `emb snapshot` records the model in `.emb/model.json`, but only while
   `emb check` passes. Run it after the build passes, and commit it with the code it matches.

The skill runs the whole turn: `/build-from-model` after changing the model, or
`/build-from-model <slice-id>` for one slice. Install this repository as a Claude Code plugin
to get it, the same way as mermaid-event-model's authoring skills.

## Installing

Download `emb` from [event-model-cli's releases](https://github.com/howarddierking/event-model-cli/releases)
and `emb-axon` from [this repository's](https://github.com/howarddierking/event-model-binding-axon/releases),
or build them:

```bash
go install github.com/howarddierking/event-model-cli/cmd/emb@latest
go install github.com/howarddierking/event-model-binding-axon/cmd/emb-axon@latest
```

Both must be on `PATH`, or `emb-axon` in the project's `.emb/bin`. `emb version` and
`emb-axon version` name the protocol each speaks; they must match.

The `build-from-model` skill comes from installing this repository as a Claude Code plugin, from
the [mermaid-event-model](https://github.com/howarddierking/mermaid-event-model) marketplace:

```bash
claude plugin marketplace add howarddierking/mermaid-event-model
claude plugin install event-model-binding-axon@mermaid-event-model
```

## Starting from an empty directory

You need JDK 25, Docker, bun (or Node.js) for the UI, Claude Code, and `emb` and `emb-axon`
[installed](#installing).

**1. Install the plugins:** the modeling skills, and this binding's build skill.

```bash
claude plugin marketplace add howarddierking/mermaid-event-model
claude plugin install mermaid-event-model@mermaid-event-model
claude plugin install event-model-binding-axon@mermaid-event-model
```

**2. Make the directory.**

```bash
mkdir library && cd library
git init
claude
```

**3. Model the system.** In Claude Code, with the mermaid-event-model skills:

| Step | Skill |
|------|-------|
| Write the model, and `model-viewer.html` to see it. This starts from the hotel example: change it from there | `/mermaid-event-model:create-event-model model.md` |
| Add or change flows from a description | `/mermaid-event-model:event-model model.md <what the system does>` |
| Check every field shown comes from somewhere | `/mermaid-event-model:validate-completeness model.md` |
| Group the model into slices | `/mermaid-event-model:add-slices model.md` |
| Write a spec per slice, in `model-slices/` | `/mermaid-event-model:spec-slices model.md` |
| Describe each slice, and add its tests | edit each spec's Description; `/mermaid-event-model:add-tests <slice> <behaviour>` |

To see the model, serve the directory and open the viewer:

```bash
python3 -m http.server 8000     # then http://localhost:8000/model-viewer.html
```

A slice is built from its spec, so the Description and the tests are the specification: what
they don't say, the build asks about rather than guesses.

**4. Build the application.**

```
/event-model-binding-axon:build-from-model
```

There's no `emb.yaml` yet, so its first run starts the application. It asks for the
application's name, its Java package and the events' namespace, and writes `emb.yaml` and the
skeleton: the Gradle build and its modules under `modules/` (core, persistence, api,
integration, app, and an OpenTelemetry extension), a React UI shell in `ui/`,
`local/docker-compose.yml`, a README, and `docs/` (the logical spec and the application's
recipe). Then it builds every slice in the model, its tests too, and takes a snapshot once
`emb check` and `./gradlew build` pass. It stops to ask wherever the model doesn't say enough,
and writes those questions in `docs/model-questions.md`.

**5. Run it.**

```bash
docker compose -f local/docker-compose.yml up -d
./gradlew :<name>-app:run
cd ui && bun install && bun run dev      # in another terminal
```

The UI is at http://localhost:5173, the API at http://localhost:7070, and traces in the Aspire
dashboard at http://localhost:18888. The new application's README lists the rest.

**6. Iterate.** Change the model with the modeling skills, then run
`/event-model-binding-axon:build-from-model` again. It diffs the model against the last
snapshot, regenerates what the model fixes, rewrites what the change touches, and asks before
anything that would change events already stored. `emb diff`, `emb generate`, `emb check` and
`emb snapshot` also work on their own, from the directory with `emb.yaml`.

## Releasing

Push a tag `vX.Y.Z`. The release workflow runs the tests, builds `emb-axon` for Linux, macOS and
Windows on amd64 and arm64, and publishes the archives and their checksums as a GitHub release.
Keep `version` in `.claude-plugin/plugin.json` the same as the tag, so the skill and the program
it calls are released together.

## emb.yaml

```yaml
model: model.md                     # relative to emb.yaml
binding: axon
java:
  package: com.hotel.core           # the domain's base package; slices go in sub-packages
  generatedSources: modules/hotel-core/src/generated/java   # the binding owns this directory
  sources: modules/hotel-core/src/main/java       # written code; only read
  testSources: modules/hotel-core/src/test/java
  edgeSources: [modules/hotel-api/src/main/java]  # optional: where malformed requests are refused
events:
  namespace: hotel                  # stored event names are <namespace>.<EventName>
```

emb reads `model` and `binding` (and `snapshot`, if set); `java` and `events` are this binding's.
The domain module adds the generated root as a second source directory:

```kotlin
sourceSets {
    main {
        java.srcDir("src/generated/java")
    }
}
```

## What `emb check` checks here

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
cmd/emb-axon/       the binding's program, which emb runs
internal/gen/       the Java the model fixes: events, tags, commands, boundaries, rows, ports
internal/conform/   emb check: the Java against the model
internal/config/    this binding's keys in emb.yaml
internal/newapp/    instantiates the new-application template; its tests build the result
skills/             build-from-model, the skill that runs the loop, and its new-application template
.claude-plugin/     the plugin manifest
docs/               what is generated and what is written
testdata/hotel/     the hotel model, the binding's reference model
```

## Development

```bash
go test ./...
```

`go test ./...` stays fast and offline. To check that the skill's new-application template makes
an application that builds (it instantiates the template, adds the hotel model, runs
`emb generate` and `./gradlew build`; it needs JDK 25, and the network the first time):

```bash
EMB_AXON_BUILD_NEW_APP=1 go test ./internal/newapp -run TestTheNewApplicationBuilds -v -timeout 30m
```

`go.mod` requires a released event-model-cli. To work on both at once, use a Go workspace in
the directory above both checkouts rather than editing `go.mod`:

```bash
go work init ./event-model-cli ./event-model-binding-axon
```

The hotel model in `testdata/hotel` is a copy of the model the reference application was built
from. It must always parse with no diagnostics.
