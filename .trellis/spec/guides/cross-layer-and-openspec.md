# Cross-Layer Closure & OpenSpec Mode A Guide

> Bridges Trellis execution (`.trellis/`) with this repo's observable behavior specifications (`openspec/specs/`), domain glossary (`CONTEXT.md`), and cross-module invariants (grounded in `deafcea`, `docs/README.md`).

## 1. Two "Specs" — Strict Responsibility Split (Mode A)

| Source | Owns | Update Trigger |
| --- | --- | --- |
| `openspec/specs/<cap>/spec.md` | **What** — observable system behavior, route/auth semantics, error codes, UI contracts (`Requirement` + `WHEN/THEN/AND Scenario`) | Task changes externally observable behavior |
| `.trellis/spec/**` | **How** — coding conventions, architecture boundaries, verification commands, regression checklists | Task surfaces reusable engineering lessons or conventions |
| `CONTEXT.md` | Domain terminology and forbidden synonyms | New or refined domain concept |
| `docs/adr/` | High-cost, hard-to-reverse architecture decisions with real tradeoffs | Significant architectural decision |

**Workflow exclusivity**:
- Trellis (`.trellis/tasks/`) is the **sole task & execution workflow**.
- Do NOT trigger `openspec-propose`, `openspec-apply-change`, `openspec-verify-change`, `openspec-archive-change`, `openspec-continue-change`, or `openspec-ff-change` (and do not create new `openspec/changes/` directories).
- Keep using the CLI command `openspec validate --specs --no-interactive` whenever `openspec/specs/` is edited.
- **`docs/archive/**` is read-only historical archive**: NEVER treat files under `docs/archive/` as current source of truth or cite them for active behavior. Active guides live in `docs/README.md`, `docs/module-navigation.md`, `docs/modules/` (9 core summaries; `messaging`/`files`/`audit` are covered by `docs/runbooks/` + `openspec/specs/`), and `docs/runbooks/`.

## 2. Reading `openspec/specs/` in Trellis Tasks (Context Hygiene)

Trellis caps per-file JSONL injection at `32768` bytes by default (`context_injection.max_file_bytes` in `.trellis/config.yaml`).

- **Short specs (`<= 24 KB`)** (e.g., `api-response-contract`, `route-catalog`, `menu-api-impact-preview`, `authorization-overview`, `dict-management`, `identity`): may be referenced directly in `implement.jsonl` / `check.jsonl` when relevant.
- **Large specs (`> 24 KB`)** (e.g., `admin-workbench` ~106 KB, `user-management` ~54 KB, `internal-messaging` ~42 KB, `api-management` ~33 KB): **NEVER add the full file to `implement.jsonl` or `check.jsonl`**. During Plan, have `trellis-research` extract only the affected `Requirement` / `Scenario` blocks and `CONTEXT.md` terms into `{TASK_DIR}/research/behavior-contract.md`, then reference `{TASK_DIR}/research/` in JSONL.

## 3. Cross-Layer Closure Checklist (Auth / Route / API / Menu / UI)

Before marking any API, RBAC, Menu, or Workbench feature complete, verify every layer that touches the feature (learned from `deafcea`):

1. **Route Catalog & OpenAPI**: new/changed route declared via Route Descriptor with static `AccessLevel`, default `permission_code`, audit category, and OpenAPI schema.
2. **API Metadata & Drift States**: check all four `route_state` cases (`matched`, `metadata_only`, `catalog_only`, `access_mismatch`), read-only `expected_need_auth` / `expected_permission_code`, and ensure Metadata cannot downgrade static auth floors.
3. **Permission & Menu Bindings**: check `menu_apis` conflict guards when clearing `permission_code` (`""`), Navigation Coordinator atomic sync, and authorization-version invalidation.
4. **High-Impact Preview Guards**: verify `menu-api-impact-preview` fingerprint constraints on high-impact writes (permission/status changes, deletes, sync, catalog alignment, deprecated batch cleanup, button generation).
5. **Frontend Contract Alignment**: update `web/src/lib/models.ts`, `web/src/lib/api.ts`, `web/src/lib/errors.ts`, `testsupport/testdata/api-response-contract.json` (when shared error copy or envelope expectations change), affected pages, and `*.test.tsx`; keep Unicode code-point vs UTF-8 byte counting consistent across Go (`utf8.RuneCountInString` / `len`) and JS (`[...v].length` / `TextEncoder`).
6. **Scoped RBAC & Audit Closure**: verify every scoped management handler passes its exact operation `permCode` to `Resolve*Scope`, obeys canonical lock order (`organizations -> user_access_versions -> users -> roles(ASC) -> user_role_bindings`), does NOT re-expand `DescendantIDs` outside `Authorization`, and aligns `internal/audit/service.go` `Classify` whenever permission-mutation routes are added or retired (see `.trellis/spec/backend/scoped-rbac-and-locking.md`).
7. **Behavior Spec & Active Docs Sync (Before Commit)**: if observable behavior changed, update `openspec/specs/<cap>/spec.md` directly and run `openspec validate --specs --no-interactive`; if env vars, middleware topology, module boundaries, or user-facing routes changed, sync the matching `docs/runbooks/`, `docs/modules/`, or `docs/module-navigation.md` entry in the same task (and re-export `docs/assets/architecture/module-composition.{svg,png}` if module topology changed).
