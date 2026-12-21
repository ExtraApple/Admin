package gormadapter_test

import (
	"context"
	"errors"
	"testing"

	authgorm "admin/internal/authorization/adapters/gorm"
	authapp "admin/internal/authorization/application"
	authdomain "admin/internal/authorization/domain"
	identitydomain "admin/internal/identity/domain"
	platformdatabase "admin/internal/platform/database"
	"admin/testsupport/testutil"
)

func TestRepositoryPersistsAuthorizationRelationsAndScopes(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(authgorm.Models()...); err != nil {
		t.Fatalf("migrate authorization models: %v", err)
	}
	repository := authgorm.NewRepository(db)
	ctx := context.Background()

	role := authdomain.Role{Name: "Operator", Code: "operator", Status: 1, ScopeLevel: authdomain.ScopeLevelScoped}
	if err := repository.CreateRole(ctx, &role); err != nil {
		t.Fatalf("create role: %v", err)
	}
	code, err := authdomain.NewPermissionCode("operator.read")
	if err != nil {
		t.Fatalf("create permission code: %v", err)
	}
	permission := authdomain.Permission{Name: "Read", Code: code}
	if err := repository.CreatePermission(ctx, &permission); err != nil {
		t.Fatalf("create permission: %v", err)
	}
	secondCode, _ := authdomain.NewPermissionCode("operator.write")
	secondPermission := authdomain.Permission{Name: "Write", Code: secondCode}
	if err := repository.CreatePermission(ctx, &secondPermission); err != nil {
		t.Fatalf("create second permission: %v", err)
	}
	page, total, err := repository.ListPermissions(ctx, 0, 1)
	if err != nil || len(page) != 1 || total != 2 {
		t.Fatalf("permission page = %#v, total = %d, err = %v; want one of two", page, total, err)
	}
	if err := repository.ApplyBindingChanges(ctx, 7, []authdomain.RoleBinding{
		{UserID: 7, RoleID: role.ID, ScopeType: authdomain.BindingOrg, OrganizationID: 11},
		{UserID: 7, RoleID: role.ID, ScopeType: authdomain.BindingOrgTree, OrganizationID: 12},
	}, nil); err != nil {
		t.Fatalf("apply user 7 bindings: %v", err)
	}
	if err := repository.ApplyBindingChanges(ctx, 8, []authdomain.RoleBinding{
		{UserID: 8, RoleID: role.ID, ScopeType: authdomain.BindingOrg, OrganizationID: 11},
	}, nil); err != nil {
		t.Fatalf("apply user 8 bindings: %v", err)
	}
	if err := repository.ReplaceRolePermissions(ctx, role.ID, []uint{permission.ID, permission.ID}); err != nil {
		t.Fatalf("replace role permissions: %v", err)
	}

	userIDs, err := repository.UserIDsByRole(ctx, role.ID)
	if err != nil || len(userIDs) != 2 || userIDs[0] != 7 || userIDs[1] != 8 {
		t.Fatalf("deduplicated role user IDs = %#v, %v", userIDs, err)
	}
	rolesForUser7, err := repository.RolesForUser(ctx, 7)
	if err != nil || len(rolesForUser7) != 1 || rolesForUser7[0].ID != role.ID {
		t.Fatalf("deduplicated RolesForUser(7) = %#v, %v", rolesForUser7, err)
	}
	roleIDsForUser7, err := repository.RoleIDsByUser(ctx, 7)
	if err != nil || len(roleIDsForUser7) != 1 || roleIDsForUser7[0] != role.ID {
		t.Fatalf("deduplicated RoleIDsByUser(7) = %#v, %v", roleIDsForUser7, err)
	}
	permCodes, err := repository.PermissionCodesForUser(ctx, 7)
	if err != nil || len(permCodes) != 1 || permCodes[0] != "operator.read" {
		t.Fatalf("deduplicated PermissionCodesForUser(7) = %#v, %v", permCodes, err)
	}
	permissions, err := repository.PermissionsByRole(ctx, role.ID)
	if err != nil || len(permissions) != 1 || permissions[0].Code.String() != "operator.read" {
		t.Fatalf("role permissions = %#v, %v", permissions, err)
	}
	hasNonGlobal, err := repository.HasNonGlobalBinding(ctx, role.ID)
	if err != nil || !hasNonGlobal {
		t.Fatalf("HasNonGlobalBinding = %v, %v; want true", hasNonGlobal, err)
	}
	orgRefs, err := repository.OrgRefBindings(ctx, 11, false)
	if err != nil || len(orgRefs) != 2 {
		t.Fatalf("OrgRefBindings(11) = %#v, %v; want 2", orgRefs, err)
	}
	treeRefs, err := repository.OrgTreeRefBindings(ctx, []uint{11, 12}, false)
	if err != nil || len(treeRefs) != 1 || treeRefs[0].UserID != 7 || treeRefs[0].OrganizationID != 12 {
		t.Fatalf("OrgTreeRefBindings(11,12) = %#v, %v; want only org_tree on 12", treeRefs, err)
	}

	runner := platformdatabase.NewTransactionRunner(db)
	rollbackRole := authdomain.Role{Name: "Rollback", Code: "rollback", Status: 1, ScopeLevel: authdomain.ScopeLevelGlobal}
	if err := runner.Run(ctx, func(tx context.Context) error {
		if err := repository.CreateRole(tx, &rollbackRole); err != nil {
			return err
		}
		return errors.New("rollback")
	}); err == nil {
		t.Fatal("transaction rollback should return callback error")
	}
	if _, err := repository.FindRole(ctx, rollbackRole.ID); !errors.Is(err, authapp.ErrNotFound) {
		t.Fatalf("rolled back role lookup error = %v, want ErrNotFound", err)
	}
}
func TestRepositoryListsAllAssignedRoleSummariesAndReplacesOnlyOneUser(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(authgorm.Models()...); err != nil {
		t.Fatalf("migrate authorization models: %v", err)
	}
	repository := authgorm.NewRepository(db)
	ctx := context.Background()
	first := authdomain.Role{Name: "First", Code: "first", Sort: 1, Status: 1, ScopeLevel: authdomain.ScopeLevelScoped}
	second := authdomain.Role{Name: "Second", Code: "second", Sort: 2, Status: 1, ScopeLevel: authdomain.ScopeLevelScoped}
	disabled := authdomain.Role{Name: "Disabled", Code: "disabled", Sort: 3, Status: 0, ScopeLevel: authdomain.ScopeLevelScoped}
	replacement := authdomain.Role{Name: "Replacement", Code: "replacement", Sort: 4, Status: 1, ScopeLevel: authdomain.ScopeLevelScoped}
	for _, role := range []*authdomain.Role{&first, &second, &disabled, &replacement} {
		if err := repository.CreateRole(ctx, role); err != nil {
			t.Fatalf("create role %q: %v", role.Code, err)
		}
	}
	disabled.Status = 0
	if err := repository.UpdateRole(ctx, disabled); err != nil {
		t.Fatalf("disable role: %v", err)
	}
	if err := repository.ApplyBindingChanges(ctx, 7, []authdomain.RoleBinding{
		{UserID: 7, RoleID: first.ID, ScopeType: authdomain.BindingSelf},
		{UserID: 7, RoleID: second.ID, ScopeType: authdomain.BindingOrg, OrganizationID: 10},
		{UserID: 7, RoleID: disabled.ID, ScopeType: authdomain.BindingSelf},
	}, nil); err != nil {
		t.Fatalf("assign user 7 bindings: %v", err)
	}
	if err := repository.ApplyBindingChanges(ctx, 8, []authdomain.RoleBinding{
		{UserID: 8, RoleID: second.ID, ScopeType: authdomain.BindingOrg, OrganizationID: 10},
	}, nil); err != nil {
		t.Fatalf("assign user 8 bindings: %v", err)
	}

	summaries, err := repository.UserBindingSummaries(ctx, []uint{8, 7, 7})
	if err != nil {
		t.Fatalf("list binding summaries: %v", err)
	}
	want := []authapp.UserBindingSummary{
		{UserID: 7, RoleID: first.ID, RoleCode: first.Code, RoleName: first.Name, RoleStatus: first.Status, RoleScopeLevel: first.ScopeLevel, ScopeType: authdomain.BindingSelf},
		{UserID: 7, RoleID: second.ID, RoleCode: second.Code, RoleName: second.Name, RoleStatus: second.Status, RoleScopeLevel: second.ScopeLevel, ScopeType: authdomain.BindingOrg, OrganizationID: 10},
		{UserID: 7, RoleID: disabled.ID, RoleCode: disabled.Code, RoleName: disabled.Name, RoleStatus: disabled.Status, RoleScopeLevel: disabled.ScopeLevel, ScopeType: authdomain.BindingSelf},
		{UserID: 8, RoleID: second.ID, RoleCode: second.Code, RoleName: second.Name, RoleStatus: second.Status, RoleScopeLevel: second.ScopeLevel, ScopeType: authdomain.BindingOrg, OrganizationID: 10},
	}
	if len(summaries) != len(want) {
		t.Fatalf("binding summaries = %#v; want %d rows including disabled assignments", summaries, len(want))
	}
	for index := range want {
		if summaries[index] != want[index] {
			t.Fatalf("binding summary[%d] = %#v; want %#v", index, summaries[index], want[index])
		}
	}

	if err := repository.ApplyBindingChanges(ctx, 7,
		[]authdomain.RoleBinding{{UserID: 7, RoleID: replacement.ID, ScopeType: authdomain.BindingSelf}},
		[]authdomain.RoleBinding{
			{UserID: 7, RoleID: first.ID, ScopeType: authdomain.BindingSelf},
			{UserID: 7, RoleID: second.ID, ScopeType: authdomain.BindingOrg, OrganizationID: 10},
			{UserID: 7, RoleID: disabled.ID, ScopeType: authdomain.BindingSelf},
		},
	); err != nil {
		t.Fatalf("replace user 7 bindings: %v", err)
	}
	firstUserRoles, err := repository.RoleIDsByUser(ctx, 7)
	if err != nil || len(firstUserRoles) != 1 || firstUserRoles[0] != replacement.ID {
		t.Fatalf("user 7 role IDs = %#v, %v; want replacement only", firstUserRoles, err)
	}
	secondUserRoles, err := repository.RoleIDsByUser(ctx, 8)
	if err != nil || len(secondUserRoles) != 1 || secondUserRoles[0] != second.ID {
		t.Fatalf("user 8 role IDs = %#v, %v; want second role unchanged", secondUserRoles, err)
	}
}

func TestRepositoryListsRolePagesInSortAndIDOrder(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(authgorm.Models()...); err != nil {
		t.Fatalf("migrate authorization models: %v", err)
	}
	repository := authgorm.NewRepository(db)
	ctx := context.Background()
	roles := []authdomain.Role{
		{Name: "Last", Code: "last", Sort: 30, Status: 1, ScopeLevel: authdomain.ScopeLevelScoped},
		{Name: "First tie", Code: "first-tie", Sort: 10, Status: 1, ScopeLevel: authdomain.ScopeLevelScoped},
		{Name: "Second tie", Code: "second-tie", Sort: 10, Status: 1, ScopeLevel: authdomain.ScopeLevelScoped},
		{Name: "Middle", Code: "middle", Sort: 20, Status: 1, ScopeLevel: authdomain.ScopeLevelScoped},
		{Name: "Third tie", Code: "third-tie", Sort: 10, Status: 1, ScopeLevel: authdomain.ScopeLevelScoped},
	}
	for index := range roles {
		if err := repository.CreateRole(ctx, &roles[index]); err != nil {
			t.Fatalf("create role %q: %v", roles[index].Code, err)
		}
	}
	for _, test := range []struct {
		name   string
		offset int
		want   []uint
	}{
		{name: "first page", offset: 0, want: []uint{roles[1].ID, roles[2].ID}},
		{name: "second page across tied sort", offset: 2, want: []uint{roles[4].ID, roles[3].ID}},
		{name: "partial last page", offset: 4, want: []uint{roles[0].ID}},
		{name: "exact end", offset: 5, want: []uint{}},
		{name: "beyond end", offset: 6, want: []uint{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			page, total, err := repository.ListRoles(ctx, test.offset, 2)
			if err != nil {
				t.Fatalf("list role page: %v", err)
			}
			if total != 5 || len(page) != len(test.want) {
				t.Fatalf("role page = %#v, total = %d; want IDs %v and total 5", page, total, test.want)
			}
			for index, wantID := range test.want {
				if page[index].ID != wantID {
					t.Fatalf("role page[%d].ID = %d; want %d (sequence %v)", index, page[index].ID, wantID, test.want)
				}
			}
		})
	}
}

func TestRepositoryListsPermissionPagesInSortAndIDOrder(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(authgorm.Models()...); err != nil {
		t.Fatalf("migrate authorization models: %v", err)
	}
	repository := authgorm.NewRepository(db)
	ctx := context.Background()
	permissions := make([]authdomain.Permission, 0, 5)
	for _, fixture := range []struct {
		code string
		sort int
	}{
		{code: "page.last", sort: 30},
		{code: "page.first-tie", sort: 10},
		{code: "page.second-tie", sort: 10},
		{code: "page.middle", sort: 20},
		{code: "page.third-tie", sort: 10},
	} {
		code, err := authdomain.NewPermissionCode(fixture.code)
		if err != nil {
			t.Fatalf("create permission code: %v", err)
		}
		permission := authdomain.Permission{Name: fixture.code, Code: code, Sort: fixture.sort}
		if err := repository.CreatePermission(ctx, &permission); err != nil {
			t.Fatalf("create permission %q: %v", fixture.code, err)
		}
		permissions = append(permissions, permission)
	}
	for _, test := range []struct {
		name   string
		offset int
		want   []uint
	}{
		{name: "first page", offset: 0, want: []uint{permissions[1].ID, permissions[2].ID}},
		{name: "second page across tied sort", offset: 2, want: []uint{permissions[4].ID, permissions[3].ID}},
		{name: "partial last page", offset: 4, want: []uint{permissions[0].ID}},
		{name: "exact end", offset: 5, want: []uint{}},
		{name: "beyond end", offset: 6, want: []uint{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			page, total, err := repository.ListPermissions(ctx, test.offset, 2)
			if err != nil {
				t.Fatalf("list permission page: %v", err)
			}
			if total != 5 || len(page) != len(test.want) {
				t.Fatalf("permission page = %#v, total = %d; want IDs %v and total 5", page, total, test.want)
			}
			for index, wantID := range test.want {
				if page[index].ID != wantID {
					t.Fatalf("permission page[%d].ID = %d; want %d (sequence %v)", index, page[index].ID, wantID, test.want)
				}
			}
		})
	}
}

func TestRepositoryListsAssignedPermissionsInSortAndIDOrder(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(authgorm.Models()...); err != nil {
		t.Fatalf("migrate authorization models: %v", err)
	}
	repository := authgorm.NewRepository(db)
	ctx := context.Background()
	role := authdomain.Role{Name: "Ordered", Code: "ordered", Status: 1, ScopeLevel: authdomain.ScopeLevelScoped}
	emptyRole := authdomain.Role{Name: "Empty", Code: "empty", Status: 1, ScopeLevel: authdomain.ScopeLevelScoped}
	for _, fixture := range []*authdomain.Role{&role, &emptyRole} {
		if err := repository.CreateRole(ctx, fixture); err != nil {
			t.Fatalf("create role %q: %v", fixture.Code, err)
		}
	}
	permissions := make([]authdomain.Permission, 0, 5)
	for _, fixture := range []struct {
		code string
		sort int
	}{
		{code: "assigned.last", sort: 30},
		{code: "assigned.first-tie", sort: 10},
		{code: "assigned.middle", sort: 20},
		{code: "assigned.second-tie", sort: 10},
		{code: "unrelated.permission", sort: 5},
	} {
		code, err := authdomain.NewPermissionCode(fixture.code)
		if err != nil {
			t.Fatalf("create permission code: %v", err)
		}
		permission := authdomain.Permission{Name: fixture.code, Code: code, Sort: fixture.sort}
		if err := repository.CreatePermission(ctx, &permission); err != nil {
			t.Fatalf("create permission %q: %v", fixture.code, err)
		}
		permissions = append(permissions, permission)
	}
	if err := repository.ReplaceRolePermissions(ctx, role.ID, []uint{permissions[0].ID, permissions[3].ID, permissions[2].ID, permissions[1].ID}); err != nil {
		t.Fatalf("assign permissions in non-sort order: %v", err)
	}
	if err := repository.ReplaceRolePermissions(ctx, emptyRole.ID, []uint{permissions[4].ID}); err != nil {
		t.Fatalf("assign unrelated permission to another role: %v", err)
	}
	assigned, err := repository.PermissionsByRole(ctx, role.ID)
	if err != nil {
		t.Fatalf("list assigned permissions: %v", err)
	}
	want := []uint{permissions[1].ID, permissions[3].ID, permissions[2].ID, permissions[0].ID}
	if len(assigned) != len(want) {
		t.Fatalf("assigned permissions = %#v; want IDs %v", assigned, want)
	}
	for index, wantID := range want {
		if assigned[index].ID != wantID {
			t.Fatalf("assigned permission[%d].ID = %d; want %d (sequence %v)", index, assigned[index].ID, wantID, want)
		}
	}
	if err := repository.ReplaceRolePermissions(ctx, emptyRole.ID, nil); err != nil {
		t.Fatalf("clear other role permissions: %v", err)
	}
	empty, err := repository.PermissionsByRole(ctx, emptyRole.ID)
	if err != nil || len(empty) != 0 {
		t.Fatalf("unassigned role permissions = %#v, err = %v; want empty list", empty, err)
	}
}

type noUsers struct{}

func (noUsers) ListUsersByIDs(context.Context, []uint) ([]identitydomain.DirectoryUser, error) {
	return []identitydomain.DirectoryUser{}, nil
}
