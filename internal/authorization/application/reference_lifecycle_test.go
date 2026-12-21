package application_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	authgorm "admin/internal/authorization/adapters/gorm"
	"admin/internal/authorization/application"
	"admin/internal/authorization/domain"
	identitydomain "admin/internal/identity/domain"
	"admin/internal/navigation"
	"admin/internal/organization"
)

type failingLifecycleVersions struct {
	application.AccessVersionStore
	failUser uint
}

func (versions failingLifecycleVersions) EnsureAndIncrement(ctx context.Context, userID uint) (int, error) {
	version, err := versions.AccessVersionStore.EnsureAndIncrement(ctx, userID)
	if err == nil && userID == versions.failUser {
		return 0, errors.New("injected second user version failure")
	}
	return version, err
}

func lifecycleService(fixture authorizationFixture, transactions application.TransactionRunner, versions application.AccessVersionStore, facts application.UserManagementReader) *application.Service {
	return application.NewService(fixture.repository, transactions, organizationScopeReaderForTest(fixture), fixture.users, versions, nil, nil, facts, fixture.roleMenus)
}

func TestRoleDeletionAtomicallyClearsAllMappingsAndPreservesSharedResources(t *testing.T) {
	for _, failVersion := range []bool{false, true} {
		name := "commit"
		if failVersion {
			name = "second version failure"
		}
		t.Run(name, func(t *testing.T) {
			fixture := newAuthorizationFixture(t)
			ctx := context.Background()
			role := createAssignmentRole(t, fixture, "ordinary", 0, domain.ScopeLevelScoped)
			unit := organization.Unit{Name: "Scope", Code: "scope", Status: 1}
			if err := fixture.organizations.CreateUnit(ctx, &unit); err != nil {
				t.Fatal(err)
			}
			code, _ := domain.NewPermissionCode("shared.read")
			permission := domain.Permission{Name: "Shared", Code: code}
			if err := fixture.repository.CreatePermission(ctx, &permission); err != nil {
				t.Fatal(err)
			}
			menu := navigation.Menu{Name: "Shared", Type: 3, Status: 1}
			if err := fixture.roleMenus.CreateMenu(ctx, &menu); err != nil {
				t.Fatal(err)
			}
			for _, id := range []uint{20, 21} {
				fixture.users[id] = identitydomain.DirectoryUser{ID: id}
				if _, err := fixture.versions.Ensure(ctx, id); err != nil {
					t.Fatal(err)
				}
				if err := addFixtureBinding(ctx, fixture.repository, id, role.ID, domain.BindingOrg, unit.ID); err != nil {
					t.Fatal(err)
				}
			}
			if err := fixture.repository.ReplaceRolePermissions(ctx, role.ID, []uint{permission.ID}); err != nil {
				t.Fatal(err)
			}
			if err := fixture.roleMenus.ReplaceRoleMenus(ctx, role.ID, []uint{menu.ID}); err != nil {
				t.Fatal(err)
			}
			var versions application.AccessVersionStore = fixture.versions
			if failVersion {
				versions = failingLifecycleVersions{AccessVersionStore: versions, failUser: 21}
			}
			err := lifecycleService(fixture, fixture.transactions, versions, fixture.users).DeleteRole(ctx, role.ID)
			if (err != nil) != failVersion {
				t.Fatalf("DeleteRole error = %v, failure requested %v", err, failVersion)
			}
			_, err = fixture.repository.FindRole(ctx, role.ID)
			if failVersion && err != nil || !failVersion && !errors.Is(err, application.ErrNotFound) {
				t.Fatalf("role after deletion = %v", err)
			}
			for _, model := range []any{&authgorm.UserRoleBinding{}, &authgorm.RolePermission{}, &navigation.RoleMenuModel{}} {
				var count int64
				if err := fixture.db.Model(model).Where("role_id = ?", role.ID).Count(&count).Error; err != nil {
					t.Fatal(err)
				}
				want := int64(0)
				if failVersion {
					want = 1
					if _, ok := model.(*authgorm.UserRoleBinding); ok {
						want = 2
					}
				}
				if count != want {
					t.Fatalf("%T relation count = %d, want %d", model, count, want)
				}
			}
			if _, err := fixture.roleMenus.FindMenu(ctx, menu.ID); err != nil {
				t.Fatalf("shared menu lost: %v", err)
			}
			if _, err := fixture.repository.FindPermission(ctx, permission.ID); err != nil {
				t.Fatalf("shared permission lost: %v", err)
			}
			for _, id := range []uint{20, 21} {
				want := 2
				if failVersion {
					want = 1
				}
				if version, err := fixture.versions.Current(ctx, id); err != nil || version != want {
					t.Fatalf("user %d version = %d, %v; want %d", id, version, err, want)
				}
			}
		})
	}
}

func TestRoleBindingThenDeletionIncludesNewMemberAndReverseOrderRejects(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()
	admin := createAssignmentRole(t, fixture, "admin", 1, domain.ScopeLevelGlobal)
	role := createAssignmentRole(t, fixture, "ordinary", 0, domain.ScopeLevelScoped)
	if err := addFixtureBinding(ctx, fixture.repository, 10, admin.ID, domain.BindingGlobal, 0); err != nil {
		t.Fatal(err)
	}
	fixture.users[10] = identitydomain.DirectoryUser{ID: 10}
	fixture.users[20] = identitydomain.DirectoryUser{ID: 20}
	if _, err := fixture.versions.Ensure(ctx, 20); err != nil {
		t.Fatal(err)
	}
	transactions := revokingScopeTransaction{base: fixture.transactions, revoke: func(ctx context.Context) error {
		_, err := fixture.service.SetUserRoleBindings(ctx, 10, 20, application.SetBindingsRequest{
			Bindings:              []application.BindingInput{{RoleID: role.ID, ScopeType: "self"}},
			ExpectedAccessVersion: 1,
		})
		return err
	}}
	if err := lifecycleService(fixture, transactions, fixture.versions, fixture.users).DeleteRole(ctx, role.ID); err != nil {
		t.Fatal(err)
	}
	if version, err := fixture.versions.Current(ctx, 20); err != nil || version != 3 {
		t.Fatalf("new member deletion version = %d, %v; want 3", version, err)
	}
	if _, err := fixture.service.SetUserRoleBindings(ctx, 10, 20, application.SetBindingsRequest{
		Bindings:              []application.BindingInput{{RoleID: role.ID, ScopeType: "self"}},
		ExpectedAccessVersion: 3,
	}); err == nil {
		t.Fatal("per-user binding recreated a deleted role reference")
	}
	if ids, err := fixture.repository.RoleIDsByUser(ctx, 20); err != nil || len(ids) != 0 {
		t.Fatalf("failed binding left references = %v, %v", ids, err)
	}
	if version, err := fixture.versions.Current(ctx, 20); err != nil || version != 3 {
		t.Fatalf("rejected binding version = %d, %v", version, err)
	}
}

func TestDeletedPermissionCannotBeBoundAndDeletionInvalidatesCurrentDependents(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()
	role := createAssignmentRole(t, fixture, "ordinary", 0, domain.ScopeLevelScoped)
	code, _ := domain.NewPermissionCode("ordinary.read")
	permission := domain.Permission{Name: "Read", Code: code}
	if err := fixture.repository.CreatePermission(ctx, &permission); err != nil {
		t.Fatal(err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 20, role.ID, domain.BindingSelf, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.versions.Ensure(ctx, 20); err != nil {
		t.Fatal(err)
	}
	transactions := revokingScopeTransaction{base: fixture.transactions, revoke: func(ctx context.Context) error {
		return fixture.service.AssignPermissionsToRole(ctx, role.ID, []uint{permission.ID})
	}}
	if err := lifecycleService(fixture, transactions, fixture.versions, fixture.users).DeletePermission(ctx, permission.ID); err != nil {
		t.Fatal(err)
	}
	if version, err := fixture.versions.Current(ctx, 20); err != nil || version != 3 {
		t.Fatalf("permission dependent version = %d, %v", version, err)
	}
	if err := fixture.service.AssignPermissionsToRole(ctx, role.ID, []uint{permission.ID}); err == nil {
		t.Fatal("assignment recreated deleted permission reference")
	}
	if permissions, err := fixture.service.RolePermissions(ctx, role.ID); err != nil || len(permissions) != 0 {
		t.Fatalf("failed binding left permissions = %v, %v", permissions, err)
	}
	if version, err := fixture.versions.Current(ctx, 20); err != nil || version != 3 {
		t.Fatalf("rejected permission binding version = %d, %v", version, err)
	}
	if ids, err := fixture.repository.UserIDsByRole(ctx, role.ID); err != nil || !reflect.DeepEqual(ids, []uint{20}) {
		t.Fatalf("role bindings after permission delete = %v, %v", ids, err)
	}
}
