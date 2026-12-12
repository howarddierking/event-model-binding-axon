# Logical specification

**What must be true of any implementation of this model.**

**Version 1.4.0.** Pinned by [`provenance.json`](../provenance.json); changing a
requirement id or its meaning is a version bump.

This document names no technology. It sits between the event model — which says *what the
system does* — and a binding, which says *how one stack does it*. A binding is replaced when the
architecture changes; this document is not.

Every requirement has a stable id. Binding documents **cite** these ids rather than restating
the reasoning, and the citation is what makes a rebind checkable: enumerate the ids, and ask
which part of the new binding discharges each one. An id with no citation is a hole.

**Scope.** This is the logical spec for a model of the **DCB** type. The architectural type is
carried in the model's own syntax, so a model of a different type is a different model with a
different logical spec — not a variant of this one.

---

## Invariants

These constrain the running system. They hold no matter what the code looks like.

### INV-1 — Stored event names are permanent and language-independent

The name an event is stored under is a fixed identifier, chosen deliberately and independent of
any host-language type identity. Deriving it from a class or module name makes the host
language's structure part of the event store's permanent contract.

Changing a stored name is a **store migration**, never a refactor.

*Why it is load-bearing:* the events already written outlive the code that wrote them. A future
binding — possibly in another language — has to read them. A name derived from a type identity
is unreadable by anything that does not reproduce that type structure. This is the single
requirement that makes changing the architecture possible at all.

An implementation must have a test that fails when a stored name changes.

### INV-2 — Commands are total

Every field a command declares carries a value. There is no such thing as a partially populated
command, because a half-populated intent is not an intent. If a command does not need a value,
that value is not declared on it.

The guard belongs to the command type itself, not only to the edge that receives it: an
automation, a translation slice, or a test must not be able to construct a malformed command
either. Validation at a transport boundary is a *good error message*, not the gate.

A missing field is a **programming error**, not a refused business rule. It must never be
reported through the same channel as INV-5.

### INV-3 — A consistency boundary is as narrow as the decision requires

A boundary contains exactly the past facts the decision reads, and nothing else. Every
additional fact costs replay time on every execution of that decision, and creates contention
with decisions that had no business conflicting.

Narrowness is a property of the model, not a tuning parameter. If a boundary is too wide, the
model is wrong.

### INV-4 — Selectable fields are tagged, and tag keys are declared vocabulary

A boundary selects past facts by tag. A field that a future decision may need to select on must
be tagged when the event is written, because tagging is not retroactive — an untagged field is
invisible to every boundary that comes later, and fixing that requires a store migration.

Tag keys come from a declared vocabulary, never from inline literals.

*The failure mode this exists to prevent:* a mistyped or missing tag key does not raise an
error. It produces an **empty** boundary — and an empty boundary is indistinguishable from
"nothing has happened yet." The decision still runs; it just runs blind, and a uniqueness rule
quietly starts saying yes. Nothing throws, and no existing test fails.

Every silent-emptiness failure in a system of this type has that shape. Treat an empty boundary
as a result requiring proof, not an assumption.

### INV-5 — Refused rules carry stable, transport-independent codes

When the domain refuses a command or a query, the refusal carries an identifier that is stable
over time and survives whatever transport separates the decision from its caller. Callers branch
on that identifier. Where the model names the error, the identifier is the model's error code.

A refusal must be distinguishable from a programming error (INV-2) by the caller, without
inspecting a message string.

### INV-6 — Events are the system of record; everything else is derived

The event history is the only authoritative state. Every other store — read models, projections,
tracking positions, outbound queues — is derived, and must be reconstructible by replaying the
history.

The practical test: deleting any derived store may cost time, but must not cost information.

### INV-7 — Model elements are observable under their model names

Every command execution and every event append is observable in telemetry under **the model's own
element name**, carried as structured data rather than inferred from a log message or a
host-language type name.

*Why:* it is what lets the running system be reconciled against the model — to find modelled
elements that never occur, and occurring elements that were never modelled. Because the name is
pinned by INV-1, the join key is stable across refactors and across bindings.

### INV-8 — A slice is not part of an entity

Slices form a flat set. They are not grouped under an owning entity, because in a model of this
type a decision's boundary is assembled per decision — filing a slice under one entity would
assert a relationship the model does not have.

### INV-9 — Absence of derived data is not permission

A question answered from derived state states its condition **positively**: what must be present
for the answer to be yes, and in what quantity. The same question phrased as the absence of a
disqualifying fact answers *yes* for every range the derived store has never covered.

The two phrasings are equivalent only where the derived store is known to be complete, and it
never is. It covers a window — a horizon, a retention period, a replay that has not caught up
yet — and outside that window it holds nothing at all.

*The failure mode this exists to prevent:* a question asked about a range the projection has no
rows for returns **everything** rather than nothing. No row is missing, no constraint is
violated, no exception is raised — the store answered honestly, and the question was wrong. It is
[INV-4](#inv-4--selectable-fields-are-tagged-and-tag-keys-are-declared-vocabulary) on the read
side: emptiness that reads as permission.

Stating it positively also removes the need for a separate rule guarding the window's edge. A
range that runs past what the store covers, or straddles it, simply fails to produce the required
facts, and fails the same way as one that runs past it entirely. A rule written to catch that
case separately is a second copy of the boundary, free to disagree with the first.

An implementation must have a test in which the derived store covers only part of the range the
question asks about.

### INV-10 — Each execution of a slice is one trace

Each execution of a slice is one trace, rooted in a span carrying the slice's model name,
containing all the work that execution does. Work in another slice is linked, not nested.

"All the work" means everything the slice's own logic causes: receiving the request, the
decision and its consistency boundary, the append, the read-model writes, the queries it
answers. A slice triggered by another slice's event is a separate execution with a trace of its
own, linked to the work that published the event.

Work that no slice causes does not appear as a trace of its own. Housekeeping belongs to the
runtime rather than to the model, and a trace list full of it buries the slices.

*Why:* a trace is how someone reads what the system did, and the unit the model describes is the
slice. When one execution is scattered across several traces, or buried among traces that
belong to no slice, telemetry stops describing the model. Linking rather than nesting keeps every
trace a bounded size: a replay of a year of history does not hang off the request that happened
to start it.

### INV-11 — An external effect made during a decision does not outlive a failed append

When a slice calls a service outside the system while deciding, and the call has an effect there,
such as a hold placed on a card, then one of two things must hold:

- if the decision's events are not stored, because the append fails or another writer got there
  first, the effect is undone; or
- the call is idempotent, so that retrying the decision repeats the call harmlessly instead of
  making the effect twice.

A slice whose call satisfies neither has a defect, even when the happy path works.

*Why:* the append is where the decision becomes true. An effect made before it and kept after it
failed is a fact in the outside world with no event that explains it: money held on a card for a
booking that does not exist. Nothing in the event history will ever lead anyone to undo it.

---

## Transcription rules

These constrain how a slice specification becomes code. They apply to any generator on any
stack.

### TR-1 — Implement the model as written

The slice specification is the specification; a binding document is only the mapping from it.

Where the model looks incomplete — a command field no event records, a field whose value has no
stated source — transcribe it faithfully and **raise the question against the model**. Do not
resolve it by inventing an event, a field, or a rule the model does not contain.

A gap in the model is a decision its author has not yet made. Filling it in code hides that
decision in the one place nobody is reviewing it.

Concerns the model deliberately excludes — how a value is hashed, stored, encoded, or
retained — belong to a technical specification, not to the transcription.

### TR-2 — Read the boundary off the model

For a command, the boundary follows from one question: *what must be true for this decision to
be correct, and which past facts say so?*

That question — not "which entity does this belong to" — produces the boundary. The second
question is the one this model type exists to avoid having to answer.

### TR-3 — Model test field lists are partial

A model's test declarations name only the fields the case turns on and omit the rest. That is a
convenience for whoever writes the model, not a statement about the shape of a command or an
event.

It does not relax INV-2. Every field the model declares is still required in the
implementation, still guarded, and still gets its own rejection case.

### TR-4 — Fill omitted fields with synthetic values, and never assert on them

Fields a model test omits are filled with obviously-synthetic values, one per field, reused
across the test so a reader can tell at a glance which values came from the model.

**No assertion may turn on a synthetic value.** If a test would pass or fail because of a field
the model did not name, then that field *was* significant and the model should have named it —
which is a defect to raise against the model under TR-1, not to paper over in the test.

### TR-5 — The model is the source of truth for shape; tests never are

Where a model's element declarations and its test declarations disagree about which fields
exist, the declarations win. The omission is a partial list, not a narrower type.

### TR-6 — A test's service response is the service's reply, and an unanswered call fails

When a model test gives a `response[...]` for a service call, that is the reply the service
returns in the test, and the test double returns exactly it. A call the slice makes that the test
gives no response for fails the test rather than receiving a default.

*Why:* a default reply is a decision about the outside world that the test's author did not
make, and a test that passes on one asserts nothing about that call. If the slice makes a call
the model did not foresee, that is something to raise against the model (TR-1).

---

## Bindings

A binding is one realisation of this specification on one stack, and there is exactly one at a
time. The current binding:

| Binding | Stack | Documents |
|---|---|---|
| Axon | Java 25 · Axon Framework 5 · Axon Server | [binding-axon.md](binding-axon.md), [adding-a-slice.md](adding-a-slice.md) |

When the architecture changes, the binding documents are rewritten and this one is not. The
migration is complete when every id above is discharged by the new binding, and the events
already written are still readable.
