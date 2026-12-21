package app

import (
	authgorm "admin/internal/authorization/adapters/gorm"
	authapplication "admin/internal/authorization/application"
	authdomain "admin/internal/authorization/domain"
	identityapplication "admin/internal/identity/application"
	"admin/internal/organization"
	platformdatabase "admin/internal/platform/database"
	"admin/internal/routecatalog"
	"context"
)

type organizationComposition struct {
	routes      []routecatalog.Descriptor
	memberships *organization.UserMembershipService
}

func newOrgComposition(resources Resources, visibility organization.VisibilityProvider, users organization.UserDirectory, authorization *authapplication.Service, managedUsers identityapplication.UserManagementReader) organizationComposition {
	repository := organization.NewGORMRepository(resources.DB)
	hierarchy := organization.NewHierarchy(repository)
	versions := authgorm.NewAccessVersions(resources.DB)
	transactions := platformdatabase.NewTransactionRunner(resources.DB)
	policy := organizationUserPolicy{authorization: authorization, users: managedUsers}
	dependencies := organizationHierarchyDependencies{authorization: authorization}
	service := organization.NewService(repository, hierarchy, visibility, users, versions, transactions, policy, dependencies, dependencies)
	memberships := organization.NewUserMembershipService(repository, visibility, policy, versions, transactions)
	routes := append(organization.Routes(service), organization.UserMembershipRoutes(memberships)...)
	return organizationComposition{routes: routes, memberships: memberships}
}

type organizationHierarchyDependencies struct {
	authorization *authapplication.Service
}

func (reader organizationHierarchyDependencies) LockOrgRefs(ctx context.Context, operatorID, organizationID uint, memberIDs []uint) (bool, error) {
	referenced, err := reader.authorization.LockOrgRefs(ctx, operatorID, organizationID, memberIDs)
	if code, ok := authapplication.CodeOf(err); ok && code == authapplication.CodeConflict {
		return false, organization.NewError(organization.CodeConflict, err)
	}
	return referenced, err
}

func (reader organizationHierarchyDependencies) DependentUserIDs(ctx context.Context, roots []uint) ([]uint, error) {
	userIDs, err := reader.authorization.DependentUserIDs(ctx, roots)
	if code, ok := authapplication.CodeOf(err); ok && code == authapplication.CodeConflict {
		return nil, organization.NewError(organization.CodeConflict, err)
	}
	return userIDs, err
}

type organizationUserPolicy struct {
	authorization *authapplication.Service
	users         identityapplication.UserManagementReader
}

func (policy organizationUserPolicy) ManagedUsers(ctx context.Context, operatorID uint, permCode string, userIDs []uint) (map[uint]organization.ManagedUser, error) {
	if len(userIDs) == 0 {
		return nil, nil
	}
	protected, err := policy.authorization.ProtectedUserIDs(ctx, append(append([]uint{}, userIDs...), operatorID))
	if err != nil {
		return nil, err
	}
	users, err := policy.users.ManagementUsersByIDs(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	scope, err := policy.authorization.ResolveUserManageScope(ctx, authdomain.Principal{UserID: operatorID}, permCode)
	if err != nil {
		return nil, err
	}
	facts := make(map[uint]organization.ManagedUser, len(users))
	for _, user := range users {
		facts[user.ID] = organization.ManagedUser{Exists: true, Deleted: user.Deleted, Visible: scope.All}
	}
	for _, userID := range scope.UserIDs {
		if user, exists := facts[userID]; exists {
			user.Visible = true
			facts[userID] = user
		}
	}
	for _, userID := range protected {
		if user, exists := facts[userID]; exists {
			user.Protected = true
			facts[userID] = user
		}
	}
	return facts, nil
}

type identityOrganizationReader struct {
	memberships *organization.UserMembershipService
}

func (reader identityOrganizationReader) UserOrganizations(ctx context.Context, operatorID uint, viewPermCode string, userIDs []uint) ([]identityapplication.UserOrganizationFact, error) {
	facts, err := reader.memberships.UserOrganizations(ctx, operatorID, viewPermCode, userIDs)
	if err != nil {
		return nil, err
	}
	result := make([]identityapplication.UserOrganizationFact, len(facts))
	for index, fact := range facts {
		result[index] = identityapplication.UserOrganizationFact{UserID: fact.UserID, ID: fact.OrganizationID, Name: fact.Name, Manageable: fact.Manageable}
	}
	return result, nil
}

func (reader identityOrganizationReader) ClearUserOrganizations(ctx context.Context, userID uint) error {
	return reader.memberships.ClearUserOrganizations(ctx, userID)
}

var _ identityapplication.AdminOrganizationReader = identityOrganizationReader{}
var _ identityapplication.UserOrganizationCleaner = identityOrganizationReader{}

var _ organization.UserDirectory = (*identityapplication.DirectoryService)(nil)
