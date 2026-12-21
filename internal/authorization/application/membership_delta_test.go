package application_test

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	authgorm "admin/internal/authorization/adapters/gorm"
	"admin/internal/authorization/application"
	"admin/internal/authorization/domain"
	identitydomain "admin/internal/identity/domain"
	"admin/internal/organization"
)

func bindingRows(t *testing.T, fixture authorizationFixture) []authgorm.UserRoleBinding {
	t.Helper()
	var rows []authgorm.UserRoleBinding
	if err := fixture.db.Order("user_id asc, role_id asc, scope_type asc, organization_id asc").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

func membershipVersionRows(t *testing.T, fixture authorizationFixture) []authgorm.UserAccessVersion {
	t.Helper()
	var rows []authgorm.UserAccessVersion
	if err := fixture.db.Order("user_id asc").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

func rejectRetainedBindingWrites(t *testing.T, fixture authorizationFixture, userID, roleID uint, scopeType string, orgID uint) {
	t.Helper()
	for _, operation := range []struct{ event, row string }{{"DELETE", "OLD"}, {"UPDATE", "OLD"}, {"INSERT", "NEW"}} {
		statement := fmt.Sprintf(
			"CREATE TRIGGER preserve_binding_%s_%d_%d_%s_%d BEFORE %s ON user_role_bindings WHEN %s.user_id = %d AND %s.role_id = %d AND %s.scope_type = '%s' AND %s.organization_id = %d BEGIN SELECT RAISE(ABORT, 'retained binding must survive'); END",
			operation.event, userID, roleID, scopeType, orgID, operation.event,
			operation.row, userID, operation.row, roleID, operation.row, scopeType, operation.row, orgID,
		)
		if err := fixture.db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func rejectMembershipVersionWrites(t *testing.T, fixture authorizationFixture) {
	t.Helper()
	for _, event := range []string{"INSERT", "UPDATE", "DELETE"} {
		statement := fmt.Sprintf("CREATE TRIGGER preserve_versions_%s BEFORE %s ON user_access_versions BEGIN SELECT RAISE(ABORT, 'no-op must preserve versions'); END", event, event)
		if err := fixture.db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func bindingFixture(t *testing.T) (authorizationFixture, domain.Role, domain.Role, organization.Unit) {
	t.Helper()
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()
	admin := createAssignmentRole(t, fixture, "admin", 1, domain.ScopeLevelGlobal)
	roleA := createAssignmentRole(t, fixture, "role-a", 1, domain.ScopeLevelScoped)
	roleB := createAssignmentRole(t, fixture, "role-b", 1, domain.ScopeLevelScoped)
	unit := organization.Unit{Name: "East", Code: "east", Status: 1}
	if err := fixture.organizations.CreateUnit(ctx, &unit); err != nil {
		t.Fatal(err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 10, admin.ID, domain.BindingGlobal, 0); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uint{10, 20, 30} {
		fixture.users[id] = identitydomain.DirectoryUser{ID: id}
	}
	return fixture, roleA, roleB, unit
}

func TestUserRoleBindingsDeltaPreservesRetainedRowsAndAdvancesVersionOnce(t *testing.T) {
	fixture, roleA, roleB, unit := bindingFixture(t)
	ctx := context.Background()
	if err := addFixtureBinding(ctx, fixture.repository, 20, roleA.ID, domain.BindingOrg, unit.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.versions.Ensure(ctx, 20); err != nil {
		t.Fatal(err)
	}
	rejectRetainedBindingWrites(t, fixture, 20, roleA.ID, "org", unit.ID)

	version, err := fixture.service.SetUserRoleBindings(ctx, 10, 20, application.SetBindingsRequest{
		Bindings: []application.BindingInput{
			{RoleID: roleA.ID, ScopeType: "org", OrganizationID: unit.ID},
			{RoleID: roleA.ID, ScopeType: "org", OrganizationID: unit.ID}, // duplicate deduplicated
			{RoleID: roleB.ID, ScopeType: "self", OrganizationID: 0},
		},
		ExpectedAccessVersion: 1,
	})
	if err != nil || version != 2 {
		t.Fatalf("delta SetUserRoleBindings = %d, %v; want 2", version, err)
	}
	got, err := fixture.repository.RawUserBindings(ctx, []uint{20})
	if err != nil || len(got) != 2 {
		t.Fatalf("user 20 bindings = %#v, %v", got, err)
	}
}

func TestUserRoleBindingNoopInitializesMissingVersionAtOneAndPreservesIt(t *testing.T) {
	for _, populated := range []bool{false, true} {
		t.Run(fmt.Sprintf("populated=%t", populated), func(t *testing.T) {
			fixture, roleA, _, unit := bindingFixture(t)
			ctx := context.Background()
			inputs := []application.BindingInput{}
			if populated {
				if err := addFixtureBinding(ctx, fixture.repository, 20, roleA.ID, domain.BindingOrg, unit.ID); err != nil {
					t.Fatal(err)
				}
				inputs = []application.BindingInput{
					{RoleID: roleA.ID, ScopeType: "org", OrganizationID: unit.ID},
					{RoleID: roleA.ID, ScopeType: "org", OrganizationID: unit.ID},
				}
			}
			beforeRows := bindingRows(t, fixture)
			if populated {
				rejectRetainedBindingWrites(t, fixture, 20, roleA.ID, "org", unit.ID)
			}
			version, err := fixture.service.SetUserRoleBindings(ctx, 10, 20, application.SetBindingsRequest{Bindings: inputs, ExpectedAccessVersion: 1})
			if err != nil || version != 1 {
				t.Fatalf("initial equal target = %d, %v", version, err)
			}
			versions := membershipVersionRows(t, fixture)
			if len(versions) != 1 || versions[0].UserID != 20 || versions[0].Version != 1 {
				t.Fatalf("initialization must persist only target at one: %v", versions)
			}
			rejectMembershipVersionWrites(t, fixture)
			version, err = fixture.service.SetUserRoleBindings(ctx, 10, 20, application.SetBindingsRequest{Bindings: inputs, ExpectedAccessVersion: 1})
			if err != nil || version != 1 {
				t.Fatalf("second equal target = %d, %v", version, err)
			}
			if after := membershipVersionRows(t, fixture); !reflect.DeepEqual(after, versions) {
				t.Fatalf("equal target changed version row: %v -> %v", versions, after)
			}
			if after := bindingRows(t, fixture); !reflect.DeepEqual(after, beforeRows) {
				t.Fatalf("equal target rebuilt bindings: %v -> %v", beforeRows, after)
			}
		})
	}
}

func TestRejectedUserRoleBindingNoopCandidatesRollbackMissingVersionInit(t *testing.T) {
	for _, reason := range []string{"stale", "zero role", "missing role", "deleted role", "missing user", "deleted user", "protected user", "protected role", "outside scope"} {
		t.Run(reason, func(t *testing.T) {
			fixture, roleA, _, unit := bindingFixture(t)
			ctx := context.Background()
			if err := addFixtureBinding(ctx, fixture.repository, 20, roleA.ID, domain.BindingOrg, unit.ID); err != nil {
				t.Fatal(err)
			}
			request := application.SetBindingsRequest{
				Bindings:              []application.BindingInput{{RoleID: roleA.ID, ScopeType: "org", OrganizationID: unit.ID}},
				ExpectedAccessVersion: 1,
			}
			want := application.CodeValidationInvalid
			facts := managementFacts{10: {ID: 10}, 20: {ID: 20}, 30: {ID: 30}}
			switch reason {
			case "stale":
				request.ExpectedAccessVersion, want = 2, application.CodeConflict
			case "zero role":
				request.Bindings = append(request.Bindings, application.BindingInput{RoleID: 0, ScopeType: "self"})
			case "missing role":
				request.Bindings = append(request.Bindings, application.BindingInput{RoleID: 999999, ScopeType: "self"})
			case "deleted role":
				if err := fixture.db.Delete(&authgorm.Role{}, roleA.ID).Error; err != nil {
					t.Fatal(err)
				}
			case "missing user":
				delete(facts, 20)
				want = application.CodeInvalidUser
			case "deleted user":
				facts[20], want = application.ManagedUserFact{ID: 20, Deleted: true}, application.CodeInvalidUser
			case "protected user":
				adminIDs, _ := fixture.repository.RoleIDsByUser(ctx, 10)
				if err := addFixtureBinding(ctx, fixture.repository, 20, adminIDs[0], domain.BindingGlobal, 0); err != nil {
					t.Fatal(err)
				}
				want = application.CodeConflict
			case "protected role":
				adminIDs, _ := fixture.repository.RoleIDsByUser(ctx, 10)
				request.Bindings = append(request.Bindings, application.BindingInput{RoleID: adminIDs[0], ScopeType: "global"})
				want = application.CodeConflict
			case "outside scope":
				// Replace operator 10's admin binding with a scoped manager on another org.
				other := organization.Unit{Name: "North", Code: "north", Status: 1}
				if err := fixture.organizations.CreateUnit(ctx, &other); err != nil {
					t.Fatal(err)
				}
				mgr := createAssignmentRole(t, fixture, "mgr", 1, domain.ScopeLevelScoped)
				grantFixtureRolePermissions(t, fixture, mgr.ID, application.PermUserRoleBindingsPut)
				if err := setFixtureUserBindings(ctx, fixture.repository, 10, []domain.RoleBinding{
					{UserID: 10, RoleID: mgr.ID, ScopeType: domain.BindingOrg, OrganizationID: other.ID},
				}); err != nil {
					t.Fatal(err)
				}
				want = application.CodePermissionDenied
			}
			beforeRows, beforeVersions := bindingRows(t, fixture), membershipVersionRows(t, fixture)
			_, err := managementService(fixture, facts).SetUserRoleBindings(ctx, 10, 20, request)
			if code, ok := application.CodeOf(err); !ok || code != want {
				t.Fatalf("rejected candidate error = %v; want %s", err, want)
			}
			if rows := bindingRows(t, fixture); !reflect.DeepEqual(rows, beforeRows) {
				t.Fatalf("rejection changed bindings: %v -> %v", beforeRows, rows)
			}
			if versions := membershipVersionRows(t, fixture); !reflect.DeepEqual(versions, beforeVersions) {
				t.Fatalf("rejection retained version init: %v -> %v", beforeVersions, versions)
			}
		})
	}
}
