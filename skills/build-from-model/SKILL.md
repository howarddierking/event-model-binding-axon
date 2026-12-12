---
name: build-from-model
description: Bring an application built with the Axon binding up to date with its event model, or start a new one from a model. In a directory with only an event model, creates the application's skeleton (Gradle modules, Axon, Javalin, Postgres, Kafka, OpenTelemetry, a React shell, local docker-compose) first. Then diffs the model against the snapshot of the last good build, regenerates the code the model fixes with emb, writes or updates the hand-written code each changed slice needs (handlers, refusals, projections, queries, adapters, tests), and takes a new snapshot once emb check and the build pass. Use after the model (model.md and its slice specs) has changed, or to build a new application from a model for the first time.
argument-hint: [slice-id ...]
---

# Build from the model

You are bringing an application's code up to date with its event model. The model is the
specification: implement it as written, and when it doesn't say enough, ask. Don't fill the gap
with something plausible.

The loop is: **diff → generate → write → check → build → snapshot.** `emb` does the mechanical
steps. You do the writing.

If `$ARGUMENTS` names slice ids, work on those slices only. Otherwise work on every slice the diff
reports.

## First run: a new application

If there is no `emb.yaml` in the working directory or above it, there is no application yet. Make
one from the model before anything else. Check first that `emb` and `emb-axon` are installed
(`emb version`, `emb-axon version`); if not, tell the user how, as in step 2 below, and stop.

1. **Find the model:** a markdown file whose mermaid block starts with `eventModel`, with its slice
   specifications in the sibling directory `<name>-slices/` (`model.md` and `model-slices/`). If
   there is none, stop: tell the user to author one first with the mermaid-event-model plugin's
   skills (`create-event-model` or `event-model`, then `add-slices`, `spec-slices` and
   `add-tests`), and to run this skill again once it exists. If there are several, ask which.
2. **Ask the user, in one question round,** for:
   - the app's name: lower-case letters and digits (`shop`). Propose the directory's name,
     lower-cased, with everything else dropped;
   - the Java base package (`com.shop`). Propose `com.<name>`;
   - the events namespace, which every stored event name starts with and which can't change once
     events are stored. Propose the app's name.

   Derive the PascalCase name (`Shop`) from the app's name; ask only if the split into words isn't
   obvious.
3. **Instantiate the template** in `new-application/`, beside this skill, exactly as its
   `TEMPLATE.md` says: copy every file but `TEMPLATE.md`, substitute the placeholders in each
   `.tmpl` file and drop the suffix, substitute them in every path, and copy the binary files
   (`gradle-wrapper.jar`, `gradlew`, `gradlew.bat`) byte for byte, keeping `gradlew` executable.
   Then copy `logical-spec.md`, also beside this skill, to `docs/logical-spec.md`. Nothing should
   still match `__[A-Za-z_]+__` afterwards.
4. **Generate and build:**

   ```bash
   emb generate
   ./gradlew build
   ```

   The generated code for every slice compiles in the skeleton before any slice is written. A
   failure here is in the template or emb, not the model: say so, and stop.
5. **Carry on with the loop below** to build every slice: with no snapshot, every slice is
   `added`. The application's docs that the loop reads now exist.

Never start the application, the UI or the local stack. When the build passes, tell the user the
commands, from the new `README.md`: `docker compose -f local/docker-compose.yml up -d`,
`./gradlew :<app>-app:run`, and `cd ui && bun install && bun run dev`.

## Before you start

1. **Find the application's root:** the directory with `emb.yaml`. Run every `emb` command there.
2. **Check the tools are installed, and the project uses this binding.** `emb.yaml` must say
   `binding: axon`. Run `emb help`, and `emb check` once: it fails with "no emb-axon" when the
   binding isn't installed. If either is missing, tell the user to install them and stop: `emb`
   from event-model-cli (`go install ./cmd/emb`), and `emb-axon` from event-model-binding-axon
   (`go install ./cmd/emb-axon`).
3. **Read the application's binding docs before writing anything.** They are the recipe you
   follow, and they are specific to this application:
   - `docs/adding-a-slice.md`: the shape of a command slice and a read slice, file by file.
   - `docs/binding-axon.md`: how this binding maps the model's rules onto Axon, Javalin and
     Postgres.
   - `docs/logical-spec.md`: the rules every binding must keep (INV-n, TR-n).
   - `docs/model-questions.md`: gaps already raised against the model.

   If a doc is missing, read `docs/generated-and-written.md` in the binding repository instead,
   and tell the user which application docs are missing.

## 1. Diff

```bash
emb diff --json
```

This compares the model with `.emb/model.json`, the snapshot of the last good build. It reports:

- `slices`: each slice to work on, with its `status` (`added`, `changed` or `removed`), its
  `pattern` (Command, View, Automation, Translation) and the `reasons`;
- `storedEvents`: every change to a domain event, with its `evolution`;
- `changes`: everything, for the record.

No snapshot means a new project: every slice is `added`.

**Stop and ask before going on if any stored event's `evolution` is not `compatible`.** Events
already in the store were written in the old shape:

- `needs-default`: old events lack a field the new shape has. Ask what old events should read
  as for that field.
- `breaking`: a renamed or retyped field, a new tag, a removed event. Old events no longer read
  correctly, or boundaries stop finding them.

Report the `consequence` the diff gives. Locally, the answer is often to reset the stores, which
the user does themselves; elsewhere it needs an upcaster or a new event version. The choice is
the user's, so don't make it for them.

**A `removed` slice:** ask before deleting its written code. `emb check` will warn about its
package until it is gone.

## 2. Generate

```bash
emb generate
```

This rewrites `java.generatedSources` from the model. **Never edit a generated file** (they start
with `// Generated by emb`): if one is wrong, the model or emb is wrong. Say which.

It may write nothing, even for an added slice: the slice's command, boundary and events are
generated from the model as a whole, so they can exist before anyone has written the slice.

Then compile, to see what the new shapes broke in the written code:

```bash
./gradlew compileJava compileTestJava -q
```

A compile error in written code after generating is the model's change arriving. Fix it to the
new shape: a constructor with a new field, a renamed event. Don't work around it.

## 3. Write

Ask `emb check` what each slice still needs:

```bash
emb check --json
```

Every finding names a file and line. Work slice by slice. For each slice:

1. Read its specification in the model's slice directory (`model-slices/<slice>.md`): the
   Description, the Services and every test.
2. Look in `docs/model-questions.md` for questions already raised about it. Don't build on an
   answer the model hasn't given yet.
3. Look for what already exists. An `added` slice can still have code outside the domain: a
   route or a screen built with another slice, waiting for a handler. Search the edge and `ui/`
   for the slice's command and read models, and use what's there rather than writing a second
   one.

Then write what its pattern needs, following `docs/adding-a-slice.md`:

| Pattern | Write |
|---|---|
| Command | `<Command>CommandHandler` deciding from the generated `<Command>Boundary`; a `DomainRuleViolatedException` subclass for each error code in the tests that has none yet; `<Slice>Configuration` with its `ModelSlice` and `<Command>Boundary.module()`; its registration in the domain configuration; if a `ui` issues the command, its HTTP route and the screen's form in `ui/`, with exactly the fields the `ui` element declares |
| View | the repository port taking and returning the generated row; the projection's `@EventHandler`s for every event the model feeds the read model; the in-memory repository for tests; the Postgres adapter and its Flyway migration; the query and its handler if a `ui` or automation reads it |
| Automation | what reads the read model and sends the command, plus the command's handler as for a Command |
| Translation | what receives the external event (the generated record) and sends the command, plus the command's handler |

**Registering a slice** is two edits to the domain configuration (`<Name>DomainConfiguration`;
`HotelDomainConfiguration` in the hotel): the `configure(...)` call that wires its handler or
projection, and its `SLICE` in `slices()`, which traces its work as the slice (INV-10). `emb check`
fails a slice whose configuration nothing outside its package uses, but can't tell whether both
edits were made.

**Refusals:** one class per error code, not per slice. If the code already has a class, which is
usually in the shared package (`<package>.core.shared`; `com.hotel.core.shared` in the hotel)
because another slice refuses with it too, reuse it. If a code you are adding a class for is used
by another slice's tests as well, put the class in the shared package.

**Values the system assigns** (ids, timestamps) come from what the configuration injects: a
`Clock`, an id supplier. Never `Instant.now()` or `UUID.randomUUID()` in a handler. See
`docs/binding-axon.md` on system-assigned values.

Then the tests: one Java test per model test, named for its title (`emb check` matches them), or
with `@DisplayName("<the exact title>")`. Transcribe each given/when/then:

- **Assert only what the model's test states.** Where it names only some fields, fill the rest
  with synthetic values and never assert on them (TR-3, TR-4). An event in a `then` is checked
  field by field (`eventsSatisfy`) when the model leaves any field out, such as a timestamp the
  system assigns. Prove a system-assigned value in a test of its own, where the clock is the
  point.
- **Use the shared test helpers** (`<package>.core.Synthetic`; `com.hotel.core.Synthetic` in the
  hotel) for synthetic values, given events and refusal assertions. Add to them rather than
  declaring constants in one test class, so every slice's tests share one vocabulary.
- **Add the boundary's narrowness test:** the same command on a different key (another room,
  another email) is unaffected. `docs/adding-a-slice.md` explains why.

While writing:

- **Implement the model as written (TR-1).** When the model is silent, contradicts itself, or
  needs something it doesn't declare, don't resolve it in code. Add a question to
  `docs/model-questions.md` and ask the user.
- **Don't invent features.** Build only what the model's slices and tests describe.
- **Classify every rule you add.** A rule that holds for any binding goes in
  `docs/logical-spec.md`. A rule about how this stack does it goes in `docs/binding-axon.md`.
  Before the first slice that needs something the application has never done (its first
  external service, its first scheduled trigger, its first integration topic, its first rule
  `docs/binding-axon.md` doesn't cover), ask which it is before writing. A slice of a pattern
  already built, using only what the application already does, needs no question.
- **Where two refusals could both apply** and no model test says which wins, check them in the
  order the slice's Description lists them, and raise the question in
  `docs/model-questions.md`.
- **Decide from the boundary only.** A handler reads the generated boundary's lists, and walks
  `events()` when the answer depends on order. If the boundary is missing an event the decision
  needs, that's a model question (the `reads` clause), not something to fetch another way.
- **A check on a command beyond presence goes in `decide`,** and throws
  `IllegalArgumentException`. Only the model's error codes are refusals.

## 4. Check and build

```bash
emb check
./gradlew build
```

Repeat step 3 until `emb check` reports no errors and the build passes. Look at warnings too: a
refusal code no model test uses, or a package no slice owns, usually means something is left
over.

## 5. Snapshot

```bash
emb snapshot
```

This records the model as of this good build, in `.emb/model.json`. It refuses while `emb check`
finds errors. The next `emb diff` starts from here. The snapshot belongs in the same commit as the
code it matches. Don't commit unless the user asks.

## Report

Tell the user:

- which slices were added, changed or removed, and what was written for each;
- every stored-event change and what was decided for it;
- every question raised in `docs/model-questions.md`;
- anything that needs them: a store reset, a migration to run, a running app to restart.

**Never start or stop the application, the UI or the local infrastructure.** Give the user the
commands instead.
