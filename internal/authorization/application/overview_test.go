package application_test

import (
	"context"
	"io"
	"log"
	"sync"
	"testing"
	"time"

	authgorm "admin/internal/authorization/adapters/gorm"
	"admin/internal/authorization/application"
	"admin/internal/authorization/domain"
	identitydomain "admin/internal/identity/domain"
	"admin/internal/navigation"
	"admin/internal/organization"
	platformdatabase "admin/internal/platform/database"
	"admin/testsupport/testutil"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type overviewNavigationFake struct {
	assignments []application.OverviewRoleMenuAssignment
	menus       []application.AuthorizationOverviewMenuFact
}

func (fake overviewNavigationFake) RoleMenuAssignments(_ context.Context, roleIDs []uint) ([]application.OverviewRoleMenuAssignment, error) {
	allowed := make(map[uint]struct{}, len(roleIDs))
	for _, id := range roleIDs {
		allowed[id] = struct{}{}
	}
	result := make([]application.OverviewRoleMenuAssignment, 0, len(fake.assignments))
	for _, assignment := range fake.assignments {
		if _, ok := allowed[assignment.RoleID]; ok {
			result = append(result, assignment)
		}
	}
	return result, nil
}

func (fake overviewNavigationFake) ListMenus(context.Context) ([]application.AuthorizationOverviewMenuFact, error) {
	return append([]application.AuthorizationOverviewMenuFact(nil), fake.menus...), nil
}

type overviewOrganizationFake struct {
	organizations []application.OverviewOrganizationSummary
	memberships   []application.OverviewUserOrganizationFact
}

func (fake overviewOrganizationFake) AllOrganizations(context.Context) ([]application.OverviewOrganizationSummary, error) {
	return append([]application.OverviewOrganizationSummary(nil), fake.organizations...), nil
}

func (fake overviewOrganizationFake) OrganizationsByIDs(_ context.Context, ids []uint) ([]application.OverviewOrganizationSummary, error) {
	allowed := make(map[uint]struct{}, len(ids))
	for _, id := range ids {
		allowed[id] = struct{}{}
	}
	result := make([]application.OverviewOrganizationSummary, 0, len(ids))
	for _, summary := range fake.organizations {
		if _, ok := allowed[summary.ID]; ok {
			result = append(result, summary)
		}
	}
	return result, nil
}

func (fake overviewOrganizationFake) UserOrganizationFacts(_ context.Context, userIDs []uint) ([]application.OverviewUserOrganizationFact, error) {
	allowed := make(map[uint]struct{}, len(userIDs))
	for _, id := range userIDs {
		allowed[id] = struct{}{}
	}
	result := make([]application.OverviewUserOrganizationFact, 0, len(fake.memberships))
	for _, fact := range fake.memberships {
		if _, ok := allowed[fact.UserID]; ok {
			result = append(result, fact)
		}
	}
	return result, nil
}

func newOverviewService(fixture authorizationFixture, nav application.OverviewNavigationReader, orgs application.OverviewOrganizationReader) *application.Service {
	return application.NewService(
		fixture.repository,
		fixture.transactions,
		organizationScopeReaderForTest(fixture),
		fixture.users,
		fixture.versions,
		nav,
		orgs,
		fixture.users,
		fixture.roleMenus,
	)
}

func grantFixtureRolePermissions(t *testing.T, fixture authorizationFixture, roleID uint, codes ...string) {
	t.Helper()
	ctx := context.Background()
	permissionIDs := make([]uint, 0, len(codes))
	for _, code := range codes {
		parsedCode, err := domain.NewPermissionCode(code)
		if err != nil {
			t.Fatalf("parse permission code %s: %v", code, err)
		}
		permission := domain.Permission{Name: code, Code: parsedCode, Group: "test"}
		if err := fixture.repository.CreatePermission(ctx, &permission); err != nil {
			t.Fatalf("create permission %s: %v", code, err)
		}
		permissionIDs = append(permissionIDs, permission.ID)
	}
	if err := fixture.repository.ReplaceRolePermissions(ctx, roleID, permissionIDs); err != nil {
		t.Fatalf("assign permissions to role %d: %v", roleID, err)
	}
}

func organizationScopeReaderForTest(fixture authorizationFixture) application.OrganizationScopeReader {
	return organizationScopeAdapter{fixture: fixture}
}

type organizationScopeAdapter struct{ fixture authorizationFixture }

func (adapter organizationScopeAdapter) WithLockedHierarchy(ctx context.Context, operation func(context.Context) error) error {
	return organization.NewScopeReader(adapter.fixture.organizations, organization.NewHierarchy(adapter.fixture.organizations)).WithLockedHierarchy(ctx, operation)
}

func (adapter organizationScopeAdapter) DescendantIDs(ctx context.Context, ids []uint) ([]uint, error) {
	return organization.NewHierarchy(adapter.fixture.organizations).DescendantIDs(ctx, ids)
}
func (adapter organizationScopeAdapter) ExistingOrganizationIDs(ctx context.Context, ids []uint) ([]uint, error) {
	return organization.NewScopeReader(adapter.fixture.organizations, organization.NewHierarchy(adapter.fixture.organizations)).ExistingOrganizationIDs(ctx, ids)
}
func (adapter organizationScopeAdapter) MemberUserIDs(ctx context.Context, organizationID uint) ([]uint, error) {
	return adapter.fixture.organizations.MemberUserIDs(ctx, organizationID)
}
func (adapter organizationScopeAdapter) CurrentMemberUserIDs(ctx context.Context, organizationID uint) ([]uint, error) {
	return adapter.fixture.organizations.CurrentMemberUserIDs(ctx, organizationID)
}
func (adapter organizationScopeAdapter) OrganizationNames(ctx context.Context, ids []uint) (map[uint]string, error) {
	return organization.NewScopeReader(adapter.fixture.organizations, organization.NewHierarchy(adapter.fixture.organizations)).OrganizationNames(ctx, ids)
}

func TestListAuthorizationRisksAggregatesRulesAndUsesStableOrdering(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()
	admin := domain.Role{Name: "Admin", Code: "admin", Status: 1, ScopeLevel: domain.ScopeLevelGlobal}
	disabledMenuRole := domain.Role{Name: "Disabled menu", Code: "disabled-menu", Status: 1, ScopeLevel: domain.ScopeLevelScoped}
	missingPermRole := domain.Role{Name: "Missing permission", Code: "missing-permission", Status: 1, ScopeLevel: domain.ScopeLevelScoped}
	usedNoPermRole := domain.Role{Name: "Used without permission", Code: "used-without-permission", Status: 1, ScopeLevel: domain.ScopeLevelScoped}
	for _, role := range []*domain.Role{&admin, &disabledMenuRole, &missingPermRole, &usedNoPermRole} {
		if err := fixture.repository.CreateRole(ctx, role); err != nil {
			t.Fatalf("create role %s: %v", role.Code, err)
		}
	}
	grantFixtureRolePermissions(t, fixture, admin.ID, "admin.read")
	grantFixtureRolePermissions(t, fixture, disabledMenuRole.ID, "menu.read")
	if err := addFixtureBinding(ctx, fixture.repository, 1, admin.ID, domain.BindingGlobal, 0); err != nil {
		t.Fatalf("assign admin role: %v", err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 10, disabledMenuRole.ID, domain.BindingSelf, 0); err != nil {
		t.Fatalf("assign disabledMenuRole: %v", err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 10, missingPermRole.ID, domain.BindingSelf, 0); err != nil {
		t.Fatalf("assign missingPermRole: %v", err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 12, usedNoPermRole.ID, domain.BindingSelf, 0); err != nil {
		t.Fatalf("assign usedNoPermRole: %v", err)
	}
	fixture.users[1] = identitydomain.DirectoryUser{ID: 1, Username: "admin", Status: 1}
	fixture.users[10] = identitydomain.DirectoryUser{ID: 10, Username: "operator", Status: 1}
	fixture.users[11] = identitydomain.DirectoryUser{ID: 11, Username: "unassigned", Status: 1}
	fixture.users[12] = identitydomain.DirectoryUser{ID: 12, Username: "assigned", Status: 1}

	nav := overviewNavigationFake{
		assignments: []application.OverviewRoleMenuAssignment{
			{RoleID: disabledMenuRole.ID, MenuID: 20},
			{RoleID: missingPermRole.ID, MenuID: 21},
		},
		menus: []application.AuthorizationOverviewMenuFact{
			{ID: 20, Name: "Disabled", Status: 0, PermissionCode: ""},
			{ID: 21, Name: "Requires permission", Status: 1, PermissionCode: "missing.read"},
			{ID: 99, Name: "Unused menu", Status: 0, PermissionCode: "unused.read"},
		},
	}
	orgs := overviewOrganizationFake{
		organizations: []application.OverviewOrganizationSummary{
			{ID: 100, Name: "North"},
			{ID: 101, Name: "South"},
		},
		memberships: []application.OverviewUserOrganizationFact{
			{UserID: 1, OrganizationID: 100},
			{UserID: 10, OrganizationID: 100},
			{UserID: 11, OrganizationID: 101},
			{UserID: 12, OrganizationID: 101},
		},
	}
	service := newOverviewService(fixture, nav, orgs)

	page, err := service.ListAuthorizationRisks(ctx, 1, application.AuthorizationRiskListRequest{Page: 1, Size: 20})
	if err != nil {
		t.Fatalf("list authorization risks: %v", err)
	}
	if page.Total != 4 || len(page.List) != 4 || page.Page != 1 || page.Size != 20 {
		t.Fatalf("risk page = %#v", page)
	}
	if got := page.List[0]; got.Resource != "role" || got.ResourceID != disabledMenuRole.ID || got.IssueCount != 1 || len(got.IssueKinds) != 1 || got.IssueKinds[0] != application.RiskKindDisabledAssignedMenu {
		t.Fatalf("first risk = %#v", got)
	}
	if got := page.List[1]; got.Resource != "role" || got.ResourceID != missingPermRole.ID || got.IssueKinds[0] != application.RiskKindMissingMenuPermission {
		t.Fatalf("second risk = %#v", got)
	}
	if got := page.List[2]; got.Resource != "role" || got.ResourceID != usedNoPermRole.ID || got.IssueKinds[0] != application.RiskKindUsedRoleWithoutPermissions {
		t.Fatalf("third risk = %#v", got)
	}
	if got := page.List[3]; got.Resource != "user" || got.ResourceID != 11 || got.IssueKinds[0] != application.RiskKindManagedUserWithoutRole {
		t.Fatalf("fourth risk = %#v", got)
	}
	if page.Scope.ScopeMode != "global" || page.Scope.OrganizationCount != 2 {
		t.Fatalf("overview scope = %#v", page.Scope)
	}
}

func TestGetAuthorizationOverviewReturnsSummaryTopTenAndEmptySafeArrays(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()
	admin := domain.Role{Name: "Admin", Code: "admin", Status: 1, ScopeLevel: domain.ScopeLevelGlobal}
	if err := fixture.repository.CreateRole(ctx, &admin); err != nil {
		t.Fatalf("create admin role: %v", err)
	}
	grantFixtureRolePermissions(t, fixture, admin.ID, "admin.read")
	if err := addFixtureBinding(ctx, fixture.repository, 1, admin.ID, domain.BindingGlobal, 0); err != nil {
		t.Fatalf("assign admin role: %v", err)
	}
	fixture.users[1] = identitydomain.DirectoryUser{ID: 1, Username: "admin", Status: 1}
	for index := range 12 {
		id := uint(index + 10)
		fixture.users[id] = identitydomain.DirectoryUser{ID: id, Username: "user", Status: 1}
	}
	orgs := overviewOrganizationFake{
		organizations: []application.OverviewOrganizationSummary{{ID: 1, Name: "HQ"}},
	}
	service := newOverviewService(fixture, overviewNavigationFake{}, orgs)

	overview, err := service.GetAuthorizationOverview(ctx, 1)
	if err != nil {
		t.Fatalf("get authorization overview: %v", err)
	}
	if overview.Summary.Roles.Total != 1 || overview.Summary.Roles.Enabled != 1 || overview.Summary.Roles.Used != 1 {
		t.Fatalf("role summary = %#v", overview.Summary.Roles)
	}
	if overview.Summary.Users.Total != 13 || overview.Summary.Users.Enabled != 13 || overview.Summary.Users.WithoutRole != 12 {
		t.Fatalf("user summary = %#v", overview.Summary.Users)
	}
	if overview.Risks.Total != 12 || len(overview.Risks.Items) != 10 || overview.Risks.Limit != 10 || !overview.Risks.HasMore {
		t.Fatalf("overview risks = %#v", overview.Risks)
	}
	if overview.Risks.Items[0].IssueKinds == nil || overview.Risks.Items[0].SessionPolicy.RevalidateOnNextRequest != true {
		t.Fatalf("overview risk policy = %#v", overview.Risks.Items[0])
	}
	if overview.Scope.ScopeMode != "global" || overview.Scope.OrganizationCount != 1 {
		t.Fatalf("overview scope = %#v", overview.Scope)
	}

	page, err := service.ListAuthorizationRisks(ctx, 1, application.AuthorizationRiskListRequest{Page: 1, Size: 10})
	if err != nil {
		t.Fatalf("list authorization risks: %v", err)
	}
	if page.Scope.ScopeMode != overview.Scope.ScopeMode || page.Scope.OrganizationCount != overview.Scope.OrganizationCount {
		t.Fatalf("risk page scope = %#v, overview scope = %#v", page.Scope, overview.Scope)
	}

	cleanFixture := newAuthorizationFixture(t)
	cleanAdmin := domain.Role{Name: "Admin", Code: "admin", Status: 1, ScopeLevel: domain.ScopeLevelGlobal}
	if err := cleanFixture.repository.CreateRole(ctx, &cleanAdmin); err != nil {
		t.Fatalf("create clean admin role: %v", err)
	}
	grantFixtureRolePermissions(t, cleanFixture, cleanAdmin.ID, "admin.read")
	if err := addFixtureBinding(ctx, cleanFixture.repository, 1, cleanAdmin.ID, domain.BindingGlobal, 0); err != nil {
		t.Fatalf("assign clean admin role: %v", err)
	}
	cleanFixture.users[1] = identitydomain.DirectoryUser{ID: 1, Username: "admin", Status: 1}
	emptyService := newOverviewService(cleanFixture, overviewNavigationFake{}, overviewOrganizationFake{})
	empty, err := emptyService.ListAuthorizationRisks(ctx, 1, application.AuthorizationRiskListRequest{Page: 1, Size: 10})
	if err != nil {
		t.Fatalf("list empty authorization risks: %v", err)
	}
	if empty.List == nil || len(empty.List) != 0 || empty.Total != 0 {
		t.Fatalf("empty risk page = %#v", empty)
	}
}

func TestListAuthorizationRisksValidatesAndFilters(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()
	admin := domain.Role{Name: "Admin", Code: "admin", Status: 1, ScopeLevel: domain.ScopeLevelGlobal}
	missing := domain.Role{Name: "Missing permission", Code: "missing-permission", Status: 1, ScopeLevel: domain.ScopeLevelScoped}
	for _, role := range []*domain.Role{&admin, &missing} {
		if err := fixture.repository.CreateRole(ctx, role); err != nil {
			t.Fatalf("create role %s: %v", role.Code, err)
		}
	}
	grantFixtureRolePermissions(t, fixture, admin.ID, "admin.read")
	if err := addFixtureBinding(ctx, fixture.repository, 1, admin.ID, domain.BindingGlobal, 0); err != nil {
		t.Fatalf("assign admin role: %v", err)
	}
	if err := addFixtureBinding(ctx, fixture.repository, 10, missing.ID, domain.BindingSelf, 0); err != nil {
		t.Fatalf("assign missing role: %v", err)
	}
	fixture.users[1] = identitydomain.DirectoryUser{ID: 1, Username: "admin", Status: 1}
	fixture.users[10] = identitydomain.DirectoryUser{ID: 10, Username: "operator", Status: 1}
	nav := overviewNavigationFake{
		assignments: []application.OverviewRoleMenuAssignment{{RoleID: missing.ID, MenuID: 20}},
		menus:       []application.AuthorizationOverviewMenuFact{{ID: 20, Name: "Users", Status: 1, PermissionCode: "users.read"}},
	}
	service := newOverviewService(fixture, nav, overviewOrganizationFake{})

	filtered, err := service.ListAuthorizationRisks(ctx, 1, application.AuthorizationRiskListRequest{Page: 1, Size: 10, Kind: application.RiskKindMissingMenuPermission, Resource: application.RiskResourceRole, Keyword: "Missing"})
	if err != nil {
		t.Fatalf("filter authorization risks: %v", err)
	}
	if filtered.Total != 1 || len(filtered.List) != 1 || filtered.List[0].ResourceID != missing.ID {
		t.Fatalf("filtered risks = %#v", filtered)
	}
	for _, request := range []application.AuthorizationRiskListRequest{{Page: 0, Size: 10}, {Page: 1, Size: 0}, {Page: 1, Size: 101}, {Page: 1, Size: 10, Kind: "unknown"}, {Page: 1, Size: 10, Resource: "permission"}} {
		if _, err := service.ListAuthorizationRisks(ctx, 1, request); err == nil {
			t.Fatalf("invalid risk request accepted: %#v", request)
		}
	}
}

type countingGORMLogger struct {
	logger.Interface
	mu     sync.Mutex
	traces int
}

func (l *countingGORMLogger) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	l.mu.Lock()
	l.traces++
	l.mu.Unlock()
	l.Interface.Trace(ctx, begin, fc, err)
}

func (l *countingGORMLogger) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.traces
}

type sqliteOverviewNavAdapter struct{ repository *navigation.GORMRepository }

func (adapter sqliteOverviewNavAdapter) RoleMenuAssignments(ctx context.Context, roleIDs []uint) ([]application.OverviewRoleMenuAssignment, error) {
	rows, err := adapter.repository.RoleMenuAssignments(ctx, roleIDs)
	if err != nil {
		return nil, err
	}
	result := make([]application.OverviewRoleMenuAssignment, len(rows))
	for index, row := range rows {
		result[index] = application.OverviewRoleMenuAssignment{RoleID: row.RoleID, MenuID: row.MenuID}
	}
	return result, nil
}

func (adapter sqliteOverviewNavAdapter) ListMenus(ctx context.Context) ([]application.AuthorizationOverviewMenuFact, error) {
	rows, err := adapter.repository.ListMenus(ctx, false)
	if err != nil {
		return nil, err
	}
	result := make([]application.AuthorizationOverviewMenuFact, len(rows))
	for index, row := range rows {
		result[index] = application.AuthorizationOverviewMenuFact{ID: row.ID, Name: row.Name, Status: row.Status, PermissionCode: row.PermissionCode}
	}
	return result, nil
}

type sqliteOverviewOrgAdapter struct{ scope organization.ScopeReader }

func (adapter sqliteOverviewOrgAdapter) AllOrganizations(ctx context.Context) ([]application.OverviewOrganizationSummary, error) {
	rows, err := adapter.scope.AllOrganizationSummaries(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]application.OverviewOrganizationSummary, len(rows))
	for index, row := range rows {
		result[index] = application.OverviewOrganizationSummary{ID: row.ID, ParentID: row.ParentID, Name: row.Name}
	}
	return result, nil
}

func (adapter sqliteOverviewOrgAdapter) OrganizationsByIDs(ctx context.Context, ids []uint) ([]application.OverviewOrganizationSummary, error) {
	rows, err := adapter.scope.OrganizationSummaries(ctx, ids)
	if err != nil {
		return nil, err
	}
	result := make([]application.OverviewOrganizationSummary, len(rows))
	for index, row := range rows {
		result[index] = application.OverviewOrganizationSummary{ID: row.ID, ParentID: row.ParentID, Name: row.Name}
	}
	return result, nil
}

func (adapter sqliteOverviewOrgAdapter) UserOrganizationFacts(ctx context.Context, userIDs []uint) ([]application.OverviewUserOrganizationFact, error) {
	rows, err := adapter.scope.UserOrganizationFacts(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	result := make([]application.OverviewUserOrganizationFact, len(rows))
	for index, row := range rows {
		result[index] = application.OverviewUserOrganizationFact{UserID: row.UserID, OrganizationID: row.OrganizationID}
	}
	return result, nil
}

func TestAuthorizationOverviewUsesFixedBatchQueries(t *testing.T) {
	measureQueries := func(datasetSize int) int {
		t.Helper()
		db := testutil.OpenIsolatedSQLite(t)
		if err := db.AutoMigrate(append(append(authgorm.Models(), navigation.Models()...), organization.Models()...)...); err != nil {
			t.Fatalf("migrate overview fixture: %v", err)
		}
		units := make([]organization.Unit, datasetSize)
		for index := range units {
			code := "org-" + string(rune('a'+index%26)) + string(rune('0'+index/26))
			units[index] = organization.Unit{Name: "Org-" + code, Code: code, Status: 1}
		}
		if err := db.Create(&units).Error; err != nil {
			t.Fatalf("create organizations: %v", err)
		}
		roles := make([]authgorm.Role, datasetSize)
		users := make(fixtureUserDirectory, datasetSize)
		for index := range roles {
			code := "role-" + string(rune('a'+index%26)) + string(rune('0'+index/26))
			level := string(domain.ScopeLevelScoped)
			if index == 0 {
				code = "admin"
				level = string(domain.ScopeLevelGlobal)
			}
			roles[index] = authgorm.Role{Name: "Role-" + code, Code: code, Status: 1, ScopeLevel: level}
			id := uint(index + 1)
			users[id] = identitydomain.DirectoryUser{ID: id, Username: "user", Status: 1}
		}
		if err := db.Create(&roles).Error; err != nil {
			t.Fatalf("create roles: %v", err)
		}
		assignments := make([]authgorm.UserRoleBinding, len(roles))
		for index := range roles {
			if index == 0 {
				assignments[index] = authgorm.UserRoleBinding{UserID: 1, RoleID: roles[0].ID, ScopeType: string(domain.BindingGlobal)}
				continue
			}
			assignments[index] = authgorm.UserRoleBinding{UserID: uint(index + 1), RoleID: roles[index].ID, ScopeType: string(domain.BindingOrgTree), OrganizationID: units[index].ID}
		}
		if err := db.Create(&assignments).Error; err != nil {
			t.Fatalf("create role assignments: %v", err)
		}
		counter := &countingGORMLogger{Interface: logger.New(log.New(io.Discard, "", 0), logger.Config{LogLevel: logger.Silent})}
		countedDB := db.Session(&gorm.Session{Logger: counter})
		orgRepo := organization.NewGORMRepository(countedDB)
		orgScope := organization.NewScopeReader(orgRepo, organization.NewHierarchy(orgRepo))
		navRepo := navigation.NewGORMRepository(countedDB)
		service := application.NewService(
			authgorm.NewRepository(countedDB),
			platformdatabase.NewTransactionRunner(countedDB),
			orgScope,
			users,
			authgorm.NewAccessVersions(countedDB),
			sqliteOverviewNavAdapter{repository: navRepo},
			sqliteOverviewOrgAdapter{scope: orgScope},
			users,
			navRepo,
		)
		if _, err := service.GetAuthorizationOverview(context.Background(), 1); err != nil {
			t.Fatalf("GetAuthorizationOverview() error = %v", err)
		}
		return counter.count()
	}

	smallCount := measureQueries(5)
	largeCount := measureQueries(30)
	if smallCount == 0 || smallCount != largeCount {
		t.Fatalf("overview query count scaled with dataset size: small(5)=%d large(30)=%d", smallCount, largeCount)
	}
}
