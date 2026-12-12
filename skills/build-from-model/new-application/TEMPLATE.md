# The new-application template

Everything in this directory except this file is a new application's skeleton: the Gradle build,
each module with its infrastructure (composition root, settings, domain configuration, HTTP server
and its problem-details error mapping, read-model persistence and token store, Kafka publisher,
OpenTelemetry span factory and agent extension, the automation schedule), the local
docker-compose stack, a React UI shell, and the app-level docs the `build-from-model` skill reads.
It has no slices: the skill builds every slice from the model afterwards.

This file is not copied into the application.

## Placeholders

| Placeholder | Stands for | Rule | Example |
|---|---|---|---|
| `__APP__` | the app's name; modules are `__APP__-core`, `__APP__-api`, … | lower-case letters and digits, starting with a letter | `shop` |
| `__Name__` | the same name in PascalCase, for class names (`__Name__Application`) | letters and digits, starting upper-case | `Shop` |
| `__PACKAGE__` | the Java base package; the domain is `__PACKAGE__.core` | a Java package name, lower-case | `com.shop` |
| `__PACKAGE_PATH__` | `__PACKAGE__` with `/` for `.`, for directory names | | `com/shop` |
| `__MODEL__` | the model's markdown file, relative to the application's root | | `model.md` |
| `__NAMESPACE__` | the events namespace: stored event names are `__NAMESPACE__.<EventName>` | lower-case letters and digits, starting with a letter | `shop` |

The namespace defaults to the app's name. The generated tags class is the namespace in
PascalCase plus `Tags` (`ShopTags`), so it needs no placeholder.

## Instantiating

In the directory that holds the model (`__MODEL__` and its sibling `<model>-slices/`):

1. **Copy every file** in this directory, keeping the relative paths, except `TEMPLATE.md`. Copy
   the binary and script files byte for byte: `gradle/wrapper/gradle-wrapper.jar`, `gradlew` and
   `gradlew.bat`. Keep `gradlew` executable.
2. **Substitute the placeholders in every file whose name ends in `.tmpl`, and drop the `.tmpl`.**
   Files without `.tmpl` hold no placeholders and are copied as they are. (`.gitignore.tmpl` is a
   `.tmpl` only so it doesn't act as an ignore file inside this repository.)
3. **Substitute the placeholders in every path**, directories included:
   `modules/__APP__-core/src/main/java/__PACKAGE_PATH__/core/__Name__DomainConfiguration.java.tmpl`
   becomes `modules/shop-core/src/main/java/com/shop/core/ShopDomainConfiguration.java`.
4. **Copy `../logical-spec.md`** (beside this directory, in the skill) to `docs/logical-spec.md`.

Substitute `__PACKAGE_PATH__` as a whole token, not as `__PACKAGE__` followed by `_PATH__`. After
instantiating, nothing in the application should match `__[A-Za-z_]+__`.

Then `emb generate` writes the model's code into `modules/__APP__-core/src/generated/java`, and
`./gradlew build` compiles every module and runs the skeleton's tests. The generated code for
every slice compiles in the skeleton before any slice is written.

`internal/newapp` in this repository does exactly these steps, and its tests check that the
result builds (`EMB_AXON_BUILD_NEW_APP=1 go test ./internal/newapp -v -timeout 30m`).

## What is deliberately not here

- **Anything belonging to a slice**: handlers, refusals, projections, repositories, migrations,
  routes, consumers, service adapters, screens and their tests. The skill writes them from the
  model, following `docs/adding-a-slice.md`.
- **`EventNamingTest`**: it has one case per event, so it is written once the events are
  generated (see `docs/adding-a-slice.md`).
- **Inbound Kafka consumers and simulated service adapters**: each belongs to a Translation slice
  or a service the model declares.
- **Decision records and provenance**: they record one application's history, not the stack's.
