package app

import (
	"context"

	authapplication "admin/internal/authorization/application"
	"admin/internal/navigation"
	"admin/internal/organization"
)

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
