# Scoped RBAC, Per-Permission Scope & Concurrency Lock Order

> Grounded in [ADR 0017](../../../docs/adr/0017-scoped-rbac-role-bindings.md) and `12-19-migrate-to-scoped-rbac`. Mandatory code-spec for any work touching `internal/authorization`, `user_role_bindings`, cross-module scope checks (`identity`, `organization`, `messaging`), role/user/organization lifecycle writes, or permission audit classification.

## 1. Scope / Trigger

Apply this spec whenever changing:
- `roles.scope_level` or `user_role_bindings` schema, indexes, constraints, or Seeds (`authorization`, `identity`, `dictionary`).
- Any `Resolve*Scope` call site or `internal/app` scope bridge (`identity`, `organization`, `messaging`, `authorization` overview/risks).
- Delegated role-binding writes (`PUT /api/admin/users/:id/role-bindings`), role-binding reads (`GET /api/admin/roles/:id/bindings`), or role/user/organization lifecycle mutations that lock authorization tables.
- Permission-mutation audit categorization (`internal/audit/service.go` `Classify`).

## 2. Signatures

### Database Schema (`internal/authorization/adapters/gorm/models.go`)
- `roles`: `scope_level varchar(24) NOT NULL DEFAULT 'scoped'` with table-level `CHECK (scope_level IN ('global','scoped'))` (`ck_roles_scope_level`). Retired: `roles.data_scope`.
- `user_role_bindings(id, user_id, role_id, scope_type, organization_id, created_at, updated_at)`:
  - Unique index `uk_user_role_binding(user_id, role_id, scope_type, organization_id)`.
  - Query indexes: `idx_urb_user_role(user_id, role_id)`, `idx_urb_role_user(role_id, user_id)`, `idx_urb_org_scope(organization_id, scope_type)`.
  - Table-level `CHECK` (`ck_urb_scope_org`): `(scope_type IN ('global','self') AND organization_id = 0) OR (scope_type IN ('org','org_tree') AND organization_id > 0)`.
  - Retired tables: `user_roles`, `role_data_scopes`.

### Domain & Application (`internal/authorization/`)
- Domain: `ScopeLevel` (`global` | `scoped`), `BindingScope` (`global` | `self` | `org` | `org_tree`), `RoleBinding`, `ParseScopeLevel`, `ParseBindingScope`, `ValidBinding(level, scope, orgID)`, `IsGlobalAdmin(role, binding)`.
- Scope resolution (all production names `<= 24` chars):
  - `ResolveOrgScope(ctx, principal, permCode)` / `ResolveOrgManageScope(ctx, principal, permCode)`
  - `ResolveUserScope(ctx, principal, permCode)` / `ResolveUserManageScope(ctx, principal, permCode)`
- Binding & lifecycle APIs:
  - `SetUserRoleBindings(ctx, operatorID, targetID, req)` -> `(int, error)`
  - `ListRoleBindings(ctx, operatorID, roleID)` -> `(RoleBindingsView, error)`
  - `UserBindingViews(ctx, operatorID, viewPermCode, userIDs)` -> `([]UserBindingView, map[uint]UserBindingMeta, error)`
  - `LockOrgRefs(ctx, operatorID, orgID, memberIDs)` / `DependentUserIDs(ctx, changedRootIDs)`

### HTTP Endpoints (`internal/authorization/adapters/http/routes.go`)
- `GET /api/admin/roles/:id/bindings` (`admin.roles.id.bindings.get`)
- `PUT /api/admin/users/:id/role-bindings` (`admin.users.id.role-bindings.put`)
- Retired (must NOT be re-introduced): `GET/POST /api/admin/roles/:id/data-scope`, `GET/POST /api/admin/roles/:id/users`, `PUT /api/admin/users/:id/roles`.

## 3. Contracts

### Payload Contracts
- `Role`: `{ id, name, code, description, sort, status, scope_level }` (`POST` defaults empty `scope_level` to `"scoped"`; `PUT` rejects explicit `""` with `422`).
- `GET /api/admin/roles/:id/bindings` `data`: `{ role_id, binding_count, user_count, has_unmanaged_bindings, bindings: [{ user_id, username, nickname, user_status, scope_type, organization_id, organization_name }] }` (empty array `[]`, never `null`).
- `PUT /api/admin/users/:id/role-bindings`:
  - Request: `{ bindings: [{ role_id, scope_type, organization_id }], expected_access_version }`
  - Response `data`: `{ access_version }`
- `AdminUser`: `{ ..., role_bindings: [{ role_id, role_code, role_name, role_status, role_scope_level, scope_type, organization_id, organization_name, manageable }], has_unmanaged_role_bindings, protected, organizations, has_unmanaged_organizations, access_version }`.
- `DeletedAdminUser`: `{ ..., protected, role_bindings, organizations, access_version }`.
- `AuthorizationOverviewScope`: `{ scope_mode: "global" | "scoped" | "self", organization_count }`.

### Runtime & Security Invariants
1. **Per-permission scope evaluation (no privilege bleed)**:
   - Empty `permCode` fails closed (`422 AUTHZ_VALIDATION_INVALID`).
   - Active `admin(global, 0)` short-circuits `All = true`.
   - Otherwise union ONLY enabled bindings whose role holds `permCode`. Zero match returns empty `OrganizationScope{}` / `UserScope{}` (never implicitly includes `principal.UserID`).
   - `user_organizations` is HR/directory membership ONLY — never used to compute operator scope or `DependentUserIDs`.
   - `Authorization` is the sole `org_tree` expander; callers (including `messaging`) MUST NOT re-call `DescendantIDs` on `OrganizationScope`.
2. **Scope Ceiling + Grant Ceiling (`SetUserRoleBindings` & `UserBindingViews`)**:
   - Compute `treeOrgSet = DescendantIDs(operator's org_tree roots)` separately from `orgSet = treeOrgSet ∪ operator's org IDs`.
   - Pure `org(X)` NEVER satisfies `org_tree(X)` (even when `X` is a leaf org).
   - Non-`admin` granting `(role, scope)` must cover EVERY permission code on `role` at `scope` (`global` requires `all`; `org` requires `all || orgID ∈ orgSet`; `org_tree` requires `all || orgID ∈ treeOrgSet`; `self` requires `hasAny`).
   - `canManageBinding` MUST use identical rules on read (`UserBindingViews`) and write (`SetUserRoleBindings`).
   - Unmanaged bindings are retained untouched (no delete/re-insert); equivalent target is a no-op without bumping `user_access_versions`.
3. **Canonical InnoDB Deadlock-Free Lock Order (CRITICAL)**:
   > **`organizations` (`WithLockedHierarchy` / `LockOrganizationParents`) → `user_access_versions` (`Ensure` / `LockExisting`) → `users` (ascending ID) → `roles` (ascending `role_id`) → `user_role_bindings` (`FOR UPDATE` drift check)**
   - Every current-read scope call (`current == true`) MUST acquire ascending `roles` locks via `lockUserBindingTargets` BEFORE `CurrentBindingsForUser` (`FOR UPDATE`).
   - Identity mutations (`UserService.{UpdateByAdmin,Delete,ToggleStatus,Kick,Restore,Anonymize}`) lock `WithLockedHierarchy` -> `versions.LockExisting` -> `ProtectedUserIDs` inside `identityAccessManager.IsProtectedUser` before reading managed scope.
   - `internal/app/organization.go` maps `authapplication.CodeConflict` from BOTH `LockOrgRefs` and `DependentUserIDs` to `organization.CodeConflict` (`409 ORG_CONFLICT`).
4. **Audit classification**: `internal/audit/service.go` `Classify` classifies `PUT /api/admin/users/:id/role-bindings` (and `roles/*/{permissions,menus}`) as `AuditCategoryPermission`; `GET /api/admin/roles/:id/bindings` stays `AuditCategoryDataAccess`.

## 4. Validation & Error Matrix

| Condition | HTTP | Error Code / Field Error |
| --- | --- | --- |
| Missing/malformed `bindings` or nested DTO item | `422` | `AUTHZ_VALIDATION_INVALID` (`field: "bindings"`, `AUTHZ_BINDINGS_INVALID`) |
| `expected_access_version <= 0` or missing | `422` | `AUTHZ_VALIDATION_INVALID` (`field: "expected_access_version"`, `AUTHZ_ACCESS_VERSION_INVALID`) |
| Empty `permCode`, invalid `scope_level`/`scope_type`, `scope_level × scope_type` mismatch (`global` template with non-`global` scope), nonexistent `role_id` or `organization_id` | `422` | `AUTHZ_VALIDATION_INVALID` |
| Self target, nonexistent target user, or soft-deleted target user | `422` | `AUTHZ_INVALID_USER` |
| Target user out of operator scope, Scope Ceiling violation (incl. leaf `org -> org_tree`, regional admin granting `global`/`self` or `global` template), Grant Ceiling violation | `403` | `AUTHZ_PERMISSION_DENIED` |
| Protected target user, `admin` role in write, stale `expected_access_version`, `UpdateRole` `scoped -> global` while non-`global` bindings exist, concurrent `lockUserBindingTargets` drift | `409` | `AUTHZ_CONFLICT` (`ORG_CONFLICT` via `organization` adapters) |
| Deleting organization still referenced by `org` / `org_tree` rows in `user_role_bindings` | `409` | `ORG_CONFLICT` |

## 5. Good / Base / Bad Cases

- **Good**: Operator with `(EastWrite, org_tree, East)` + `(NorthRead, org_tree, North)` calling `PUT /api/admin/users/:id` resolves scope using `admin.users.id.put` (East only — North never receives write access); regional admin saving `bindings: []` clears only manageable bindings while retaining out-of-scope rows untouched.
- **Base**: Active `admin(global, 0)` short-circuits `All`; `UpdateRole` `global -> scoped` always succeeds; no-op `SetUserRoleBindings` returns current `access_version` without incrementing.
- **Bad**: Passing `""` or another route's `permCode` to `Resolve*Scope`; calling `CurrentBindingsForUser` before locking `roles` in ascending order; calling `organizations.DescendantIDs(scope.OrganizationIDs)` inside `messaging` (escalates `org` to `org_tree`); querying `user_organizations` in `DependentUserIDs`.

## 6. Tests Required

Run after edits:
- `go test ./testsupport -run TestArchitecture -count=1` (verifies `<= 24`-char names, thin `internal/app`, wired dependencies)
- `go test ./internal/authorization/... ./internal/identity/... ./internal/organization/... ./internal/messaging/... ./internal/audit/... ./internal/app/... -count=1`
- `go test -tags=mysql_integration -run '^$' ./...` (plus live `run-mysql-gate.ps1` when local MySQL is running)

Assertion points when modifying this subsystem:
1. Cross-org privilege bleed blocked across `Identity`, `Organization`, `Messaging`, and `AuthorizationOverview`.
2. Leaf `org(X)` cannot grant `org_tree(X)` (`403 AUTHZ_PERMISSION_DENIED`), and Grant Ceiling blocks missing permission codes (`403 AUTHZ_PERMISSION_DENIED`).
3. SQLite `BEFORE UPDATE/DELETE` trigger on `user_role_bindings` proves retained unmanaged bindings are never rewritten.
4. `scoped -> global` returns `409 AUTHZ_CONFLICT` when non-`global` bindings exist; `DeleteUnit` blocked by `org`/`org_tree` binding; `UpdateUnit` move-tree invalidates `org_tree` bindings decoupled from `user_organizations`.
5. `audit.Classify("PUT", "/api/admin/users/7/role-bindings") == AuditCategoryPermission`.

## 7. Wrong vs Correct

### Lock Order on Managed Mutations
#### Wrong
```go
// Locks users/roles BEFORE organizations -> deadlocks against SetUserRoleBindings
if protected, err := s.authorization.ProtectedUserIDs(tx, []uint{opID, targetID}); err != nil {
    return err
}
scope, err := s.authorization.ResolveUserManageScope(tx, principal, perm) // acquires organizations lock late!
```
#### Correct
```go
// Canonical order: organizations -> user_access_versions -> users -> roles(ASC) -> user_role_bindings
err := a.organizations.WithLockedHierarchy(tx, func(tx context.Context) error {
    if err := a.versions.LockExisting(tx, []uint{targetID}); err != nil {
        return err
    }
    _, err := a.authorization.ProtectedUserIDs(tx, []uint{opID, targetID})
    return err
})
```

### Messaging Scope Consumption
#### Wrong
```go
// Re-expanding OrganizationScope escalates single-org `org` bindings into `org_tree`!
scope, err := s.authorization.OrganizationScope(ctx, actorID, perm)
ids, err := s.organizations.DescendantIDs(ctx, scope.OrganizationIDs)
```
#### Correct
```go
// Authorization already expanded `org_tree` and kept `org` exact.
scope, err := s.authorization.OrganizationScope(ctx, actorID, perm)
ids := scope.OrganizationIDs
```
