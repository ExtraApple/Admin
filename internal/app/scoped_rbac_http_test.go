package app_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	authgorm "admin/internal/authorization/adapters/gorm"
	authdomain "admin/internal/authorization/domain"
	identitydomain "admin/internal/identity/domain"
	messaginggorm "admin/internal/messaging/adapters/gorm"
	"admin/internal/organization"
)

func TestScopedRBACHTTPPreventsCrossOrgPrivilegeBleedAndSeparatesOrgFromOrgTree(t *testing.T) {
	fixture := newWorkbenchHTTPFixture(t)
	fixture.permissions = append(fixture.permissions,
		"admin.messages.category.manage",
		"admin.authorization.overview.get",
		"admin.authorization.risks.get",
	)
	db := fixture.db

	deptA := organization.Unit{Name: "Dept A", Code: "bleed-a", Status: 1}
	deptB := organization.Unit{Name: "Dept B", Code: "bleed-b", Status: 1}
	if err := db.Create(&[]*organization.Unit{&deptA, &deptB}).Error; err != nil {
		t.Fatal(err)
	}
	subA := organization.Unit{Name: "Sub A", Code: "bleed-sub-a", ParentID: deptA.ID, Status: 1}
	if err := db.Create(&subA).Error; err != nil {
		t.Fatal(err)
	}

	cats := []messaginggorm.MessageCategory{
		{OrganizationID: deptA.ID, Code: "cat-a", Name: "Cat A", Enabled: true},
		{OrganizationID: subA.ID, Code: "cat-sub-a", Name: "Cat Sub A", Enabled: true},
		{OrganizationID: deptB.ID, Code: "cat-b", Name: "Cat B", Enabled: true},
	}
	if err := db.Create(&cats).Error; err != nil {
		t.Fatal(err)
	}

	hybrid := identitydomain.User{Username: "hybrid-op", Email: "hybrid@example.test", Password: "private", Status: 1}
	treeOp := identitydomain.User{Username: "tree-op", Email: "tree@example.test", Password: "private", Status: 1}
	if err := db.Create(&[]*identitydomain.User{&hybrid, &treeOp}).Error; err != nil {
		t.Fatal(err)
	}

	catRole := authgorm.Role{Name: "Cat Manager", Code: "cat-mgr", Status: 1, ScopeLevel: string(authdomain.ScopeLevelScoped)}
	userReadRole := authgorm.Role{Name: "User Reader", Code: "user-rdr", Status: 1, ScopeLevel: string(authdomain.ScopeLevelScoped)}
	if err := db.Create(&[]*authgorm.Role{&catRole, &userReadRole}).Error; err != nil {
		t.Fatal(err)
	}
	grantWorkbenchPermissions(t, db, catRole.ID, "admin.messages.category.manage", "admin.authorization.overview.get")
	grantWorkbenchPermissions(t, db, userReadRole.ID, "admin.users.get")

	if err := db.Create(&[]authgorm.UserRoleBinding{
		{UserID: hybrid.ID, RoleID: catRole.ID, ScopeType: string(authdomain.BindingOrg), OrganizationID: deptA.ID},
		{UserID: hybrid.ID, RoleID: userReadRole.ID, ScopeType: string(authdomain.BindingOrg), OrganizationID: deptB.ID},
		{UserID: treeOp.ID, RoleID: catRole.ID, ScopeType: string(authdomain.BindingOrgTree), OrganizationID: deptA.ID},
	}).Error; err != nil {
		t.Fatal(err)
	}

	// hybrid has catRole ONLY on org deptA (not subA, not deptB) and userReadRole on deptB.
	// Single-org binding must NOT expand into subA and must NOT bleed into deptB.
	fixture.operatorID = hybrid.ID
	catData := workbenchEnvelope(t, fixture.request(http.MethodGet, "/api/admin/message-categories?page=1&size=20", "", true), http.StatusOK, "")
	var catPage struct {
		Items []struct {
			OrganizationID uint `json:"organization_id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(catData, &catPage); err != nil {
		t.Fatal(err)
	}
	if len(catPage.Items) != 1 || catPage.Items[0].OrganizationID != deptA.ID {
		t.Fatalf("single-org hybrid categories = %#v, want only deptA (%d)", catPage.Items, deptA.ID)
	}

	ovData := workbenchEnvelope(t, fixture.request(http.MethodGet, "/api/admin/authorization-overview", "", true), http.StatusOK, "")
	var ov struct {
		Scope struct {
			ScopeMode         string `json:"scope_mode"`
			OrganizationCount int    `json:"organization_count"`
		} `json:"scope"`
	}
	if err := json.Unmarshal(ovData, &ov); err != nil {
		t.Fatal(err)
	}
	if ov.Scope.ScopeMode != "scoped" || ov.Scope.OrganizationCount != 1 {
		t.Fatalf("hybrid overview scope = %#v, want scoped with 1 org (deptA only)", ov.Scope)
	}

	// treeOp has catRole on org_tree deptA -> sees both deptA and subA, still not deptB.
	fixture.operatorID = treeOp.ID
	treeCatData := workbenchEnvelope(t, fixture.request(http.MethodGet, "/api/admin/message-categories?page=1&size=20", "", true), http.StatusOK, "")
	var treeCatPage struct {
		Items []struct {
			OrganizationID uint `json:"organization_id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(treeCatData, &treeCatPage); err != nil {
		t.Fatal(err)
	}
	if len(treeCatPage.Items) != 2 {
		t.Fatalf("org_tree categories = %#v, want deptA + subA", treeCatPage.Items)
	}
}

func TestScopedRBACHTTPBindingCeilingsRoleGuardsOrgDeleteAndRetiredRoutes(t *testing.T) {
	fixture := newWorkbenchHTTPFixture(t)
	fixture.permissions = append(fixture.permissions,
		"admin.roles.id.put",
		"admin.organizations.id.delete",
	)
	db := fixture.db

	leafA := organization.Unit{Name: "Leaf A", Code: "leaf-a", Status: 1}
	deptB := organization.Unit{Name: "Dept B", Code: "dept-b", Status: 1}
	if err := db.Create(&[]*organization.Unit{&leafA, &deptB}).Error; err != nil {
		t.Fatal(err)
	}
	manager := identitydomain.User{Username: "ceil-mgr", Email: "ceil-mgr@example.test", Password: "private", Status: 1}
	target := identitydomain.User{Username: "ceil-target", Email: "ceil-target@example.test", Password: "private", Status: 1}
	outsider := identitydomain.User{Username: "ceil-out", Email: "ceil-out@example.test", Password: "private", Status: 1}
	if err := db.Create(&[]*identitydomain.User{&manager, &target, &outsider}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]organization.Membership{
		{UserID: target.ID, OrganizationID: leafA.ID},
		{UserID: outsider.ID, OrganizationID: deptB.ID},
	}).Error; err != nil {
		t.Fatal(err)
	}

	mgrRole := authgorm.Role{Name: "Leaf Manager", Code: "leaf-mgr", Status: 1, ScopeLevel: string(authdomain.ScopeLevelScoped)}
	weakRole := authgorm.Role{Name: "Weak Role", Code: "weak-role", Status: 1, ScopeLevel: string(authdomain.ScopeLevelScoped)}
	strongRole := authgorm.Role{Name: "Strong Role", Code: "strong-role", Status: 1, ScopeLevel: string(authdomain.ScopeLevelScoped)}
	if err := db.Create(&[]*authgorm.Role{&mgrRole, &weakRole, &strongRole}).Error; err != nil {
		t.Fatal(err)
	}
	grantWorkbenchPermissions(t, db, mgrRole.ID, "admin.users.id.role-bindings.put", "admin.roles.id.bindings.get", "admin.users.get")
	grantWorkbenchPermissions(t, db, weakRole.ID, "admin.users.get")
	grantWorkbenchPermissions(t, db, strongRole.ID, "admin.users.get", "admin.roles.id.put")

	if err := db.Create(&[]authgorm.UserRoleBinding{
		{UserID: manager.ID, RoleID: mgrRole.ID, ScopeType: string(authdomain.BindingOrg), OrganizationID: leafA.ID},
		{UserID: target.ID, RoleID: weakRole.ID, ScopeType: string(authdomain.BindingOrg), OrganizationID: deptB.ID},
		{UserID: outsider.ID, RoleID: weakRole.ID, ScopeType: string(authdomain.BindingOrg), OrganizationID: deptB.ID},
	}).Error; err != nil {
		t.Fatal(err)
	}

	// 1. Scoped manager: Scope Ceiling rejects org_tree even on a leaf org.
	fixture.operatorID = manager.ID
	putPath := fmt.Sprintf("/api/admin/users/%d/role-bindings", target.ID)
	workbenchEnvelope(t, fixture.request(http.MethodPut, putPath, fmt.Sprintf(`{"bindings":[{"role_id":%d,"scope_type":"org_tree","organization_id":%d}],"expected_access_version":1}`, weakRole.ID, leafA.ID), true), http.StatusForbidden, "AUTHZ_PERMISSION_DENIED")

	// 2. Grant Ceiling rejects granting a role with permissions operator lacks.
	workbenchEnvelope(t, fixture.request(http.MethodPut, putPath, fmt.Sprintf(`{"bindings":[{"role_id":%d,"scope_type":"org","organization_id":%d}],"expected_access_version":1}`, strongRole.ID, leafA.ID), true), http.StatusForbidden, "AUTHZ_PERMISSION_DENIED")

	// 3. Validation error reports field="bindings", error_code="AUTHZ_BINDINGS_INVALID".
	invalidData := workbenchEnvelope(t, fixture.request(http.MethodPut, putPath, `{"expected_access_version":1}`, true), http.StatusUnprocessableEntity, "AUTHZ_VALIDATION_INVALID")
	var validationBody struct {
		Fields []struct {
			Field     string `json:"field"`
			ErrorCode string `json:"error_code"`
		} `json:"fields"`
	}
	if err := json.Unmarshal(invalidData, &validationBody); err != nil || len(validationBody.Fields) != 1 || validationBody.Fields[0].Field != "bindings" || validationBody.Fields[0].ErrorCode != "AUTHZ_BINDINGS_INVALID" {
		t.Fatalf("validation field errors = %s", string(invalidData))
	}

	// 4. Valid write adds manageable binding and retains target's out-of-scope deptB binding.
	workbenchEnvelope(t, fixture.request(http.MethodPut, putPath, fmt.Sprintf(`{"bindings":[{"role_id":%d,"scope_type":"org","organization_id":%d}],"expected_access_version":1}`, weakRole.ID, leafA.ID), true), http.StatusOK, "")

	// 5. GET /api/admin/roles/:id/bindings scopes to operator's visible orgs & users and flags unmanaged bindings.
	bindingsData := workbenchEnvelope(t, fixture.request(http.MethodGet, fmt.Sprintf("/api/admin/roles/%d/bindings", weakRole.ID), "", true), http.StatusOK, "")
	var roleView struct {
		BindingCount         int  `json:"binding_count"`
		UserCount            int  `json:"user_count"`
		HasUnmanagedBindings bool `json:"has_unmanaged_bindings"`
	}
	if err := json.Unmarshal(bindingsData, &roleView); err != nil {
		t.Fatal(err)
	}
	if roleView.BindingCount != 1 || roleView.UserCount != 1 || !roleView.HasUnmanagedBindings {
		t.Fatalf("scoped role bindings view = %#v, want 1 visible binding with has_unmanaged_bindings=true", roleView)
	}

	// 6. Admin: scoped -> global fails 409 AUTHZ_CONFLICT when non-global bindings exist; explicit "" fails 422.
	fixture.operatorID = 1
	rolePutPath := fmt.Sprintf("/api/admin/roles/%d", weakRole.ID)
	workbenchEnvelope(t, fixture.request(http.MethodPut, rolePutPath, `{"scope_level":"global"}`, true), http.StatusConflict, "AUTHZ_CONFLICT")
	workbenchEnvelope(t, fixture.request(http.MethodPut, rolePutPath, `{"scope_level":""}`, true), http.StatusUnprocessableEntity, "AUTHZ_VALIDATION_INVALID")

	// 7. DELETE org is blocked by existing org/org_tree role bindings even with no member rows.
	unmembered := organization.Unit{Name: "Binding Only Org", Code: "binding-only-org", Status: 1}
	if err := db.Create(&unmembered).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&authgorm.UserRoleBinding{UserID: outsider.ID, RoleID: weakRole.ID, ScopeType: string(authdomain.BindingOrg), OrganizationID: unmembered.ID}).Error; err != nil {
		t.Fatal(err)
	}
	workbenchEnvelope(t, fixture.request(http.MethodDelete, fmt.Sprintf("/api/admin/organizations/%d", unmembered.ID), "", true), http.StatusConflict, "ORG_CONFLICT")

	// 8. All 5 retired RBAC routes return 404.
	for _, retired := range []struct{ method, path string }{
		{http.MethodGet, fmt.Sprintf("/api/admin/roles/%d/data-scope", weakRole.ID)},
		{http.MethodPost, fmt.Sprintf("/api/admin/roles/%d/data-scope", weakRole.ID)},
		{http.MethodGet, fmt.Sprintf("/api/admin/roles/%d/users", weakRole.ID)},
		{http.MethodPost, fmt.Sprintf("/api/admin/roles/%d/users", weakRole.ID)},
		{http.MethodPut, fmt.Sprintf("/api/admin/users/%d/roles", target.ID)},
	} {
		resp := fixture.request(retired.method, retired.path, "{}", true)
		if resp.Code != http.StatusNotFound {
			t.Fatalf("retired route %s %s status=%d, want 404 (body=%s)", retired.method, retired.path, resp.Code, resp.Body.String())
		}
	}
}
