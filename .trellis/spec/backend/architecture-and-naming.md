# Backend Architecture, Naming & Persistence Conventions

> Grounded in `docs/module-navigation.md`, `testsupport/architecture_boundary_test.go`, and commits `8ebb54c`, `338d0e7`, `560fa36`.

## 1. Module Inventory & Dependency Direction

Fixed top-level directories under `internal/` (enforced by `TestArchitectureInternalModuleInventorySkeleton`):
`app`, `platform`, `identity`, `authorization`, `navigation`, `apimetadata`, `organization`, `dictionary`, `files`, `messaging`, `audit`, `routecatalog`, `apidoc`, `uploadsecurity`.

- **Complex modules** follow `adapters -> application -> domain` strictly one-way; **simple modules** stay flat (`navigation`, `organization`, `dictionary`, `audit`, `uploadsecurity`, `routecatalog`, `apidoc`).
- **Core forbidden imports**: domain/application packages must NOT import `gin`, `gorm`, `go-redis`, `minio-go`, `/adapter(s)`, or `/global`.
- **Cross-module dependencies**: declare the minimal interface in the caller's `contracts.go`, and wire the implementation in `internal/app`. Never import another module's `adapters/` or `internal/app`.

## 2. Thin Composition Root (`internal/app`)

`internal/app` (`build.go`, `app.go`, `http.go`, `migrate.go`, `seed.go`) is strictly the composition root:
- **Allowed**: construct infrastructure via `internal/platform`, instantiate modules, wire `Dependencies` (`required` fields checked by `TestArchitectureDeclaredDependenciesAreWired`), convert lightweight bridge types, collect Route Descriptors, orchestrate migrate/seed phase order, and start background runners.
- **Forbidden**:
  - Direct queries or writes against business tables anywhere under `internal/app/` (AST-enforced).
  - Business orchestration, cross-module read aggregation, cleanup/scheduling logic, or data-migration helpers living in `internal/app` — keep them in their owning module (see `8ebb54c`).
  - Runtime type assertions in `internal/app` to work around missing contract methods.

## 3. HTTP Routing, Access Levels & Response Envelope

- **Single route registration point**: `internal/app/http.go` registers business routes exclusively from `routecatalog.Catalog`. Never call Gin `.GET/.POST/...` directly for business routes elsewhere.
- **Route Descriptor**: every business HTTP endpoint must declare Method, Path, Handler, static `AccessLevel` (`Public`, `Authenticated`, `PermissionControlled`), default permission code, audit category, and complete OpenAPI request/response schemas (drives `/docs` and `/docs/openapi.json`).
- **Static minimum floor**: Route Catalog's static `AccessLevel` is the minimum auth floor. Runtime API Metadata cannot downgrade an `Authenticated` or `PermissionControlled` route to anonymous.
- **Unified JSON envelope**: write all business JSON responses via `internal/platform/httpresponse` as `{code, error_code, msg, data}` (`msg="success"` and `error_code=""` on success; `null` for absent scalar/object; `[]` for empty lists). Raw binary/image/HTML/OpenAPI responses are explicit exceptions and must never append JSON after headers/body are committed.

## 4. Go Naming Convention (AST-Enforced)

Enforced by `TestArchitectureProductionFunctionNameLength` across `internal/**` and `main.go` (excluding `*_test.go`):
- **Hard limit**: every production function, type method, and interface method name MUST be **<= 24 characters**.
  - Do NOT add new entries to the exemption list (cap 28 chars) unless strictly paired with a domain type constructor/error and justified; stale exemptions fail the gate automatically.
- **Reuse context**: omit redundant module/receiver prefixes already implied by the package or receiver type.
- **Standard cross-module abbreviations**: use `Org`, `DLQ`, `Perm`, `Auth`, `Msg`, `WS`.
- **Options structs**: when a package accumulates 3+ long-prefixed Functional Options, consolidate into a `<Feature>Options` struct.
- **Adapter splitting**: split persistence adapters to match application contracts (e.g., separate `NewRepository` vs `NewMessageImageStore` in `files/adapters/gorm`) instead of creating one wide struct with long method prefixes.

## 5. GORM Queries & Logging

- **Existence / Seed lookups**: prefer `db.Limit(1).Find(&dest)` and check `tx.RowsAffected == 0` instead of `First(&dest)` so missing records do not emit noisy `record not found` logs (see `560fa36`).
- **Sanitized logging**: route GORM logs through `internal/platform/database` Zap logger with redaction; never log passwords, tokens, secret keys, or raw sensitive request bodies.
- **Atomic invariants**: keep related state mutations and authorization-version bumps inside the same transaction when required by the module's spec.
