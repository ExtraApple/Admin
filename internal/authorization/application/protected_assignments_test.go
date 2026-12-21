package application_test

import (
	"context"
	"reflect"
	"testing"

	"admin/internal/authorization/application"
	"admin/internal/authorization/domain"
	identitydomain "admin/internal/identity/domain"
)

type managementFacts map[uint]application.ManagedUserFact

func (facts managementFacts) ManagementUsersByIDs(_ context.Context, ids []uint) ([]application.ManagedUserFact, error) {
	result := make([]application.ManagedUserFact, 0, len(ids))
	for _, id := range ids {
		if fact, ok := facts[id]; ok {
			result = append(result, fact)
		}
	}
	return result, nil
}

func managementService(fixture authorizationFixture, facts managementFacts) *application.Service {
	return application.NewService(fixture.repository, fixture.transactions, organizationScopeReaderForTest(fixture), fixture.users, fixture.versions, nil, nil, facts, fixture.roleMenus)
}

func createAssignmentRole(t *testing.T, fixture authorizationFixture, code string, status int, level domain.ScopeLevel) domain.Role {
	t.Helper()
	role := domain.Role{Name: code, Code: code, Status: status, ScopeLevel: level}
	if err := fixture.repository.CreateRole(context.Background(), &role); err != nil {
		t.Fatal(err)
	}
	if status == 0 {
		if err := fixture.repository.UpdateRole(context.Background(), role); err != nil {
			t.Fatal(err)
		}
	}
	return role
}

func TestRolePermissionAssignmentGuardsProtectedAndInvalidInputs(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()
	ordinary := createAssignmentRole(t, fixture, "ordinary", 0, domain.ScopeLevelScoped)
	admin := createAssignmentRole(t, fixture, "admin", 0, domain.ScopeLevelGlobal)
	code, _ := domain.NewPermissionCode("ordinary.read")
	permission := domain.Permission{Name: "Read", Code: code}
	if err := fixture.repository.CreatePermission(ctx, &permission); err != nil {
		t.Fatal(err)
	}
	for _, roleID := range []uint{ordinary.ID, admin.ID} {
		if err := fixture.repository.ReplaceRolePermissions(ctx, roleID, []uint{permission.ID}); err != nil {
			t.Fatal(err)
		}
	}
	if err := addFixtureBinding(ctx, fixture.repository, 10, ordinary.ID, domain.BindingSelf, 0); err != nil {
		t.Fatal(err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 20, ordinary.ID, domain.BindingSelf, 0); err != nil {
		t.Fatal(err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 20, admin.ID, domain.BindingGlobal, 0); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uint{10, 20} {
		fixture.users[id] = identitydomain.DirectoryUser{ID: id}
		if _, err := fixture.versions.Ensure(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct {
		name   string
		roleID uint
		ids    []uint
		want   application.ErrorCode
	}{
		{"raw zero", ordinary.ID, []uint{permission.ID, 0}, application.CodeValidationInvalid},
		{"missing permission", ordinary.ID, []uint{permission.ID, 999}, application.CodeValidationInvalid},
		{"admin unchanged", admin.ID, []uint{permission.ID}, application.CodeConflict},
		{"admin clear", admin.ID, nil, application.CodeConflict},
	} {
		t.Run(test.name, func(t *testing.T) {
			before, err := fixture.repository.PermissionsByRole(ctx, test.roleID)
			if err != nil {
				t.Fatal(err)
			}
			err = fixture.service.AssignPermissionsToRole(ctx, test.roleID, test.ids)
			if code, ok := application.CodeOf(err); !ok || code != test.want {
				t.Fatalf("error = %v, want %s", err, test.want)
			}
			after, err := fixture.repository.PermissionsByRole(ctx, test.roleID)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatalf("permissions changed: %v -> %v, %v", before, after, err)
			}
			for _, id := range []uint{10, 20} {
				if version, err := fixture.versions.Current(ctx, id); err != nil || version != 1 {
					t.Fatalf("version %d = %d, %v", id, version, err)
				}
			}
		})
	}
	if err := fixture.service.AssignPermissionsToRole(ctx, ordinary.ID, []uint{permission.ID, permission.ID}); err != nil {
		t.Fatal(err)
	}
	permissions, err := fixture.repository.PermissionsByRole(ctx, ordinary.ID)
	if err != nil || len(permissions) != 1 || permissions[0].ID != permission.ID {
		t.Fatalf("deduplicated permissions = %v, %v", permissions, err)
	}
	for _, id := range []uint{10, 20} {
		if version, err := fixture.versions.Current(ctx, id); err != nil || version != 1 {
			t.Fatalf("version %d = %d, %v", id, version, err)
		}
	}
	snapshot, err := fixture.service.Snapshot(ctx, domain.Principal{UserID: 10})
	if err != nil || len(snapshot.Roles) != 0 || len(snapshot.Permissions) != 0 {
		t.Fatalf("disabled configuration authorized runtime: %#v, %v", snapshot, err)
	}
	if err := fixture.service.AssignPermissionsToRole(ctx, ordinary.ID, nil); err != nil {
		t.Fatal(err)
	}
	permissions, err = fixture.repository.PermissionsByRole(ctx, ordinary.ID)
	if err != nil || len(permissions) != 0 {
		t.Fatalf("clear permissions = %v, %v", permissions, err)
	}
	for _, id := range []uint{10, 20} {
		if version, err := fixture.versions.Current(ctx, id); err != nil || version != 2 {
			t.Fatalf("clear version %d = %d, %v", id, version, err)
		}
	}
}
