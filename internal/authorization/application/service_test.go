package application_test

import (
	"context"
	"sort"
	"testing"

	authgorm "admin/internal/authorization/adapters/gorm"
	"admin/internal/authorization/application"
	"admin/internal/authorization/domain"
	identitydomain "admin/internal/identity/domain"
	"admin/internal/navigation"
	"admin/internal/organization"
	platformdatabase "admin/internal/platform/database"
	"admin/testsupport/testutil"

	"gorm.io/gorm"
)

type fixtureUserDirectory map[uint]identitydomain.DirectoryUser

func (directory fixtureUserDirectory) ListUsersByIDs(_ context.Context, userIDs []uint) ([]identitydomain.DirectoryUser, error) {
	users := make([]identitydomain.DirectoryUser, 0, len(userIDs))
	for _, userID := range userIDs {
		if user, ok := directory[userID]; ok {
			users = append(users, user)
		}
	}
	return users, nil
}

func (directory fixtureUserDirectory) ListUserIDs(context.Context) ([]uint, error) {
	ids := make([]uint, 0, len(directory))
	for id := range directory {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, nil
}

func (directory fixtureUserDirectory) ManagementUsersByIDs(_ context.Context, userIDs []uint) ([]application.ManagedUserFact, error) {
	users := make([]application.ManagedUserFact, 0, len(userIDs))
	for _, userID := range userIDs {
		if _, ok := directory[userID]; ok {
			users = append(users, application.ManagedUserFact{ID: userID})
		}
	}
	return users, nil
}

type authorizationFixture struct {
	db            *gorm.DB
	roleMenus     *navigation.GORMRepository
	service       *application.Service
	repository    *authgorm.Repository
	organizations organization.Repository
	versions      *authgorm.AccessVersions
	users         fixtureUserDirectory
	transactions  application.TransactionRunner
}

func newAuthorizationFixture(t *testing.T) authorizationFixture {
	t.Helper()
	db := testutil.OpenIsolatedSQLite(t)
	models := append(authgorm.Models(), organization.Models()...)
	models = append(models, navigation.Models()...)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatalf("migrate authorization fixture: %v", err)
	}
	repository := authgorm.NewRepository(db)
	organizationRepository := organization.NewGORMRepository(db)
	hierarchy := organization.NewHierarchy(organizationRepository)
	versions := authgorm.NewAccessVersions(db)
	users := make(fixtureUserDirectory)
	roleMenus := navigation.NewGORMRepository(db)
	transactions := platformdatabase.NewTransactionRunner(db)
	service := application.NewService(
		repository,
		transactions,
		organization.NewScopeReader(organizationRepository, hierarchy),
		users,
		versions,
		nil,
		nil,
		users,
		roleMenus,
	)
	return authorizationFixture{db: db, roleMenus: roleMenus, service: service, repository: repository, organizations: organizationRepository, versions: versions, users: users, transactions: transactions}
}

func addFixtureBinding(ctx context.Context, repository *authgorm.Repository, userID, roleID uint, scopeType domain.BindingScope, orgID uint) error {
	return repository.ApplyBindingChanges(ctx, userID, []domain.RoleBinding{
		{UserID: userID, RoleID: roleID, ScopeType: scopeType, OrganizationID: orgID},
	}, nil)
}

func setFixtureUserBindings(ctx context.Context, repository *authgorm.Repository, userID uint, target []domain.RoleBinding) error {
	current, err := repository.RawUserBindings(ctx, []uint{userID})
	if err != nil {
		return err
	}
	return repository.ApplyBindingChanges(ctx, userID, target, current)
}

func TestResolveScopesPreservesSelfEmptyAndGlobalSemantics(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()
	selfRole := domain.Role{Name: "Self", Code: "self", Status: 1, ScopeLevel: domain.ScopeLevelScoped}
	if err := fixture.repository.CreateRole(ctx, &selfRole); err != nil {
		t.Fatalf("create self role: %v", err)
	}
	grantFixtureRolePermissions(t, fixture, selfRole.ID, "admin.users.get")
	if err := addFixtureBinding(ctx, fixture.repository, 7, selfRole.ID, domain.BindingSelf, 0); err != nil {
		t.Fatalf("assign self binding: %v", err)
	}

	userScope, err := fixture.service.ResolveUserScope(ctx, domain.Principal{UserID: 7}, "admin.users.get")
	if err != nil || userScope.All || len(userScope.UserIDs) != 1 || userScope.UserIDs[0] != 7 {
		t.Fatalf("self user scope = %#v, %v", userScope, err)
	}
	organizationScope, err := fixture.service.ResolveOrgScope(ctx, domain.Principal{UserID: 7}, "admin.users.get")
	if err != nil || organizationScope.All || len(organizationScope.OrganizationIDs) != 0 {
		t.Fatalf("self organization scope = %#v, %v", organizationScope, err)
	}

	// Unmatched permission yields empty scope without implicit self.
	unmatchedUserScope, err := fixture.service.ResolveUserScope(ctx, domain.Principal{UserID: 7}, "admin.users.id.put")
	if err != nil || unmatchedUserScope.All || len(unmatchedUserScope.UserIDs) != 0 {
		t.Fatalf("unmatched user scope = %#v, %v; want empty without self", unmatchedUserScope, err)
	}
	// Empty permission fails closed with AUTHZ_VALIDATION_INVALID.
	if _, err := fixture.service.ResolveOrgScope(ctx, domain.Principal{UserID: 7}, "   "); err == nil {
		t.Fatal("empty permission code accepted")
	} else if code, _ := application.CodeOf(err); code != application.CodeValidationInvalid {
		t.Fatalf("empty perm code = %q, want %q", code, application.CodeValidationInvalid)
	}
}

func TestResolveScopesUsesOrganizationHierarchyForOrgTreeOnly(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()
	parent := organization.Unit{Name: "Parent", Code: "parent", Status: 1}
	if err := fixture.organizations.CreateUnit(ctx, &parent); err != nil {
		t.Fatalf("create parent: %v", err)
	}
	child := organization.Unit{Name: "Child", Code: "child", ParentID: parent.ID, Status: 1}
	if err := fixture.organizations.CreateUnit(ctx, &child); err != nil {
		t.Fatalf("create child: %v", err)
	}
	if err := fixture.organizations.CreateMemberships(ctx, []organization.Membership{{UserID: 10, OrganizationID: parent.ID}, {UserID: 11, OrganizationID: child.ID}}); err != nil {
		t.Fatalf("create memberships: %v", err)
	}
	role := domain.Role{Name: "Manager", Code: "manager", Status: 1, ScopeLevel: domain.ScopeLevelScoped}
	if err := fixture.repository.CreateRole(ctx, &role); err != nil {
		t.Fatalf("create role: %v", err)
	}
	grantFixtureRolePermissions(t, fixture, role.ID, "admin.organizations.get", "admin.users.get")
	if err := addFixtureBinding(ctx, fixture.repository, 10, role.ID, domain.BindingOrgTree, parent.ID); err != nil {
		t.Fatalf("assign org_tree binding: %v", err)
	}

	organizationScope, err := fixture.service.ResolveOrgScope(ctx, domain.Principal{UserID: 10}, "admin.organizations.get")
	if err != nil || organizationScope.All || len(organizationScope.OrganizationIDs) != 2 {
		t.Fatalf("org_tree scope = %#v, %v", organizationScope, err)
	}
	userScope, err := fixture.service.ResolveUserScope(ctx, domain.Principal{UserID: 10}, "admin.users.get")
	if err != nil || userScope.All || len(userScope.UserIDs) != 2 || userScope.UserIDs[0] != 10 || userScope.UserIDs[1] != 11 {
		t.Fatalf("org_tree user scope = %#v, %v", userScope, err)
	}
}

func TestSnapshotReturnsDeduplicatedRolesPermissionsVersionAndGlobalAdminOnly(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()
	role := domain.Role{Name: "Reader", Code: "reader", Status: 1, ScopeLevel: domain.ScopeLevelScoped}
	if err := fixture.repository.CreateRole(ctx, &role); err != nil {
		t.Fatalf("create role: %v", err)
	}
	grantFixtureRolePermissions(t, fixture, role.ID, "document.read")
	if err := addFixtureBinding(ctx, fixture.repository, 21, role.ID, domain.BindingOrg, 1); err != nil {
		t.Fatal(err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 21, role.ID, domain.BindingOrg, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.versions.EnsureAndIncrement(ctx, 21); err != nil {
		t.Fatalf("initialize access version: %v", err)
	}

	snapshot, err := fixture.service.Snapshot(ctx, domain.Principal{UserID: 21})
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snapshot.Principal.UserID != 21 || len(snapshot.Roles) != 1 || snapshot.Roles[0] != "reader" || len(snapshot.Permissions) != 1 || snapshot.Permissions[0] != "document.read" || snapshot.Version != 2 || snapshot.IsAdmin() {
		t.Fatalf("snapshot = %#v", snapshot)
	}

	adminRole := domain.Role{Name: "Admin", Code: "admin", Status: 1, ScopeLevel: domain.ScopeLevelGlobal}
	if err := fixture.repository.CreateRole(ctx, &adminRole); err != nil {
		t.Fatal(err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 22, adminRole.ID, domain.BindingOrg, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.versions.Ensure(ctx, 22); err != nil {
		t.Fatal(err)
	}
	nonGlobalAdmin, err := fixture.service.Snapshot(ctx, domain.Principal{UserID: 22})
	if err != nil || nonGlobalAdmin.IsAdmin() {
		t.Fatalf("non-global admin binding must not satisfy IsAdmin(): %#v, %v", nonGlobalAdmin, err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 23, adminRole.ID, domain.BindingGlobal, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.versions.Ensure(ctx, 23); err != nil {
		t.Fatal(err)
	}
	globalAdmin, err := fixture.service.Snapshot(ctx, domain.Principal{UserID: 23})
	if err != nil || !globalAdmin.IsAdmin() {
		t.Fatalf("global admin binding must satisfy IsAdmin(): %#v, %v", globalAdmin, err)
	}
}

func TestSyncPermissionsUsesRouteFactsAndSkipsPublicRoutes(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	result, err := fixture.service.SyncPermissions(context.Background(), []domain.RouteFact{
		{Method: "GET", Path: "/api/login", Public: true},
		{Method: "GET", Path: "/api/admin/reports/:id", PermissionCode: "admin.reports.id.get"},
		{Method: "POST", Path: "/api/admin/generated"},
	})
	if err != nil {
		t.Fatalf("sync permissions: %v", err)
	}
	if len(result.Created) != 2 || result.Created[0] != "admin.reports.id.get" || result.Created[1] != "admin.generated.post" {
		t.Fatalf("created permissions = %#v", result.Created)
	}
	result, err = fixture.service.SyncPermissions(context.Background(), []domain.RouteFact{{Method: "POST", Path: "/api/admin/generated"}})
	if err != nil {
		t.Fatalf("repeat sync permissions: %v", err)
	}
	if len(result.Created) != 0 {
		t.Fatalf("repeat sync created = %#v, want empty", result.Created)
	}
}

func TestRolePermissionAndMetadataChangesInvalidateAccessVersion(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()
	role := domain.Role{Name: "Managed", Code: "managed", Status: 1, ScopeLevel: domain.ScopeLevelScoped}
	if err := fixture.repository.CreateRole(ctx, &role); err != nil {
		t.Fatalf("create managed role: %v", err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 30, role.ID, domain.BindingGlobal, 0); err != nil {
		t.Fatalf("assign managed role: %v", err)
	}
	if version, err := fixture.versions.EnsureAndIncrement(ctx, 30); err != nil || version != 2 {
		t.Fatalf("initialize version = %d, %v", version, err)
	}
	sortOrder := 9
	if _, err := fixture.service.UpdateRole(ctx, role.ID, application.UpdateRoleRequest{Sort: &sortOrder}); err != nil {
		t.Fatalf("update role: %v", err)
	}
	if version, _ := fixture.versions.Current(ctx, 30); version != 3 {
		t.Fatalf("version after role update = %d, want 3", version)
	}
	globalLevel := string(domain.ScopeLevelGlobal)
	if _, err := fixture.service.UpdateRole(ctx, role.ID, application.UpdateRoleRequest{ScopeLevel: &globalLevel}); err != nil {
		t.Fatalf("update role scope_level: %v", err)
	}
	if version, _ := fixture.versions.Current(ctx, 30); version != 4 {
		t.Fatalf("version after scope_level update = %d, want 4", version)
	}
	code, _ := domain.NewPermissionCode("managed.read")
	permission := domain.Permission{Name: "Managed Read", Code: code}
	if err := fixture.repository.CreatePermission(ctx, &permission); err != nil {
		t.Fatalf("create managed permission: %v", err)
	}
	if err := fixture.service.AssignPermissionsToRole(ctx, role.ID, []uint{permission.ID}); err != nil {
		t.Fatalf("assign role permissions: %v", err)
	}
	if version, _ := fixture.versions.Current(ctx, 30); version != 5 {
		t.Fatalf("version after permission assignment = %d, want 5", version)
	}
	if err := fixture.service.DeletePermission(ctx, permission.ID); err != nil {
		t.Fatalf("delete permission: %v", err)
	}
	if version, _ := fixture.versions.Current(ctx, 30); version != 6 {
		t.Fatalf("version after permission deletion = %d, want 6", version)
	}
}

func TestSuperAdministratorRoleIsProtectedByApplicationUseCases(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()
	admin := domain.Role{Name: "Admin", Code: "admin", Status: 1, ScopeLevel: domain.ScopeLevelGlobal}
	if err := fixture.repository.CreateRole(ctx, &admin); err != nil {
		t.Fatalf("create admin role: %v", err)
	}
	name := "Changed"
	if _, err := fixture.service.UpdateRole(ctx, admin.ID, application.UpdateRoleRequest{Name: &name}); err == nil {
		t.Fatal("admin role update was allowed")
	}
	if err := fixture.service.DeleteRole(ctx, admin.ID); err == nil {
		t.Fatal("admin role deletion was allowed")
	}
}

func TestGetRoleAndSetUserRoleBindingsChangeOnlyTargetAndAdvanceVersionOnce(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()

	admin := domain.Role{Name: "Admin", Code: "admin", Status: 1, ScopeLevel: domain.ScopeLevelGlobal}
	reader := domain.Role{Name: "Reader", Code: "reader", Status: 1, ScopeLevel: domain.ScopeLevelScoped}
	editor := domain.Role{Name: "Editor", Code: "editor", Status: 1, ScopeLevel: domain.ScopeLevelScoped}
	for _, role := range []*domain.Role{&admin, &reader, &editor} {
		if err := fixture.repository.CreateRole(ctx, role); err != nil {
			t.Fatalf("create role %q: %v", role.Code, err)
		}
	}
	unit := organization.Unit{Name: "East", Code: "east", Status: 1}
	if err := fixture.organizations.CreateUnit(ctx, &unit); err != nil {
		t.Fatal(err)
	}
	fixture.users[10] = identitydomain.DirectoryUser{ID: 10, Username: "operator"}
	fixture.users[20] = identitydomain.DirectoryUser{ID: 20, Username: "target"}
	fixture.users[30] = identitydomain.DirectoryUser{ID: 30, Username: "unrelated"}
	if err := addFixtureBinding(ctx, fixture.repository, 10, admin.ID, domain.BindingGlobal, 0); err != nil {
		t.Fatalf("assign administrator binding: %v", err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 20, reader.ID, domain.BindingSelf, 0); err != nil {
		t.Fatal(err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 30, reader.ID, domain.BindingSelf, 0); err != nil {
		t.Fatal(err)
	}
	if version, err := fixture.versions.EnsureAndIncrement(ctx, 20); err != nil || version != 2 {
		t.Fatalf("initialize target access version = %d, %v; want 2", version, err)
	}

	gotRole, err := fixture.service.GetRole(ctx, editor.ID)
	if err != nil || gotRole != editor {
		t.Fatalf("GetRole = %#v, %v; want %#v", gotRole, err, editor)
	}
	_, err = fixture.service.GetRole(ctx, 999)
	if code, ok := application.CodeOf(err); !ok || code != application.CodeNotFound {
		t.Fatalf("missing role error = %v; want AUTHZ_NOT_FOUND", err)
	}

	version, err := fixture.service.SetUserRoleBindings(ctx, 10, 20, application.SetBindingsRequest{
		Bindings:              []application.BindingInput{{RoleID: editor.ID, ScopeType: "org", OrganizationID: unit.ID}},
		ExpectedAccessVersion: 2,
	})
	if err != nil || version != 3 {
		t.Fatalf("SetUserRoleBindings version = %d, %v; want 3", version, err)
	}
	targetBindings, err := fixture.repository.RawUserBindings(ctx, []uint{20})
	if err != nil || len(targetBindings) != 1 || targetBindings[0].RoleID != editor.ID || targetBindings[0].ScopeType != domain.BindingOrg || targetBindings[0].OrganizationID != unit.ID {
		t.Fatalf("target bindings = %#v, %v", targetBindings, err)
	}
	unrelatedRoleIDs, err := fixture.repository.RoleIDsByUser(ctx, 30)
	if err != nil || len(unrelatedRoleIDs) != 1 || unrelatedRoleIDs[0] != reader.ID {
		t.Fatalf("unrelated role IDs = %#v, %v; want reader unchanged", unrelatedRoleIDs, err)
	}
	if current, err := fixture.versions.Current(ctx, 20); err != nil || current != 3 {
		t.Fatalf("target current version = %d, %v; want 3", current, err)
	}

	// Clearing all bindings succeeds and increments version once.
	version, err = fixture.service.SetUserRoleBindings(ctx, 10, 20, application.SetBindingsRequest{
		Bindings:              []application.BindingInput{},
		ExpectedAccessVersion: 3,
	})
	if err != nil || version != 4 {
		t.Fatalf("clear bindings version = %d, %v; want 4", version, err)
	}
	targetBindings, err = fixture.repository.RawUserBindings(ctx, []uint{20})
	if err != nil || len(targetBindings) != 0 {
		t.Fatalf("cleared target bindings = %#v, %v", targetBindings, err)
	}
}

func TestSetUserRoleBindingsRejectsProtectedSelfAndInvalidTargetsWithoutMutation(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()
	admin := domain.Role{Name: "Admin", Code: "admin", Status: 1, ScopeLevel: domain.ScopeLevelGlobal}
	reader := domain.Role{Name: "Reader", Code: "reader", Status: 1, ScopeLevel: domain.ScopeLevelScoped}
	globalTemplate := domain.Role{Name: "GlobalOnly", Code: "global-only", Status: 1, ScopeLevel: domain.ScopeLevelGlobal}
	for _, role := range []*domain.Role{&admin, &reader, &globalTemplate} {
		if err := fixture.repository.CreateRole(ctx, role); err != nil {
			t.Fatal(err)
		}
	}
	unit := organization.Unit{Name: "Team", Code: "team", Status: 1}
	if err := fixture.organizations.CreateUnit(ctx, &unit); err != nil {
		t.Fatal(err)
	}
	for _, userID := range []uint{10, 20, 30} {
		fixture.users[userID] = identitydomain.DirectoryUser{ID: userID}
	}
	if err := addFixtureBinding(ctx, fixture.repository, 10, admin.ID, domain.BindingGlobal, 0); err != nil {
		t.Fatal(err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 20, admin.ID, domain.BindingGlobal, 0); err != nil {
		t.Fatal(err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 20, reader.ID, domain.BindingSelf, 0); err != nil {
		t.Fatal(err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 30, reader.ID, domain.BindingSelf, 0); err != nil {
		t.Fatal(err)
	}
	for _, userID := range []uint{20, 30} {
		if _, err := fixture.versions.EnsureAndIncrement(ctx, userID); err != nil {
			t.Fatal(err)
		}
	}

	for _, test := range []struct {
		name       string
		operatorID uint
		targetID   uint
		bindings   []application.BindingInput
		wantCode   application.ErrorCode
	}{
		{name: "protected administrator target", operatorID: 10, targetID: 20, bindings: []application.BindingInput{{RoleID: reader.ID, ScopeType: "self"}}, wantCode: application.CodeConflict},
		{name: "self target", operatorID: 10, targetID: 10, bindings: []application.BindingInput{{RoleID: reader.ID, ScopeType: "self"}}, wantCode: application.CodeInvalidUser},
		{name: "assign administrator role", operatorID: 10, targetID: 30, bindings: []application.BindingInput{{RoleID: admin.ID, ScopeType: "global"}}, wantCode: application.CodeConflict},
		{name: "unknown role", operatorID: 10, targetID: 30, bindings: []application.BindingInput{{RoleID: 999, ScopeType: "self"}}, wantCode: application.CodeValidationInvalid},
		{name: "zero role ID", operatorID: 10, targetID: 30, bindings: []application.BindingInput{{RoleID: 0, ScopeType: "self"}}, wantCode: application.CodeValidationInvalid},
		{name: "global template with org scope", operatorID: 10, targetID: 30, bindings: []application.BindingInput{{RoleID: globalTemplate.ID, ScopeType: "org", OrganizationID: unit.ID}}, wantCode: application.CodeValidationInvalid},
		{name: "org scope without organization", operatorID: 10, targetID: 30, bindings: []application.BindingInput{{RoleID: reader.ID, ScopeType: "org", OrganizationID: 0}}, wantCode: application.CodeValidationInvalid},
		{name: "global scope with organization", operatorID: 10, targetID: 30, bindings: []application.BindingInput{{RoleID: reader.ID, ScopeType: "global", OrganizationID: unit.ID}}, wantCode: application.CodeValidationInvalid},
		{name: "nonexistent organization", operatorID: 10, targetID: 30, bindings: []application.BindingInput{{RoleID: reader.ID, ScopeType: "org", OrganizationID: 9999}}, wantCode: application.CodeValidationInvalid},
	} {
		t.Run(test.name, func(t *testing.T) {
			before, err := fixture.repository.RawUserBindings(ctx, []uint{test.targetID})
			if err != nil {
				t.Fatal(err)
			}
			_, err = fixture.service.SetUserRoleBindings(ctx, test.operatorID, test.targetID, application.SetBindingsRequest{
				Bindings: test.bindings, ExpectedAccessVersion: 2,
			})
			if got, ok := application.CodeOf(err); !ok || got != test.wantCode {
				t.Fatalf("SetUserRoleBindings error code = %q, want %q (error %v)", got, test.wantCode, err)
			}
			after, err := fixture.repository.RawUserBindings(ctx, []uint{test.targetID})
			if err != nil {
				t.Fatal(err)
			}
			if len(after) != len(before) {
				t.Fatalf("rejected write changed target bindings: before=%v after=%v", before, after)
			}
		})
	}
}

type revokingScopeTransaction struct {
	base   application.TransactionRunner
	revoke func(context.Context) error
}

func (runner revokingScopeTransaction) Run(ctx context.Context, operation func(context.Context) error) error {
	if err := runner.revoke(ctx); err != nil {
		return err
	}
	return runner.base.Run(ctx, operation)
}

func TestSetUserRoleBindingsRevalidatesScopeAfterConcurrentOperatorRevocation(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()
	manager := domain.Role{Name: "Manager", Code: "manager", Status: 1, ScopeLevel: domain.ScopeLevelGlobal}
	reader := domain.Role{Name: "Reader", Code: "reader", Status: 1, ScopeLevel: domain.ScopeLevelScoped}
	for _, role := range []*domain.Role{&manager, &reader} {
		if err := fixture.repository.CreateRole(ctx, role); err != nil {
			t.Fatal(err)
		}
	}
	grantFixtureRolePermissions(t, fixture, manager.ID, application.PermUserRoleBindingsPut)
	fixture.users[10] = identitydomain.DirectoryUser{ID: 10}
	fixture.users[20] = identitydomain.DirectoryUser{ID: 20}
	if err := addFixtureBinding(ctx, fixture.repository, 10, manager.ID, domain.BindingGlobal, 0); err != nil {
		t.Fatal(err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 20, reader.ID, domain.BindingSelf, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.versions.Ensure(ctx, 20); err != nil {
		t.Fatal(err)
	}
	transactions := revokingScopeTransaction{
		base:   fixture.transactions,
		revoke: func(ctx context.Context) error { return fixture.repository.DeleteUserBindings(ctx, 10) },
	}
	service := application.NewService(fixture.repository, transactions, organization.NewScopeReader(fixture.organizations, organization.NewHierarchy(fixture.organizations)), fixture.users, fixture.versions, nil, nil, fixture.users, fixture.roleMenus)
	if _, err := service.SetUserRoleBindings(ctx, 10, 20, application.SetBindingsRequest{Bindings: []application.BindingInput{}, ExpectedAccessVersion: 1}); err == nil {
		t.Fatal("revoked operator changed target bindings")
	} else if code, _ := application.CodeOf(err); code != application.CodePermissionDenied {
		t.Fatalf("revoked scope code = %q, want %q", code, application.CodePermissionDenied)
	}
	roles, err := fixture.repository.RoleIDsByUser(ctx, 20)
	if err != nil || len(roles) != 1 || roles[0] != reader.ID {
		t.Fatalf("roles after revoked write = %v, %v", roles, err)
	}
	version, err := fixture.versions.Current(ctx, 20)
	if err != nil || version != 1 {
		t.Fatalf("version after revoked write = %d, %v", version, err)
	}
}
