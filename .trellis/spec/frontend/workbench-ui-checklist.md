# Workbench UI, API Client & Regression Checklist (`web/`)

> Grounded in `README.md`, `docs/module-navigation.md`, `web/package.json`, and regression commits `75c43bc`, `60c29ea`, `0c204b7`.

## 1. Stack & Entry Boundaries

- Stack: React 19, TypeScript, Vite, Tailwind CSS 4, Radix UI / shadcn/ui, TanStack Table, Vitest (`web/package.json`).
- Runtime entry is `web/index.html` (`web/src/App.tsx`). `web/preview.html` is static visual reference only.

## 2. API Client & Session Contract

- **Single JSON Client**: all business JSON requests MUST go through `web/src/lib/api.ts` (`api.get/post/put/delete`).
  - Accepts only `{code, error_code, msg, data}` with HTTP status matching `code`, `error_code === ""`, `msg === "success"`.
  - No compatibility shims for legacy envelopes, field aliases, or English-message branching.
  - Binary downloads use `api.blob`, avatars use `api.image`, raw OpenAPI uses `api.raw`. Same-origin paths only; public auth/avatar/doc paths must NOT attach Bearer tokens.
- **Error mapping**: map stable `errorCode` to Chinese UI copy in `web/src/lib/errors.ts` (and keep `testsupport/testdata/api-response-contract.json` verbatim in sync whenever shared localized error text changes, as both `web/src/lib/api.test.ts` and Go `internal/platform/httpresponse/response_test.go` assert it); map 422 `data.fields[]` by JSON field name (supporting multiple errors per field). Never display raw error objects, internal causes, stacks, passwords, tokens, or rejected secret values.
- **Session security** (`web/src/lib/session.tsx`):
  - Access Token stays in memory only; Refresh Token is HttpOnly Cookie (`X-Admin-Request: 1`, plus unpredictable `X-Refresh-Attempt-ID` for `/api/refresh`).
  - `localStorage` (`admin-workbench.auth.*`) coordinates non-credential events only — never persist tokens, user profiles, or permission lists.
  - Logout failure must preserve pending-logout marker across refreshes and show retry UI; never claim logout succeeded until confirmed.
- **Module ownership boundaries & Scoped RBAC UI invariants**:
  - User-targeted role-binding writes (`PUT /api/admin/users/:id/role-bindings`, `/users/:id/role-bindings`) belong to Authorization; organization membership writes (`PUT /api/admin/users/:id/organizations`) belong to Organization. Never simulate per-user updates by overwriting an entire role/org membership list.
  - **Protected user detection**: always read `user.protected` from `AdminUser` / `DeletedAdminUser` (never scan `user.role_bindings` for `role_code === 'admin'`, because regional admins do not receive hidden `global` bindings).
  - **Unmanaged bindings & conflict reloads**: in `UserRoleBindingsForm`, isolate visible `manageable === false` bindings as read-only and never submit them in `bindings[]`; skip fetching `/api/admin/organizations/tree` when lacking `admin.organizations.tree.get`; after a `409 AUTHZ_CONFLICT` reload, if a drafted role switched `scoped -> global` while the draft row still holds a non-`global` scope, NEVER display a false disabled `global` selector — keep the selector enabled with the mismatched scope shown truthfully until the user switches it to `global` (and resets `organization_id` to `0`).
  - **In-flight async dialog lookups**: hooks like `useRoleDelete` that fetch `/api/admin/roles/:id/bindings` for confirmation dialogs must invalidate their request serial counter before mutations AND on unmount so stale responses cannot overwrite post-error or unmounted state.
  - Read-only views (e.g., `/authorization-overview`, `/authorization-risks`) must not perform repair writes directly, and `ScopeBand` must render `scope.scope_mode` (`global` | `scoped` | `self`).

## 3. Radix Portal, CSS Variables & Layout Traps (High-Frequency Regressions)

- **`:root` variable scope** (`60c29ea`): Radix UI Portals render under `document.body`, outside page wrapper classes. Any `--mg-*`, surface, border, or `--popover-shadow` variable used by dropdowns, selects, dialogs, or drawers MUST be defined on `:root` so overlays never turn transparent or lose contrast.
- **Menu & popover alignment** (`75c43bc`, `60c29ea`):
  - Align action popovers explicitly (e.g., right-aligned on desktop, left-aligned on narrow viewports) and enable viewport collision flip so menus never clip off-screen.
  - Preserve left indicator indentation on desktop select/dropdown items.
- **Responsive breakpoints & touch targets** (`0c204b7`):
  - Desktop sidebar fixed `228px`; `<=850px` switches to navigation Sheet; action buttons `32px` compact on desktop and `>=44px` touch target on `<=850px`.
  - `<=520px` metadata/detail grids fall back to single-column stacking; drawer headers reserve clearance (e.g., `48px` right) so titles never collide with the close button.
- **Structured detail & transient state reset** (`0c204b7`):
  - Format valid JSON object/array payloads with 2-space indentation and safe truncation/collapse thresholds; show copy errors in an independent `role="alert"`.
  - Reset transient drawer/modal states (copied indicator, expand/collapse, local form errors) whenever the selected record changes or the drawer reopens.
  - Keep unsaved-edit navigation guards, Escape dismissal, and trigger focus restoration working across desktop and mobile Sheet.

## 4. Verification Gates

Run after the final frontend edit:

```powershell
npm --prefix web run typecheck
npm --prefix web run test
```

- Every UI bug fix or interactive feature MUST include or update `*.test.tsx` regression coverage in `web/src/pages/` or `web/src/components/`.
- When modifying layout, overlays, or CSS variables, verify the rendered page in a real browser when a runtime is available, and note any unverified visual check explicitly.
