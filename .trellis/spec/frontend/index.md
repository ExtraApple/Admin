# Frontend Workbench Guidelines (`web/`)

> Conventions and regression checklist for the React + TypeScript Admin Workbench under `web/`.

## Guidelines Index

| Guide | Covers |
| --- | --- |
| [Workbench UI & Contract Checklist](./workbench-ui-checklist.md) | `web/src/lib/api.ts` envelope/session rules, module ownership boundaries, Radix Portal `:root` variables, responsive/touch breakpoints, state reset, Vitest & visual verification |

## Pre-Development Checklist

- [ ] Entry is `web/index.html` (never treat `web/preview.html` as runtime app).
- [ ] Read [Workbench UI & Contract Checklist](./workbench-ui-checklist.md).
- [ ] For behavior changes, consult the relevant section of `openspec/specs/admin-workbench/spec.md` via `{TASK_DIR}/research/behavior-contract.md` (do NOT inject the full 106 KB file into JSONL) and `openspec/specs/api-response-contract/spec.md`.

## Quality Check

- [ ] All JSON API calls go through `web/src/lib/api.ts`; no legacy envelope or raw `fetch` bypasses.
- [ ] Radix Portal overlays (`DropdownMenu`, `Select`, `Dialog`, `Tooltip`, etc.) use CSS variables declared on `:root` with solid background, border contrast, and collision handling.
- [ ] Desktop (`32px`) vs narrow (`<=850px`, `44px` touch target) vs mobile (`<=520px`, single-column) layouts and header close-button clearance are intact.
- [ ] Drawer/modal transient states reset on item switch or reopen; unsaved-edit navigation guards remain intact.
- [ ] `npm --prefix web run typecheck` and `npm --prefix web run test` pass with regression tests covering changed UI paths.
