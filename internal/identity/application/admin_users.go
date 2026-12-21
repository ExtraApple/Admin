package application

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"admin/internal/identity/domain"
)

const (
	PermUsersList     = "admin.users.get"
	PermUserGet       = "admin.users.id.get"
	PermUsersDeleted  = "admin.deleted-users.get"
	PermUserCreate    = "admin.users.post"
	PermUserUpdate    = "admin.users.id.put"
	PermUserDelete    = "admin.users.id.delete"
	PermUserStatus    = "admin.users.id.status.put"
	PermUserKick      = "admin.users.id.kick.put"
	PermUserRestore   = "admin.users.id.restore.post"
	PermUserAnonymize = "admin.users.id.anonymize.post"
)

type UserFilter struct {
	Keyword string
	Status  *int
}

type UserRoleBindingFact struct {
	UserID           uint
	RoleID           uint
	RoleCode         string
	RoleName         string
	RoleStatus       int
	RoleScopeLevel   string
	ScopeType        string
	OrganizationID   uint
	OrganizationName string
	Manageable       bool
}

type UserBindingMeta struct {
	HasUnmanaged bool
	Protected    bool
}

type UserBindingsFact struct {
	Bindings []UserRoleBindingFact
	Meta     map[uint]UserBindingMeta
}

type UserOrganizationFact struct {
	UserID     uint
	ID         uint
	Name       string
	Manageable bool
}

type RoleBindingSummary struct {
	RoleID           uint   `json:"role_id"`
	RoleCode         string `json:"role_code"`
	RoleName         string `json:"role_name"`
	RoleStatus       int    `json:"role_status"`
	RoleScopeLevel   string `json:"role_scope_level"`
	ScopeType        string `json:"scope_type"`
	OrganizationID   uint   `json:"organization_id"`
	OrganizationName string `json:"organization_name"`
	Manageable       bool   `json:"manageable"`
}

type OrganizationSummary struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

type AdminUser struct {
	ID                        uint                  `json:"id"`
	Username                  string                `json:"username"`
	Nickname                  string                `json:"nickname"`
	Avatar                    string                `json:"avatar"`
	Email                     string                `json:"email"`
	Status                    int                   `json:"status"`
	RoleBindings              []RoleBindingSummary  `json:"role_bindings"`
	HasUnmanagedRoleBindings  bool                  `json:"has_unmanaged_role_bindings"`
	Protected                 bool                  `json:"protected"`
	Organizations             []OrganizationSummary `json:"organizations"`
	HasUnmanagedOrganizations bool                  `json:"has_unmanaged_organizations"`
	AccessVersion             int                   `json:"access_version"`
}

type AdminUserPage struct {
	List  []AdminUser `json:"list"`
	Total int64       `json:"total"`
	Page  int         `json:"page"`
	Size  int         `json:"size"`
}

type DeletedAdminUser struct {
	ID            uint                  `json:"id"`
	Username      string                `json:"username"`
	Nickname      string                `json:"nickname"`
	Avatar        string                `json:"avatar"`
	Email         string                `json:"email"`
	Status        int                   `json:"status"`
	DeletedAt     time.Time             `json:"deleted_at"`
	Protected     bool                  `json:"protected"`
	RoleBindings  []RoleBindingSummary  `json:"role_bindings"`
	Organizations []OrganizationSummary `json:"organizations"`
	AccessVersion int                   `json:"access_version"`
}

type DeletedAdminUserPage struct {
	List  []DeletedAdminUser `json:"list"`
	Total int64              `json:"total"`
	Page  int                `json:"page"`
	Size  int                `json:"size"`
}

// AdminAuthorizationReader returns batch authorization facts, never legacy users.role.
type AdminAuthorizationReader interface {
	UserScope(context.Context, uint, string) (domain.UserScope, error)
	UserBindings(context.Context, uint, string, []uint) (UserBindingsFact, error)
	EnsureVersions(context.Context, []uint) (map[uint]int, error)
}

type AdminOrganizationReader interface {
	UserOrganizations(context.Context, uint, string, []uint) ([]UserOrganizationFact, error)
}

type AdminUserRepository interface {
	FindByID(context.Context, uint) (domain.User, error)
	List(context.Context, int, int, domain.UserScope, UserFilter) ([]domain.User, int64, error)
	ListDeleted(context.Context, int, int, string) ([]domain.User, int64, error)
}

// AdminUserService owns the safe administrative read model separately from self-service writes.
type AdminUserService struct {
	users         AdminUserRepository
	authorization AdminAuthorizationReader
	organizations AdminOrganizationReader
	transactions  TransactionRunner
}

func NewAdminUserService(users AdminUserRepository, authorization AdminAuthorizationReader, organizations AdminOrganizationReader, transactions TransactionRunner) *AdminUserService {
	return &AdminUserService{users: users, authorization: authorization, organizations: organizations, transactions: transactions}
}

func (service *AdminUserService) List(ctx context.Context, operatorID uint, page, size int, filter UserFilter) (AdminUserPage, error) {
	page, size = normalizeUserPage(page, size)
	filter.Keyword = strings.TrimSpace(filter.Keyword)
	if filter.Status != nil && *filter.Status != 0 && *filter.Status != 1 {
		return AdminUserPage{}, NewError(CodeValidationInvalid, nil)
	}
	scope, err := service.authorization.UserScope(ctx, operatorID, PermUsersList)
	if err != nil {
		return AdminUserPage{}, NewError(CodeInternalError, err)
	}
	users, total, err := service.users.List(ctx, (page-1)*size, size, scope, filter)
	if err != nil {
		return AdminUserPage{}, NewError(CodeInternalError, err)
	}
	result, err := service.project(ctx, operatorID, PermUsersList, users)
	if err != nil {
		return AdminUserPage{}, err
	}
	return AdminUserPage{List: result, Total: total, Page: page, Size: size}, nil
}

func (service *AdminUserService) Get(ctx context.Context, operatorID, targetID uint) (AdminUser, error) {
	scope, err := service.authorization.UserScope(ctx, operatorID, PermUserGet)
	if err != nil {
		return AdminUser{}, NewError(CodeInternalError, err)
	}
	if !scope.All && !containsUserID(scope.UserIDs, targetID) {
		return AdminUser{}, NewError(CodePermissionDenied, nil)
	}
	user, err := service.users.FindByID(ctx, targetID)
	if errors.Is(err, ErrUserNotFound) {
		return AdminUser{}, NewError(CodeUserNotFound, err)
	}
	if err != nil {
		return AdminUser{}, NewError(CodeInternalError, err)
	}
	result, err := service.project(ctx, operatorID, PermUserGet, []domain.User{user})
	if err != nil {
		return AdminUser{}, err
	}
	return result[0], nil
}

func (service *AdminUserService) ProjectUser(ctx context.Context, operatorID uint, viewPermCode string, user domain.User) (AdminUser, error) {
	result, err := service.project(ctx, operatorID, viewPermCode, []domain.User{user})
	if err != nil {
		return AdminUser{}, err
	}
	return result[0], nil
}

func (service *AdminUserService) ListDeleted(ctx context.Context, operatorID uint, page, size int, keyword string) (DeletedAdminUserPage, error) {
	if operatorID == 0 {
		return DeletedAdminUserPage{}, NewError(CodePermissionDenied, nil)
	}
	page, size = normalizeUserPage(page, size)
	keyword = strings.TrimSpace(keyword)
	scope, err := service.authorization.UserScope(ctx, operatorID, PermUsersDeleted)
	if err != nil {
		return DeletedAdminUserPage{}, NewError(CodeInternalError, err)
	}
	if !scope.All {
		return DeletedAdminUserPage{}, NewError(CodePermissionDenied, nil)
	}
	users, total, err := service.users.ListDeleted(ctx, (page-1)*size, size, keyword)
	if err != nil {
		return DeletedAdminUserPage{}, NewError(CodeInternalError, err)
	}
	result, err := service.projectDeleted(ctx, operatorID, PermUsersDeleted, users)
	if err != nil {
		return DeletedAdminUserPage{}, err
	}
	return DeletedAdminUserPage{List: result, Total: total, Page: page, Size: size}, nil
}

func (service *AdminUserService) projectDeleted(ctx context.Context, operatorID uint, viewPermCode string, users []domain.User) ([]DeletedAdminUser, error) {
	result := make([]DeletedAdminUser, len(users))
	if len(users) == 0 {
		return result, nil
	}
	ids := make([]uint, len(users))
	indexes := make(map[uint]int, len(users))
	for index, user := range users {
		ids[index] = user.ID
		indexes[user.ID] = index
		var deletedAt time.Time
		if user.DeletedAt != nil {
			deletedAt = user.DeletedAt.UTC()
		}
		result[index] = DeletedAdminUser{
			ID:            user.ID,
			Username:      user.Username,
			Nickname:      user.Nickname,
			Avatar:        "/api/avatars/default",
			Email:         user.Email,
			Status:        user.Status,
			DeletedAt:     deletedAt,
			RoleBindings:  []RoleBindingSummary{},
			Organizations: []OrganizationSummary{},
		}
	}
	err := service.transactions.Run(ctx, func(tx context.Context) error {
		versions, err := service.authorization.EnsureVersions(tx, ids)
		if err != nil {
			return err
		}
		bindingsFact, err := service.authorization.UserBindings(tx, operatorID, viewPermCode, ids)
		if err != nil {
			return err
		}
		organizations, err := service.organizations.UserOrganizations(tx, operatorID, viewPermCode, ids)
		if err != nil {
			return err
		}
		for id, index := range indexes {
			version := versions[id]
			if version < 1 {
				return NewError(CodeInternalError, nil)
			}
			result[index].AccessVersion = version
			if meta, ok := bindingsFact.Meta[id]; ok {
				result[index].Protected = meta.Protected
			}
		}
		for _, binding := range bindingsFact.Bindings {
			if index, ok := indexes[binding.UserID]; ok {
				result[index].RoleBindings = append(result[index].RoleBindings, bindingSummaryOf(binding))
				if binding.RoleCode == "admin" {
					result[index].Protected = true
				}
			}
		}
		for _, org := range organizations {
			if index, ok := indexes[org.UserID]; ok && org.Manageable {
				result[index].Organizations = append(result[index].Organizations, OrganizationSummary{ID: org.ID, Name: org.Name})
			}
		}
		return nil
	})
	if err != nil {
		return nil, NewError(CodeInternalError, err)
	}
	return result, nil
}

func (service *AdminUserService) project(ctx context.Context, operatorID uint, viewPermCode string, users []domain.User) ([]AdminUser, error) {
	result := make([]AdminUser, len(users))
	if len(users) == 0 {
		return result, nil
	}
	ids := make([]uint, len(users))
	indexes := make(map[uint]int, len(users))
	for index, user := range users {
		ids[index] = user.ID
		indexes[user.ID] = index
		avatar := "/api/avatars/default"
		if _, trusted := domain.TrustedAvatarObjectName(user, user.ID); trusted {
			avatar = "/api/avatars/" + strconv.FormatUint(uint64(user.ID), 10)
		}
		result[index] = AdminUser{
			ID:            user.ID,
			Username:      user.Username,
			Nickname:      user.Nickname,
			Avatar:        avatar,
			Email:         user.Email,
			Status:        user.Status,
			RoleBindings:  []RoleBindingSummary{},
			Organizations: []OrganizationSummary{},
		}
	}
	err := service.transactions.Run(ctx, func(tx context.Context) error {
		versions, err := service.authorization.EnsureVersions(tx, ids)
		if err != nil {
			return err
		}
		bindingsFact, err := service.authorization.UserBindings(tx, operatorID, viewPermCode, ids)
		if err != nil {
			return err
		}
		organizations, err := service.organizations.UserOrganizations(tx, operatorID, viewPermCode, ids)
		if err != nil {
			return err
		}
		for id, index := range indexes {
			version := versions[id]
			if version < 1 {
				return NewError(CodeInternalError, nil)
			}
			result[index].AccessVersion = version
			if meta, ok := bindingsFact.Meta[id]; ok {
				result[index].HasUnmanagedRoleBindings = meta.HasUnmanaged
				result[index].Protected = meta.Protected
			}
		}
		for _, binding := range bindingsFact.Bindings {
			if index, ok := indexes[binding.UserID]; ok {
				result[index].RoleBindings = append(result[index].RoleBindings, bindingSummaryOf(binding))
			}
		}
		for _, org := range organizations {
			if index, ok := indexes[org.UserID]; ok {
				if org.Manageable {
					result[index].Organizations = append(result[index].Organizations, OrganizationSummary{ID: org.ID, Name: org.Name})
				} else {
					result[index].HasUnmanagedOrganizations = true
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, NewError(CodeInternalError, err)
	}
	return result, nil
}

func bindingSummaryOf(fact UserRoleBindingFact) RoleBindingSummary {
	return RoleBindingSummary{
		RoleID:           fact.RoleID,
		RoleCode:         fact.RoleCode,
		RoleName:         fact.RoleName,
		RoleStatus:       fact.RoleStatus,
		RoleScopeLevel:   fact.RoleScopeLevel,
		ScopeType:        fact.ScopeType,
		OrganizationID:   fact.OrganizationID,
		OrganizationName: fact.OrganizationName,
		Manageable:       fact.Manageable,
	}
}
