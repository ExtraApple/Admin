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
	manager := domain.Role{Name: "Manager", Code: "manager", Status: 1, DataScope: domain.DataScopeOrg}
	outsideRole := domain.Role{Name: "Outside role", Code: "outside", Status: 1, DataScope: domain.DataScopeSelf}
	for _, role := range []*domain.Role{&manager, &outsideRole} {
		if err := fixture.repository.CreateRole(ctx, role); err != nil {
			t.Fatalf("create role %s: %v", role.Code, err)
		}
	}
	grantFixtureRolePermissions(t, fixture, manager.ID, "users.read")
	if err := setFixtureRoleUsers(ctx, fixture.repository, manager.ID, []uint{1}); err != nil {
		t.Fatalf("assign manager role: %v", err)
	}
	if err := setFixtureRoleUsers(ctx, fixture.repository, outsideRole.ID, []uint{20}); err != nil {
		t.Fatalf("assign outside role: %v", err)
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
	if overview.Scope.DataScope != string(domain.DataScopeOrg) || overview.Scope.OrganizationCount != 1 {
		t.Fatalf("scoped overview scope = %#v", overview.Scope)
	}
	if overview.Summary.Roles.Total != 1 || overview.Summary.Users.Total != 2 || overview.Summary.Users.WithoutRole != 1 || overview.Summary.Organizations.Total != 1 {
		t.Fatalf("scoped overview summary = %#v", overview.Summary)
	}
	if overview.Risks.Total != 1 || len(overview.Risks.Items) != 1 || overview.Risks.Items[0].ResourceID != 10 || overview.Risks.Items[0].PotentiallyAffectedOrganizations != 1 {
		t.Fatalf("scoped overview risks = %#v", overview.Risks)
	}
}
