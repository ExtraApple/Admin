# Backend Verification Gates

> Commands `trellis-implement` and `trellis-check` must run after edits. Match gate scope to changed files; never claim verification without running the commands after the final edit.

## 1. Mandatory Fast Gates (Always Run for Backend Changes)

Run from repository root:

```powershell
# 20 architecture & AST boundary tests (module roots, thin app, required deps, 24-char naming)
go test ./testsupport -run TestArchitecture -count=1

# Route Catalog, OpenAPI generation, composition root & startup wiring
go test ./internal/routecatalog ./internal/app -count=1

# All directly modified modules and affected callers
go test ./internal/<changed-module>/... -count=1
```

## 2. Full Backend Suite (Cross-Module or Shared Platform Changes)

Run when changes touch `internal/platform`, `internal/app`, `internal/routecatalog`, or 3+ business modules:

```powershell
go test ./... -count=1
```

## 3. Real Middleware Gates (When SQLite Cannot Cover the Semantics)

SQLite tests do NOT verify MySQL locking/DDL/concurrency, Redis streams/TTL/locks, MinIO object behavior, or RabbitMQ topology/DLQ semantics. When changing those paths, run the relevant script under `testsupport/testutil/`:

- `testsupport/testutil/run-*-gate.ps1` (check exact filenames before invoking; requires local services running per `docs/runbooks/configuration.md`).
- If local middleware is unavailable in the current environment, report the exact unverified gate explicitly rather than claiming full coverage.

## 4. OpenSpec Format Gate (When Observable Behavior Changed)

Whenever `openspec/specs/<capability>/spec.md` is updated:

```powershell
openspec validate --specs --no-interactive
```

Must report `0 failed`.
