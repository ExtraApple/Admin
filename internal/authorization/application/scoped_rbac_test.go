package application_test

import (
	"context"
	"reflect"
	"testing"

	"admin/internal/authorization/application"
	"admin/internal/authorization/domain"
	identitydomain "admin/internal/identity/domain"
	"admin/internal/organization"
)

func ensureFixturePermissions(t *testing.T, fixture authorizationFixture, codes ...string) map[string]uint {
	t.Helper()
	ctx := context.Background()
	ids := make(map[string]uint, len(codes))
	for _, code := range codes {
		perm, found, err := fixture.repository.LockPermissionByCode(ctx, code)
		if err != nil {
			t.Fatalf("lookup permission %s: %v", code, err)
		}
		if found {
			ids[code] = perm.ID
			continue
		}
		parsed, err := domain.NewPermissionCode(code)
		if err != nil {
			t.Fatalf("parse permission %s: %v", code, err)
		}
		created := domain.Permission{Name: code, Code: parsed, Group: "test"}
		if err := fixture.repository.CreatePermission(ctx, &created); err != nil {
			t.Fatalf("create permission %s: %v", code, err)
		}
		ids[code] = created.ID
	}
	return ids
}

func bindFixtureRolePerms(t *testing.T, fixture authorizationFixture, roleID uint, codes ...string) {
	t.Helper()
	permIDs := ensureFixturePermissions(t, fixture, codes...)
	ids := make([]uint, 0, len(codes))
	for _, code := range codes {
		ids = append(ids, permIDs[code])
	}
	if err := fixture.repository.ReplaceRolePermissions(context.Background(), roleID, ids); err != nil {
		t.Fatalf("replace role perms: %v", err)
	}
}

func TestScopedRBACPreventsCrossOrgPrivilegeBleedAcrossPermissions(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()

	east := organization.Unit{Name: "East", Code: "east", Status: 1}
	eastSub := organization.Unit{Name: "EastSub", Code: "east-sub", Status: 1}
	north := organization.Unit{Name: "North", Code: "north", Status: 1}
	for _, unit := range []*organization.Unit{&east, &north} {
		if err := fixture.organizations.CreateUnit(ctx, unit); err != nil {
			t.Fatal(err)
		}
	}
	eastSub.ParentID = east.ID
	if err := fixture.organizations.CreateUnit(ctx, &eastSub); err != nil {
		t.Fatal(err)
	}
	if err := fixture.organizations.CreateMemberships(ctx, []organization.Membership{
		{UserID: 100, OrganizationID: east.ID},
		{UserID: 101, OrganizationID: eastSub.ID},
		{UserID: 102, OrganizationID: north.ID},
	}); err != nil {
		t.Fatal(err)
	}

	writerRole := createAssignmentRole(t, fixture, "writer", 1, domain.ScopeLevelScoped)
	readerRole := createAssignmentRole(t, fixture, "reader", 1, domain.ScopeLevelScoped)
	bindFixtureRolePerms(t, fixture, writerRole.ID, "admin.users.id.put", "admin.users.get")
	bindFixtureRolePerms(t, fixture, readerRole.ID, "admin.users.get")

	// Operator 10 holds writerRole on East (org only, NOT org_tree) + readerRole on North.
	if err := addFixtureBinding(ctx, fixture.repository, 10, writerRole.ID, domain.BindingOrg, east.ID); err != nil {
		t.Fatal(err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 10, readerRole.ID, domain.BindingOrg, north.ID); err != nil {
		t.Fatal(err)
	}

	// For write permission: ONLY East (neither EastSub nor North!).
	writeOrgScope, err := fixture.service.ResolveOrgScope(ctx, domain.Principal{UserID: 10}, "admin.users.id.put")
	if err != nil || writeOrgScope.All || !reflect.DeepEqual(writeOrgScope.OrganizationIDs, []uint{east.ID}) {
		t.Fatalf("write org scope = %#v, %v; want [%d] only", writeOrgScope, err, east.ID)
	}
	writeUserScope, err := fixture.service.ResolveUserScope(ctx, domain.Principal{UserID: 10}, "admin.users.id.put")
	if err != nil || writeUserScope.All || !reflect.DeepEqual(writeUserScope.UserIDs, []uint{10, 100}) {
		t.Fatalf("write user scope = %#v, %v; want [10, 100]", writeUserScope, err)
	}

	// For read permission: East + North (still not EastSub!).
	readOrgScope, err := fixture.service.ResolveOrgScope(ctx, domain.Principal{UserID: 10}, "admin.users.get")
	if err != nil || readOrgScope.All || !reflect.DeepEqual(readOrgScope.OrganizationIDs, []uint{east.ID, north.ID}) {
		t.Fatalf("read org scope = %#v, %v; want [%d, %d]", readOrgScope, err, east.ID, north.ID)
	}
	readUserScope, err := fixture.service.ResolveUserScope(ctx, domain.Principal{UserID: 10}, "admin.users.get")
	if err != nil || readUserScope.All || !reflect.DeepEqual(readUserScope.UserIDs, []uint{10, 100, 102}) {
		t.Fatalf("read user scope = %#v, %v; want [10, 100, 102]", readUserScope, err)
	}

	// For unheld delete permission: empty scope without implicit self.
	deleteUserScope, err := fixture.service.ResolveUserScope(ctx, domain.Principal{UserID: 10}, "admin.users.id.delete")
	if err != nil || deleteUserScope.All || len(deleteUserScope.UserIDs) != 0 {
		t.Fatalf("unheld perm user scope = %#v, %v; want empty", deleteUserScope, err)
	}
}

func TestScopedRBACScopeCeilingGrantCeilingAndUnmanagedRetention(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()

	east := organization.Unit{Name: "East", Code: "east", Status: 1}
	eastLeaf := organization.Unit{Name: "EastLeaf", Code: "east-leaf", Status: 1}
	north := organization.Unit{Name: "North", Code: "north", Status: 1}
	for _, unit := range []*organization.Unit{&east, &north} {
		if err := fixture.organizations.CreateUnit(ctx, unit); err != nil {
			t.Fatal(err)
		}
	}
	eastLeaf.ParentID = east.ID
	if err := fixture.organizations.CreateUnit(ctx, &eastLeaf); err != nil {
		t.Fatal(err)
	}

	// Target user 20 is in EastLeaf; operator 10 is a regional admin.
	if err := fixture.organizations.CreateMemberships(ctx, []organization.Membership{
		{UserID: 20, OrganizationID: eastLeaf.ID},
	}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uint{10, 11, 20} {
		fixture.users[id] = identitydomain.DirectoryUser{ID: id, Username: "u"}
	}

	regionalMgr := createAssignmentRole(t, fixture, "regional-mgr", 1, domain.ScopeLevelScoped)
	leafOnlyMgr := createAssignmentRole(t, fixture, "leaf-mgr", 1, domain.ScopeLevelScoped)
	grantableRole := createAssignmentRole(t, fixture, "grantable", 1, domain.ScopeLevelScoped)
	escalatingRole := createAssignmentRole(t, fixture, "escalating", 1, domain.ScopeLevelScoped)
	globalTemplate := createAssignmentRole(t, fixture, "global-tpl", 1, domain.ScopeLevelGlobal)

	bindFixtureRolePerms(t, fixture, regionalMgr.ID, application.PermUserRoleBindingsPut, "admin.users.get", "perm.a")
	bindFixtureRolePerms(t, fixture, leafOnlyMgr.ID, application.PermUserRoleBindingsPut, "perm.a")
	bindFixtureRolePerms(t, fixture, grantableRole.ID, "perm.a")
	bindFixtureRolePerms(t, fixture, escalatingRole.ID, "perm.a", "perm.secret")
	bindFixtureRolePerms(t, fixture, globalTemplate.ID, "perm.a")

	// Operator 10: org_tree(East) for regionalMgr.
	if err := addFixtureBinding(ctx, fixture.repository, 10, regionalMgr.ID, domain.BindingOrgTree, east.ID); err != nil {
		t.Fatal(err)
	}
	// Operator 11: pure org(EastLeaf) (even though EastLeaf is currently a leaf node!).
	if err := addFixtureBinding(ctx, fixture.repository, 11, leafOnlyMgr.ID, domain.BindingOrg, eastLeaf.ID); err != nil {
		t.Fatal(err)
	}

	// Target 20 starts with:
	// - unmanaged binding #1: grantableRole on North (out of East scope)
	// - unmanaged binding #2: escalatingRole on EastLeaf (exceeds operator 10's Grant Ceiling)
	// - manageable binding #3: grantableRole on EastLeaf
	if err := addFixtureBinding(ctx, fixture.repository, 20, grantableRole.ID, domain.BindingOrg, north.ID); err != nil {
		t.Fatal(err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 20, escalatingRole.ID, domain.BindingOrg, eastLeaf.ID); err != nil {
		t.Fatal(err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 20, grantableRole.ID, domain.BindingOrg, eastLeaf.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.versions.Ensure(ctx, 20); err != nil {
		t.Fatal(err)
	}

	// 1. Scope Ceiling rejections for operator 10 (403 AUTHZ_PERMISSION_DENIED):
	for _, tc := range []struct {
		name    string
		opID    uint
		binding application.BindingInput
	}{
		{"out of org scope (North)", 10, application.BindingInput{RoleID: grantableRole.ID, ScopeType: "org", OrganizationID: north.ID}},
		{"regional admin cannot grant global", 10, application.BindingInput{RoleID: grantableRole.ID, ScopeType: "global"}},
		{"regional admin cannot grant self", 10, application.BindingInput{RoleID: grantableRole.ID, ScopeType: "self"}},
		{"regional admin cannot grant global template", 10, application.BindingInput{RoleID: globalTemplate.ID, ScopeType: "global"}},
		{"pure org operator cannot grant org_tree even on leaf org", 11, application.BindingInput{RoleID: grantableRole.ID, ScopeType: "org_tree", OrganizationID: eastLeaf.ID}},
		{"grant ceiling rejects role with unowned permission", 10, application.BindingInput{RoleID: escalatingRole.ID, ScopeType: "org", OrganizationID: eastLeaf.ID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := fixture.service.SetUserRoleBindings(ctx, tc.opID, 20, application.SetBindingsRequest{
				Bindings:              []application.BindingInput{tc.binding},
				ExpectedAccessVersion: 1,
			})
			if code, ok := application.CodeOf(err); !ok || code != application.CodePermissionDenied {
				t.Fatalf("error = %v, want %s", err, application.CodePermissionDenied)
			}
		})
	}

	// 2. Unmanaged binding retention: guard BOTH unmanaged rows with SQLite triggers!
	rejectRetainedBindingWrites(t, fixture, 20, grantableRole.ID, "org", north.ID)
	rejectRetainedBindingWrites(t, fixture, 20, escalatingRole.ID, "org", eastLeaf.ID)

	// Operator 10 replaces manageable bindings with org_tree(EastLeaf) (drops org(EastLeaf), adds org_tree(EastLeaf)).
	version, err := fixture.service.SetUserRoleBindings(ctx, 10, 20, application.SetBindingsRequest{
		Bindings:              []application.BindingInput{{RoleID: grantableRole.ID, ScopeType: "org_tree", OrganizationID: eastLeaf.ID}},
		ExpectedAccessVersion: 1,
	})
	if err != nil || version != 2 {
		t.Fatalf("scoped SetUserRoleBindings = %d, %v; want 2", version, err)
	}
	got, err := fixture.repository.RawUserBindings(ctx, []uint{20})
	if err != nil || len(got) != 3 {
		t.Fatalf("target bindings after scoped update = %#v, %v; want 3 (2 unmanaged retained + 1 new)", got, err)
	}

	// 3. Operator 10 clearing all manageable bindings preserves the 2 unmanaged rows untouched!
	version, err = fixture.service.SetUserRoleBindings(ctx, 10, 20, application.SetBindingsRequest{
		Bindings:              []application.BindingInput{},
		ExpectedAccessVersion: 2,
	})
	if err != nil || version != 3 {
		t.Fatalf("clear manageable bindings = %d, %v; want 3", version, err)
	}
	got, err = fixture.repository.RawUserBindings(ctx, []uint{20})
	if err != nil || len(got) != 2 {
		t.Fatalf("target bindings after clear manageable = %#v, %v; want 2 retained unmanaged rows", got, err)
	}
}

func TestListRoleBindingsAndUserBindingViewsEnforceVisibilityAndProtectedFlags(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()

	east := organization.Unit{Name: "East", Code: "east", Status: 1}
	north := organization.Unit{Name: "North", Code: "north", Status: 1}
	for _, unit := range []*organization.Unit{&east, &north} {
		if err := fixture.organizations.CreateUnit(ctx, unit); err != nil {
			t.Fatal(err)
		}
	}
	if err := fixture.organizations.CreateMemberships(ctx, []organization.Membership{
		{UserID: 20, OrganizationID: east.ID},
		{UserID: 21, OrganizationID: north.ID},
		{UserID: 22, OrganizationID: east.ID}, // soft-deleted (omitted from fixture.users)
	}); err != nil {
		t.Fatal(err)
	}
	fixture.users[10] = identitydomain.DirectoryUser{ID: 10, Username: "east_mgr", Status: 1}
	fixture.users[20] = identitydomain.DirectoryUser{ID: 20, Username: "alice", Nickname: "Alice", Status: 1}
	fixture.users[21] = identitydomain.DirectoryUser{ID: 21, Username: "bob", Nickname: "Bob", Status: 1}

	adminRole := createAssignmentRole(t, fixture, "admin", 1, domain.ScopeLevelGlobal)
	mgrRole := createAssignmentRole(t, fixture, "mgr", 1, domain.ScopeLevelScoped)
	workerRole := createAssignmentRole(t, fixture, "worker", 1, domain.ScopeLevelScoped)
	bindFixtureRolePerms(t, fixture, mgrRole.ID, application.PermRoleBindingsGet, "admin.users.get", application.PermUserRoleBindingsPut, "worker.read")
	bindFixtureRolePerms(t, fixture, workerRole.ID, "worker.read")

	if err := addFixtureBinding(ctx, fixture.repository, 10, mgrRole.ID, domain.BindingOrgTree, east.ID); err != nil {
		t.Fatal(err)
	}
	// Worker bindings: alice in East (visible), alice in North (out of org scope), bob in North (out of user+org scope), deleted user 22 in East (deleted -> hidden).
	if err := addFixtureBinding(ctx, fixture.repository, 20, workerRole.ID, domain.BindingOrg, east.ID); err != nil {
		t.Fatal(err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 20, workerRole.ID, domain.BindingOrg, north.ID); err != nil {
		t.Fatal(err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 20, adminRole.ID, domain.BindingGlobal, 0); err != nil {
		t.Fatal(err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 21, workerRole.ID, domain.BindingOrg, north.ID); err != nil {
		t.Fatal(err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 22, workerRole.ID, domain.BindingOrg, east.ID); err != nil {
		t.Fatal(err)
	}

	roleView, err := fixture.service.ListRoleBindings(ctx, 10, workerRole.ID)
	if err != nil {
		t.Fatalf("ListRoleBindings error = %v", err)
	}
	if roleView.RoleID != workerRole.ID || roleView.BindingCount != 1 || roleView.UserCount != 1 || !roleView.HasUnmanagedBindings || len(roleView.Bindings) != 1 {
		t.Fatalf("ListRoleBindings = %#v; want 1 visible binding with has_unmanaged_bindings=true", roleView)
	}
	if roleView.Bindings[0].UserID != 20 || roleView.Bindings[0].OrganizationID != east.ID || roleView.Bindings[0].OrganizationName != "East" {
		t.Fatalf("visible role binding item = %#v", roleView.Bindings[0])
	}

	// UserBindingViews for alice: sees East worker binding (manageable=true), hides North + admin bindings, sets Protected=true & HasUnmanaged=true!
	userView, err := fixture.service.UserBindingViews(ctx, 10, "admin.users.get", []uint{20})
	if err != nil {
		t.Fatalf("UserBindingViews error = %v", err)
	}
	if len(userView.Bindings) != 1 || userView.Bindings[0].RoleCode != "worker" || userView.Bindings[0].OrganizationName != "East" || !userView.Bindings[0].Manageable {
		t.Fatalf("UserBindingViews bindings = %#v", userView.Bindings)
	}
	if meta := userView.Meta[20]; !meta.Protected || !meta.HasUnmanaged {
		t.Fatalf("UserBindingViews meta[20] = %#v; want Protected=true, HasUnmanaged=true", meta)
	}
}
