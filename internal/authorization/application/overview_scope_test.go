package application_test

import (
	"context"
	"testing"

	"admin/internal/authorization/application"
	"admin/internal/authorization/domain"
	identitydomain "admin/internal/identity/domain"
	"admin/internal/organization"
)

func TestAuthorizationOverviewAppliesOperatorScopeBeforeSummaryAndRisks(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()
	unit := organization.Unit{Name: "Visible", Code: "visible", Status: 1}
	outside := organization.Unit{Name: "Outside", Code: "outside", Status: 1}
	if err := fixture.organizations.CreateUnit(ctx, &unit); err != nil {
		t.Fatalf("create visible organization: %v", err)
	}
	if err := fixture.organizations.CreateUnit(ctx, &outside); err != nil {
		t.Fatalf("create outside organization: %v", err)
	}
	if err := fixture.organizations.CreateMemberships(ctx, []organization.Membership{
		{UserID: 1, OrganizationID: unit.ID}, {UserID: 10, OrganizationID: unit.ID}, {UserID: 20, OrganizationID: outside.ID},
	}); err != nil {
		t.Fatalf("create organization memberships: %v", err)
	}
	manager := domain.Role{Name: "Manager", Code: "manager", Status: 1, ScopeLevel: domain.ScopeLevelScoped}
	outsideRole := domain.Role{Name: "Outside role", Code: "outside", Status: 1, ScopeLevel: domain.ScopeLevelScoped}
	for _, role := range []*domain.Role{&manager, &outsideRole} {
		if err := fixture.repository.CreateRole(ctx, role); err != nil {
			t.Fatalf("create role %s: %v", role.Code, err)
		}
	}
	grantFixtureRolePermissions(t, fixture, manager.ID, application.PermAuthzOverviewGet, "users.read")
	if err := addFixtureBinding(ctx, fixture.repository, 1, manager.ID, domain.BindingOrg, unit.ID); err != nil {
		t.Fatalf("assign manager binding: %v", err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 20, outsideRole.ID, domain.BindingOrg, outside.ID); err != nil {
		t.Fatalf("assign outside binding: %v", err)
	}
	fixture.users[1] = identitydomain.DirectoryUser{ID: 1, Username: "operator", Status: 1}
	fixture.users[10] = identitydomain.DirectoryUser{ID: 10, Username: "visible", Status: 1}
	fixture.users[20] = identitydomain.DirectoryUser{ID: 20, Username: "outside", Status: 1}
	orgs := overviewOrganizationFake{
		organizations: []application.OverviewOrganizationSummary{
			{ID: unit.ID, Name: unit.Name},
			{ID: outside.ID, Name: outside.Name},
		},
		memberships: []application.OverviewUserOrganizationFact{
			{UserID: 1, OrganizationID: unit.ID},
			{UserID: 10, OrganizationID: unit.ID},
			{UserID: 10, OrganizationID: outside.ID},
			{UserID: 20, OrganizationID: outside.ID},
		},
	}
	service := newOverviewService(fixture, overviewNavigationFake{}, orgs)

	overview, err := service.GetAuthorizationOverview(ctx, 1)
	if err != nil {
		t.Fatalf("get scoped overview: %v", err)
	}
	if overview.Scope.ScopeMode != "scoped" || overview.Scope.OrganizationCount != 1 {
		t.Fatalf("scoped overview scope = %#v", overview.Scope)
	}
	if overview.Summary.Roles.Total != 1 || overview.Summary.Users.Total != 2 || overview.Summary.Users.WithoutRole != 1 || overview.Summary.Organizations.Total != 1 {
		t.Fatalf("scoped overview summary = %#v", overview.Summary)
	}
	if overview.Risks.Total != 1 || len(overview.Risks.Items) != 1 || overview.Risks.Items[0].ResourceID != 10 || overview.Risks.Items[0].PotentiallyAffectedOrganizations != 1 {
		t.Fatalf("scoped overview risks = %#v", overview.Risks)
	}
}

func TestAuthorizationOverviewExpandsOrgTreeBindingsForAffectedOrgCount(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()
	root := organization.Unit{Name: "East", Code: "east", Status: 1}
	outside := organization.Unit{Name: "North", Code: "north", Status: 1}
	if err := fixture.organizations.CreateUnit(ctx, &root); err != nil {
		t.Fatal(err)
	}
	if err := fixture.organizations.CreateUnit(ctx, &outside); err != nil {
		t.Fatal(err)
	}
	child := organization.Unit{Name: "EastSub", Code: "east-sub", ParentID: root.ID, Status: 1}
	if err := fixture.organizations.CreateUnit(ctx, &child); err != nil {
		t.Fatal(err)
	}
	if err := fixture.organizations.CreateMemberships(ctx, []organization.Membership{
		{UserID: 1, OrganizationID: root.ID},
		{UserID: 10, OrganizationID: root.ID},
		{UserID: 11, OrganizationID: child.ID},
	}); err != nil {
		t.Fatal(err)
	}
	mgr := domain.Role{Name: "Mgr", Code: "mgr", Status: 1, ScopeLevel: domain.ScopeLevelScoped}
	treeNoPerm := domain.Role{Name: "TreeNoPerm", Code: "tree-no-perm", Status: 1, ScopeLevel: domain.ScopeLevelScoped}
	orgNoPerm := domain.Role{Name: "OrgNoPerm", Code: "org-no-perm", Status: 1, ScopeLevel: domain.ScopeLevelScoped}
	for _, role := range []*domain.Role{&mgr, &treeNoPerm, &orgNoPerm} {
		if err := fixture.repository.CreateRole(ctx, role); err != nil {
			t.Fatal(err)
		}
	}
	grantFixtureRolePermissions(t, fixture, mgr.ID, application.PermAuthzOverviewGet)
	if err := addFixtureBinding(ctx, fixture.repository, 1, mgr.ID, domain.BindingOrgTree, root.ID); err != nil {
		t.Fatal(err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 10, treeNoPerm.ID, domain.BindingOrgTree, root.ID); err != nil {
		t.Fatal(err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 11, orgNoPerm.ID, domain.BindingOrg, root.ID); err != nil {
		t.Fatal(err)
	}
	fixture.users[1] = identitydomain.DirectoryUser{ID: 1, Username: "mgr", Status: 1}
	fixture.users[10] = identitydomain.DirectoryUser{ID: 10, Username: "tree-user", Status: 1}
	fixture.users[11] = identitydomain.DirectoryUser{ID: 11, Username: "org-user", Status: 1}
	orgs := overviewOrganizationFake{
		organizations: []application.OverviewOrganizationSummary{
			{ID: root.ID, ParentID: 0, Name: root.Name},
			{ID: child.ID, ParentID: root.ID, Name: child.Name},
			{ID: outside.ID, ParentID: 0, Name: outside.Name},
		},
		memberships: []application.OverviewUserOrganizationFact{
			{UserID: 1, OrganizationID: root.ID},
			{UserID: 10, OrganizationID: root.ID},
			{UserID: 11, OrganizationID: child.ID},
		},
	}
	service := newOverviewService(fixture, overviewNavigationFake{}, orgs)
	overview, err := service.GetAuthorizationOverview(ctx, 1)
	if err != nil {
		t.Fatalf("GetAuthorizationOverview() error = %v", err)
	}
	affected := make(map[uint]int, len(overview.Risks.Items))
	for _, item := range overview.Risks.Items {
		if item.Resource == application.RiskResourceRole {
			affected[item.ResourceID] = item.PotentiallyAffectedOrganizations
		}
	}
	if affected[treeNoPerm.ID] != 2 || affected[orgNoPerm.ID] != 1 {
		t.Fatalf("affected orgs by role = %#v; want treeNoPerm(%d)=2, orgNoPerm(%d)=1", affected, treeNoPerm.ID, orgNoPerm.ID)
	}
}
