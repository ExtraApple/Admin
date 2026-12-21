package application_test

import (
	"context"
	"testing"

	authgorm "admin/internal/authorization/adapters/gorm"
	"admin/internal/authorization/application"
	"admin/internal/authorization/domain"
	identitydomain "admin/internal/identity/domain"
	"admin/internal/organization"
)

func TestOrgRefGuardCountsOnlyExistingOrgAndOrgTreeBindings(t *testing.T) {
	for _, test := range []struct {
		name      string
		scopeType domain.BindingScope
		orgID     uint
		status    int
		deleted   bool
		want      bool
	}{
		{name: "active org binding", scopeType: domain.BindingOrg, orgID: 99, status: 1, want: true},
		{name: "active org_tree binding", scopeType: domain.BindingOrgTree, orgID: 99, status: 1, want: true},
		{name: "disabled role org binding still blocks", scopeType: domain.BindingOrg, orgID: 99, status: 0, want: true},
		{name: "deleted role residual does not block", scopeType: domain.BindingOrg, orgID: 99, status: 1, deleted: true, want: false},
		{name: "global binding does not block", scopeType: domain.BindingGlobal, orgID: 0, status: 1, want: false},
		{name: "self binding does not block", scopeType: domain.BindingSelf, orgID: 0, status: 1, want: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newAuthorizationFixture(t)
			ctx := context.Background()
			role := createAssignmentRole(t, fixture, "ordinary", test.status, domain.ScopeLevelScoped)
			fixture.users[1] = identitydomain.DirectoryUser{ID: 1}
			if err := addFixtureBinding(ctx, fixture.repository, 20, role.ID, test.scopeType, test.orgID); err != nil {
				t.Fatal(err)
			}
			if test.deleted {
				if err := fixture.db.Delete(&authgorm.Role{}, role.ID).Error; err != nil {
					t.Fatal(err)
				}
			}
			referenced, err := fixture.service.LockOrgRefs(ctx, 1, 99, nil)
			if err != nil || referenced != test.want {
				t.Fatalf("LockOrgRefs = %v, %v; want %v", referenced, err, test.want)
			}
		})
	}
}

func TestUpdateRoleScopedToGlobalRejectsNonGlobalBindingsAndAllowsGlobalOnly(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()
	unit := organization.Unit{Name: "East", Code: "east", Status: 1}
	if err := fixture.organizations.CreateUnit(ctx, &unit); err != nil {
		t.Fatal(err)
	}
	role := createAssignmentRole(t, fixture, "regional", 1, domain.ScopeLevelScoped)
	if err := addFixtureBinding(ctx, fixture.repository, 20, role.ID, domain.BindingOrg, unit.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.versions.Ensure(ctx, 20); err != nil {
		t.Fatal(err)
	}
	globalLevel := string(domain.ScopeLevelGlobal)
	if _, err := fixture.service.UpdateRole(ctx, role.ID, application.UpdateRoleRequest{ScopeLevel: &globalLevel}); err == nil {
		t.Fatal("scoped -> global succeeded despite existing org binding")
	} else if code, _ := application.CodeOf(err); code != application.CodeConflict {
		t.Fatalf("scoped -> global conflict code = %q, want %q", code, application.CodeConflict)
	}
	// Replace with global binding -> now scoped -> global succeeds and increments version.
	if err := setFixtureUserBindings(ctx, fixture.repository, 20, []domain.RoleBinding{
		{UserID: 20, RoleID: role.ID, ScopeType: domain.BindingGlobal},
	}); err != nil {
		t.Fatal(err)
	}
	updated, err := fixture.service.UpdateRole(ctx, role.ID, application.UpdateRoleRequest{ScopeLevel: &globalLevel})
	if err != nil || updated.ScopeLevel != domain.ScopeLevelGlobal {
		t.Fatalf("scoped -> global with global binding = %#v, %v", updated, err)
	}
	if version, err := fixture.versions.Current(ctx, 20); err != nil || version != 2 {
		t.Fatalf("version after scope_level change = %d, %v; want 2", version, err)
	}
}
