package app

import (
	"context"

	authgorm "admin/internal/authorization/adapters/gorm"
	authhttp "admin/internal/authorization/adapters/http"
	authapplication "admin/internal/authorization/application"
	authdomain "admin/internal/authorization/domain"
	identityapplication "admin/internal/identity/application"
	"admin/internal/navigation"
	"admin/internal/organization"
	platformdatabase "admin/internal/platform/database"
	"admin/internal/routecatalog"
)

func newAuthorizationService(resources Resources, users authapplication.OverviewUserDirectory, managedUsers identityapplication.UserManagementReader) *authapplication.Service {
	repository := authgorm.NewRepository(resources.DB)
	organizationRepository := organization.NewGORMRepository(resources.DB)
	hierarchy := organization.NewHierarchy(organizationRepository)
	organizations := organization.NewScopeReader(organizationRepository, hierarchy)
	versions := authgorm.NewAccessVersions(resources.DB)
	navigationRepository := navigation.NewGORMRepository(resources.DB)
	return authapplication.NewService(
		repository,
		platformdatabase.NewTransactionRunner(resources.DB),
		organizations,
		users,
		versions,
		authorizationOverviewNavigationAdapter{repository: navigationRepository},
		authorizationOverviewOrganizationAdapter{scope: organizations},
		authorizationManagedUsers{reader: managedUsers},
		navigationRepository,
	)
}

type authorizationManagedUsers struct {
	reader identityapplication.UserManagementReader
}

func (adapter authorizationManagedUsers) ManagementUsersByIDs(ctx context.Context, userIDs []uint) ([]authapplication.ManagedUserFact, error) {
	records, err := adapter.reader.ManagementUsersByIDs(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	facts := make([]authapplication.ManagedUserFact, len(records))
	for index, record := range records {
		facts[index] = authapplication.ManagedUserFact{ID: record.ID, Deleted: record.Deleted}
	}
	return facts, nil
}

var _ authapplication.OverviewUserDirectory = (*identityapplication.DirectoryService)(nil)

func authorizationDescriptors(application *authapplication.Service, existing []routecatalog.Descriptor) []routecatalog.Descriptor {
	initial := authhttp.Routes(application, nil)
	facts := routeFacts(existing)
	facts = append(facts, routeFacts(initial)...)
	return authhttp.Routes(application, authorizationRouteSource{facts: facts})
}

type authorizationRouteSource struct {
	facts []authdomain.RouteFact
}

func (source authorizationRouteSource) Routes(context.Context) ([]authdomain.RouteFact, error) {
	return append([]authdomain.RouteFact(nil), source.facts...), nil
}

func routeFacts(descriptors []routecatalog.Descriptor) []authdomain.RouteFact {
	facts := make([]authdomain.RouteFact, 0, len(descriptors))
	for index := range descriptors {
		descriptor := &descriptors[index]
		if descriptor.Access != routecatalog.PermissionControlled {
			continue
		}
		facts = append(facts, authdomain.RouteFact{
			Method:         descriptor.Method,
			Path:           descriptor.Path,
			PermissionCode: descriptor.DefaultPermissionCode,
		})
	}
	return facts
}

type authorizationOrganizationVisibility struct {
	authorization *authapplication.Service
}

func (visibility authorizationOrganizationVisibility) Scope(ctx context.Context, operatorID uint, permCode string) (organization.OrganizationScope, error) {
	scope, err := visibility.authorization.ResolveOrgScope(ctx, authdomain.Principal{UserID: operatorID}, permCode)
	return organization.OrganizationScope{All: scope.All, OrganizationIDs: scope.OrganizationIDs}, err
}

func (visibility authorizationOrganizationVisibility) CurrentScope(ctx context.Context, operatorID uint, permCode string) (organization.OrganizationScope, error) {
	if _, err := visibility.authorization.ProtectedUserIDs(ctx, []uint{operatorID}); err != nil {
		return organization.OrganizationScope{}, err
	}
	scope, err := visibility.authorization.ResolveOrgManageScope(ctx, authdomain.Principal{UserID: operatorID}, permCode)
	return organization.OrganizationScope{All: scope.All, OrganizationIDs: scope.OrganizationIDs}, err
}

type authorizationOverviewNavigationAdapter struct {
	repository *navigation.GORMRepository
}

func (adapter authorizationOverviewNavigationAdapter) RoleMenuAssignments(ctx context.Context, roleIDs []uint) ([]authapplication.OverviewRoleMenuAssignment, error) {
	assignments, err := adapter.repository.RoleMenuAssignments(ctx, roleIDs)
	if err != nil {
		return nil, err
	}
	result := make([]authapplication.OverviewRoleMenuAssignment, len(assignments))
	for index, assignment := range assignments {
		result[index] = authapplication.OverviewRoleMenuAssignment{
			RoleID: assignment.RoleID,
			MenuID: assignment.MenuID,
		}
	}
	return result, nil
}

func (adapter authorizationOverviewNavigationAdapter) ListMenus(ctx context.Context) ([]authapplication.AuthorizationOverviewMenuFact, error) {
	menus, err := adapter.repository.ListMenus(ctx, false)
	if err != nil {
		return nil, err
	}
	result := make([]authapplication.AuthorizationOverviewMenuFact, len(menus))
	for index, menu := range menus {
		result[index] = authapplication.AuthorizationOverviewMenuFact{
			ID:             menu.ID,
			Name:           menu.Name,
			Status:         menu.Status,
			PermissionCode: menu.PermissionCode,
		}
	}
	return result, nil
}

type authorizationOverviewOrganizationAdapter struct {
	scope organization.ScopeReader
}

func (adapter authorizationOverviewOrganizationAdapter) AllOrganizations(ctx context.Context) ([]authapplication.OverviewOrganizationSummary, error) {
	summaries, err := adapter.scope.AllOrganizationSummaries(ctx)
	if err != nil {
		return nil, err
	}
	return overviewOrgSummaries(summaries), nil
}

func (adapter authorizationOverviewOrganizationAdapter) OrganizationsByIDs(ctx context.Context, ids []uint) ([]authapplication.OverviewOrganizationSummary, error) {
	summaries, err := adapter.scope.OrganizationSummaries(ctx, ids)
	if err != nil {
		return nil, err
	}
	return overviewOrgSummaries(summaries), nil
}

func (adapter authorizationOverviewOrganizationAdapter) UserOrganizationFacts(ctx context.Context, userIDs []uint) ([]authapplication.OverviewUserOrganizationFact, error) {
	facts, err := adapter.scope.UserOrganizationFacts(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	result := make([]authapplication.OverviewUserOrganizationFact, len(facts))
	for index, fact := range facts {
		result[index] = authapplication.OverviewUserOrganizationFact{
			UserID:         fact.UserID,
			OrganizationID: fact.OrganizationID,
		}
	}
	return result, nil
}

func overviewOrgSummaries(summaries []organization.OrganizationSummary) []authapplication.OverviewOrganizationSummary {
	result := make([]authapplication.OverviewOrganizationSummary, len(summaries))
	for index, summary := range summaries {
		result[index] = authapplication.OverviewOrganizationSummary{
			ID:       summary.ID,
			ParentID: summary.ParentID,
			Name:     summary.Name,
		}
	}
	return result
}

var _ authapplication.OverviewNavigationReader = authorizationOverviewNavigationAdapter{}
var _ authapplication.OverviewOrganizationReader = authorizationOverviewOrganizationAdapter{}
