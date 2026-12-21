package application

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"

	"admin/internal/authorization/domain"
	identitydomain "admin/internal/identity/domain"
)

const (
	PermUserRoleBindingsPut = "admin.users.id.role-bindings.put"
	PermRoleBindingsGet     = "admin.roles.id.bindings.get"
	PermAuthzOverviewGet    = "admin.authorization.overview.get"
	PermAuthzRisksGet       = "admin.authorization.risks.get"
)

var (
	ErrInvalidUser            = NewError(CodeInvalidUser, nil)
	ErrPermissionCodeNotFound = NewError(CodePermissionCodeAbsent, nil)
)

type Service struct {
	repository            Repository
	transactions          TransactionRunner
	organizations         OrganizationScopeReader
	users                 OverviewUserDirectory
	versions              AccessVersionStore
	overviewNavigation    OverviewNavigationReader
	overviewOrganizations OverviewOrganizationReader
	managedUsers          UserManagementReader
	roleMenus             RoleMenuLifecycle
}

func NewService(
	repository Repository,
	transactions TransactionRunner,
	organizations OrganizationScopeReader,
	users OverviewUserDirectory,
	versions AccessVersionStore,
	overviewNavigation OverviewNavigationReader,
	overviewOrganizations OverviewOrganizationReader,
	managedUsers UserManagementReader,
	roleMenus RoleMenuLifecycle,
) *Service {
	return &Service{
		repository:            repository,
		transactions:          transactions,
		organizations:         organizations,
		users:                 users,
		versions:              versions,
		overviewNavigation:    overviewNavigation,
		overviewOrganizations: overviewOrganizations,
		managedUsers:          managedUsers,
		roleMenus:             roleMenus,
	}
}

// EnsureAccessVersion initializes a user's authorization version without invalidating existing tokens.
func (service *Service) EnsureAccessVersion(ctx context.Context, userID uint) (int, error) {
	return service.versions.Ensure(ctx, userID)
}

type CreateRoleRequest struct {
	Name        string
	Code        string
	Description string
	Sort        int
	Status      int
	ScopeLevel  string
}

type UpdateRoleRequest struct {
	Name        *string
	Code        *string
	Description *string
	Sort        *int
	Status      *int
	ScopeLevel  *string
}

type RolePage struct {
	List  []domain.Role
	Total int64
	Page  int
	Size  int
}

type BindingInput struct {
	RoleID         uint
	ScopeType      string
	OrganizationID uint
}

type SetBindingsRequest struct {
	Bindings              []BindingInput
	ExpectedAccessVersion int
}

type RoleBindingItem struct {
	UserID           uint   `json:"user_id"`
	Username         string `json:"username"`
	Nickname         string `json:"nickname"`
	UserStatus       int    `json:"user_status"`
	ScopeType        string `json:"scope_type"`
	OrganizationID   uint   `json:"organization_id"`
	OrganizationName string `json:"organization_name"`
}

type RoleBindingsView struct {
	RoleID               uint              `json:"role_id"`
	BindingCount         int               `json:"binding_count"`
	UserCount            int               `json:"user_count"`
	HasUnmanagedBindings bool              `json:"has_unmanaged_bindings"`
	Bindings             []RoleBindingItem `json:"bindings"`
}

type UserBindingView struct {
	UserID           uint
	RoleID           uint
	RoleCode         string
	RoleName         string
	RoleStatus       int
	RoleScopeLevel   domain.ScopeLevel
	ScopeType        domain.BindingScope
	OrganizationID   uint
	OrganizationName string
	Manageable       bool
}

type UserBindingsMeta struct {
	HasUnmanaged bool
	Protected    bool
}

type UserBindingsView struct {
	Bindings []UserBindingView
	Meta     map[uint]UserBindingsMeta
}

func (service *Service) ListRoles(ctx context.Context, page, size int) (RolePage, error) {
	page, size = normalizePage(page, size)
	roles, total, err := service.repository.ListRoles(ctx, (page-1)*size, size)
	if err != nil {
		return RolePage{}, NewError(CodeInternalError, err)
	}
	return RolePage{List: roles, Total: total, Page: page, Size: size}, nil
}

func (service *Service) GetRole(ctx context.Context, roleID uint) (domain.Role, error) {
	role, err := service.repository.FindRole(ctx, roleID)
	if err != nil {
		return domain.Role{}, roleError(err)
	}
	return role, nil
}

func (service *Service) UserBindingViews(ctx context.Context, operatorID uint, viewPermCode string, userIDs []uint) (UserBindingsView, error) {
	ids := uniqueIDs(userIDs)
	meta := make(map[uint]UserBindingsMeta, len(ids))
	for _, id := range ids {
		meta[id] = UserBindingsMeta{}
	}
	if len(ids) == 0 {
		return UserBindingsView{Bindings: []UserBindingView{}, Meta: meta}, nil
	}
	readScope, err := service.ResolveOrgScope(ctx, domain.Principal{UserID: operatorID}, viewPermCode)
	if err != nil {
		return UserBindingsView{}, err
	}
	summaries, err := service.repository.UserBindingSummaries(ctx, ids)
	if err != nil {
		return UserBindingsView{}, NewError(CodeInternalError, err)
	}
	opBindings, err := service.repository.BindingsForUser(ctx, operatorID)
	if err != nil {
		return UserBindingsView{}, NewError(CodeInternalError, err)
	}
	roleIDs := make([]uint, 0, len(opBindings)+len(summaries))
	for _, binding := range opBindings {
		roleIDs = append(roleIDs, binding.Role.ID)
	}
	for _, summary := range summaries {
		roleIDs = append(roleIDs, summary.RoleID)
	}
	permFacts, err := service.repository.RolePermissionFacts(ctx, uniqueIDs(roleIDs))
	if err != nil {
		return UserBindingsView{}, NewError(CodeInternalError, err)
	}
	rolePerms := groupRolePerms(permFacts)
	opCtx, err := service.buildGrantCtx(ctx, opBindings, rolePerms)
	if err != nil {
		return UserBindingsView{}, err
	}
	hasPut := opCtx.isAdmin || opCtx.putScope.hasAny
	readOrgSet := idSet(readScope.OrganizationIDs)

	visibleOrgIDs := make([]uint, 0, len(summaries))
	visibleFlags := make([]bool, len(summaries))
	for index, summary := range summaries {
		visible := bindingVisible(readScope, readOrgSet, summary.ScopeType, summary.OrganizationID)
		visibleFlags[index] = visible
		if visible && summary.OrganizationID > 0 {
			visibleOrgIDs = append(visibleOrgIDs, summary.OrganizationID)
		}
	}
	orgNames := map[uint]string{}
	if len(visibleOrgIDs) > 0 && service.organizations != nil {
		orgNames, err = service.organizations.OrganizationNames(ctx, uniqueIDs(visibleOrgIDs))
		if err != nil {
			return UserBindingsView{}, NewError(CodeInternalError, err)
		}
	}
	views := make([]UserBindingView, 0, len(summaries))
	for index, summary := range summaries {
		userMeta := meta[summary.UserID]
		if domain.IsProtectedRole(summary.RoleCode) {
			userMeta.Protected = true
		}
		if !visibleFlags[index] {
			userMeta.HasUnmanaged = true
			meta[summary.UserID] = userMeta
			continue
		}
		manageable := false
		if hasPut {
			role := domain.Role{
				ID:         summary.RoleID,
				Code:       summary.RoleCode,
				Name:       summary.RoleName,
				Status:     summary.RoleStatus,
				ScopeLevel: summary.RoleScopeLevel,
			}
			binding := domain.RoleBinding{
				UserID:         summary.UserID,
				RoleID:         summary.RoleID,
				ScopeType:      summary.ScopeType,
				OrganizationID: summary.OrganizationID,
			}
			manageable = canManageBinding(opCtx, role, binding)
			if !manageable {
				userMeta.HasUnmanaged = true
			}
		}
		meta[summary.UserID] = userMeta
		views = append(views, UserBindingView{
			UserID:           summary.UserID,
			RoleID:           summary.RoleID,
			RoleCode:         summary.RoleCode,
			RoleName:         summary.RoleName,
			RoleStatus:       summary.RoleStatus,
			RoleScopeLevel:   summary.RoleScopeLevel,
			ScopeType:        summary.ScopeType,
			OrganizationID:   summary.OrganizationID,
			OrganizationName: orgNames[summary.OrganizationID],
			Manageable:       manageable,
		})
	}
	return UserBindingsView{Bindings: views, Meta: meta}, nil
}

func (service *Service) ClearUserBindings(ctx context.Context, userID uint) error {
	if err := service.repository.DeleteUserBindings(ctx, userID); err != nil {
		return wrapError(err)
	}
	return nil
}

func (service *Service) CreateRole(ctx context.Context, request CreateRoleRequest) (domain.Role, error) {
	level, err := domain.ParseScopeLevel(request.ScopeLevel)
	if err != nil {
		return domain.Role{}, NewError(CodeValidationInvalid, err)
	}
	nameExists, err := service.repository.RoleNameExists(ctx, request.Name, 0)
	if err != nil {
		return domain.Role{}, wrapError(err)
	}
	codeExists, err := service.repository.RoleCodeExists(ctx, request.Code, 0)
	if err != nil {
		return domain.Role{}, wrapError(err)
	}
	if nameExists || codeExists {
		return domain.Role{}, NewError(CodeConflict, nil)
	}
	status := request.Status
	if status != 0 && status != 1 {
		status = 1
	}
	role := domain.Role{Name: request.Name, Code: request.Code, Description: request.Description, Sort: request.Sort, Status: status, ScopeLevel: level}
	if err := service.repository.CreateRole(ctx, &role); err != nil {
		return domain.Role{}, NewError(CodeInternalError, err)
	}
	return role, nil
}

func (service *Service) UpdateRole(ctx context.Context, roleID uint, request UpdateRoleRequest) (domain.Role, error) {
	var role domain.Role
	err := service.transactions.Run(ctx, func(tx context.Context) error {
		var err error
		role, err = service.repository.LockRole(tx, roleID)
		if err != nil {
			return roleError(err)
		}
		if domain.IsProtectedRole(role.Code) {
			return NewError(CodeConflict, nil)
		}
		if request.Name == nil && request.Code == nil && request.Description == nil && request.Sort == nil && request.Status == nil && request.ScopeLevel == nil {
			return NewError(CodeValidationInvalid, nil)
		}
		current := role
		if request.Name != nil {
			if strings.TrimSpace(*request.Name) == "" {
				return NewError(CodeValidationInvalid, nil)
			}
			exists, err := service.repository.RoleNameExists(tx, *request.Name, roleID)
			if err != nil {
				return wrapError(err)
			}
			if exists {
				return NewError(CodeConflict, nil)
			}
			role.Name = *request.Name
		}
		if request.Code != nil {
			if strings.TrimSpace(*request.Code) == "" {
				return NewError(CodeValidationInvalid, nil)
			}
			exists, err := service.repository.RoleCodeExists(tx, *request.Code, roleID)
			if err != nil {
				return wrapError(err)
			}
			if exists {
				return NewError(CodeConflict, nil)
			}
			role.Code = *request.Code
		}
		if request.Description != nil {
			role.Description = *request.Description
		}
		if request.Sort != nil {
			role.Sort = *request.Sort
		}
		if request.Status != nil {
			role.Status = *request.Status
		}
		if request.ScopeLevel != nil {
			if strings.TrimSpace(*request.ScopeLevel) == "" {
				return NewError(CodeValidationInvalid, nil)
			}
			role.ScopeLevel, err = domain.ParseScopeLevel(*request.ScopeLevel)
			if err != nil {
				return NewError(CodeValidationInvalid, err)
			}
		}
		if current.ScopeLevel == domain.ScopeLevelScoped && role.ScopeLevel == domain.ScopeLevelGlobal {
			hasNonGlobal, err := service.repository.HasNonGlobalBinding(tx, roleID)
			if err != nil {
				return wrapError(err)
			}
			if hasNonGlobal {
				return NewError(CodeConflict, nil)
			}
		}
		if role == current {
			return nil
		}
		if err := service.repository.UpdateRole(tx, role); err != nil {
			return wrapError(err)
		}
		return service.incrementRoleUsers(tx, roleID)
	})
	if err != nil {
		if _, ok := CodeOf(err); ok {
			return domain.Role{}, err
		}
		return domain.Role{}, wrapError(err)
	}
	return role, nil
}

func (service *Service) DeleteRole(ctx context.Context, roleID uint) error {
	return service.transactions.Run(ctx, func(tx context.Context) error {
		role, err := service.repository.LockRole(tx, roleID)
		if err != nil {
			return roleError(err)
		}
		if domain.IsProtectedRole(role.Code) {
			return NewError(CodeConflict, nil)
		}
		userIDs, err := service.repository.UserIDsByRole(tx, roleID)
		if err != nil {
			return err
		}
		if err := service.roleMenus.DeleteRoleMenus(tx, roleID); err != nil {
			return err
		}
		if err := service.repository.DeleteRole(tx, roleID); err != nil {
			return err
		}
		return service.incrementUsers(tx, userIDs)
	})
}

func (service *Service) ListRoleBindings(ctx context.Context, operatorID, roleID uint) (RoleBindingsView, error) {
	if operatorID == 0 {
		return RoleBindingsView{}, ErrInvalidUser
	}
	if _, err := service.repository.FindRole(ctx, roleID); err != nil {
		return RoleBindingsView{}, roleError(err)
	}
	userScope, err := service.ResolveUserScope(ctx, domain.Principal{UserID: operatorID}, PermRoleBindingsGet)
	if err != nil {
		return RoleBindingsView{}, err
	}
	orgScope, err := service.ResolveOrgScope(ctx, domain.Principal{UserID: operatorID}, PermRoleBindingsGet)
	if err != nil {
		return RoleBindingsView{}, err
	}
	raw, err := service.repository.RoleBindings(ctx, roleID)
	if err != nil {
		return RoleBindingsView{}, wrapError(err)
	}
	if len(raw) == 0 {
		return RoleBindingsView{RoleID: roleID, Bindings: []RoleBindingItem{}}, nil
	}
	userSet := idSet(userScope.UserIDs)
	orgSet := idSet(orgScope.OrganizationIDs)
	hasUnmanaged := false
	inScope := make([]domain.RoleBinding, 0, len(raw))
	candidateUsers := make([]uint, 0, len(raw))
	for _, binding := range raw {
		_, userOK := userSet[binding.UserID]
		if (!userScope.All && !userOK) || !bindingVisible(orgScope, orgSet, binding.ScopeType, binding.OrganizationID) {
			hasUnmanaged = true
			continue
		}
		inScope = append(inScope, binding)
		candidateUsers = append(candidateUsers, binding.UserID)
	}
	liveUsers := map[uint]identitydomain.DirectoryUser{}
	if len(candidateUsers) > 0 && service.users != nil {
		users, err := service.users.ListUsersByIDs(ctx, uniqueIDs(candidateUsers))
		if err != nil {
			return RoleBindingsView{}, wrapError(err)
		}
		for _, user := range users {
			liveUsers[user.ID] = user
		}
	}
	visible := make([]domain.RoleBinding, 0, len(inScope))
	visibleOrgs := make([]uint, 0, len(inScope))
	for _, binding := range inScope {
		if _, alive := liveUsers[binding.UserID]; !alive {
			hasUnmanaged = true
			continue
		}
		visible = append(visible, binding)
		if binding.OrganizationID > 0 {
			visibleOrgs = append(visibleOrgs, binding.OrganizationID)
		}
	}
	orgNames := map[uint]string{}
	if len(visibleOrgs) > 0 && service.organizations != nil {
		orgNames, err = service.organizations.OrganizationNames(ctx, uniqueIDs(visibleOrgs))
		if err != nil {
			return RoleBindingsView{}, wrapError(err)
		}
	}
	items := make([]RoleBindingItem, 0, len(visible))
	uniqueUsers := make(map[uint]struct{}, len(visible))
	for _, binding := range visible {
		user := liveUsers[binding.UserID]
		uniqueUsers[binding.UserID] = struct{}{}
		items = append(items, RoleBindingItem{
			UserID:           binding.UserID,
			Username:         user.Username,
			Nickname:         user.Nickname,
			UserStatus:       user.Status,
			ScopeType:        string(binding.ScopeType),
			OrganizationID:   binding.OrganizationID,
			OrganizationName: orgNames[binding.OrganizationID],
		})
	}
	return RoleBindingsView{
		RoleID:               roleID,
		BindingCount:         len(items),
		UserCount:            len(uniqueUsers),
		HasUnmanagedBindings: hasUnmanaged,
		Bindings:             items,
	}, nil
}

func (service *Service) SetUserRoleBindings(ctx context.Context, operatorID, targetUserID uint, request SetBindingsRequest) (int, error) {
	if operatorID == 0 || targetUserID == 0 || operatorID == targetUserID {
		return 0, NewError(CodeInvalidUser, nil)
	}
	if request.ExpectedAccessVersion < 1 || request.Bindings == nil {
		return 0, NewError(CodeValidationInvalid, nil)
	}
	targetBindings, targetRoleIDs, targetOrgIDs, err := normalizeBindings(targetUserID, request.Bindings)
	if err != nil {
		return 0, err
	}
	version := 0
	err = service.transactions.Run(ctx, func(tx context.Context) error {
		return service.organizations.WithLockedHierarchy(tx, func(tx context.Context) error {
			version = 0
			currentVersion, err := service.versions.Ensure(tx, targetUserID)
			if err != nil {
				return NewError(CodeInternalError, err)
			}
			if currentVersion != request.ExpectedAccessVersion {
				return NewError(CodeConflict, nil)
			}
			users, err := service.managedUsers.ManagementUsersByIDs(tx, uniqueIDs([]uint{operatorID, targetUserID}))
			if err != nil {
				return NewError(CodeInternalError, err)
			}
			found := false
			for _, user := range users {
				if user.ID == targetUserID && !user.Deleted {
					found = true
				}
			}
			if !found {
				return NewError(CodeInvalidUser, nil)
			}
			roles, protected, bindingsByUser, err := service.lockUserBindingTargets(tx, []uint{operatorID, targetUserID}, targetRoleIDs, nil)
			if err != nil {
				if errors.Is(err, ErrNotFound) {
					return NewError(CodeValidationInvalid, err)
				}
				return err
			}
			for _, binding := range targetBindings {
				role := roles[binding.RoleID]
				if domain.IsProtectedRole(role.Code) {
					return NewError(CodeConflict, nil)
				}
				if !domain.ValidBinding(role.ScopeLevel, binding.ScopeType, binding.OrganizationID) {
					return NewError(CodeValidationInvalid, nil)
				}
			}
			if len(targetOrgIDs) > 0 {
				existingOrgs, err := service.organizations.ExistingOrganizationIDs(tx, targetOrgIDs)
				if err != nil {
					return NewError(CodeInternalError, err)
				}
				if !sameIDs(existingOrgs, targetOrgIDs) {
					return NewError(CodeValidationInvalid, nil)
				}
			}
			lockedRoleIDs := make([]uint, 0, len(roles))
			for roleID := range roles {
				lockedRoleIDs = append(lockedRoleIDs, roleID)
			}
			permFacts, err := service.repository.RolePermissionFacts(tx, uniqueIDs(lockedRoleIDs))
			if err != nil {
				return NewError(CodeInternalError, err)
			}
			rolePerms := groupRolePerms(permFacts)
			opActive := make([]ActiveBinding, 0, len(bindingsByUser[operatorID]))
			for _, binding := range bindingsByUser[operatorID] {
				if role, ok := roles[binding.RoleID]; ok && role.Status == 1 {
					opActive = append(opActive, ActiveBinding{Binding: binding, Role: role})
				}
			}
			opCtx, err := service.buildGrantCtx(tx, opActive, rolePerms)
			if err != nil {
				return err
			}
			if !opCtx.isAdmin {
				if !opCtx.putScope.hasAny {
					return NewError(CodePermissionDenied, nil)
				}
				if !opCtx.putScope.all {
					inScope, err := service.userInOrgSet(tx, targetUserID, opCtx.putScope.orgSet, true)
					if err != nil {
						return err
					}
					if !inScope {
						return NewError(CodePermissionDenied, nil)
					}
				}
			}
			if containsID(protected, targetUserID) {
				return NewError(CodeConflict, nil)
			}
			for _, binding := range targetBindings {
				if !canManageBinding(opCtx, roles[binding.RoleID], binding) {
					return NewError(CodePermissionDenied, nil)
				}
			}
			currentTarget := bindingsByUser[targetUserID]
			manageableCurrent := make([]domain.RoleBinding, 0, len(currentTarget))
			for _, existing := range currentTarget {
				if role, exists := roles[existing.RoleID]; exists && canManageBinding(opCtx, role, existing) {
					manageableCurrent = append(manageableCurrent, existing)
				}
			}
			added, removed := bindingChanges(manageableCurrent, targetBindings)
			if len(added) == 0 && len(removed) == 0 {
				version = currentVersion
				return nil
			}
			if err := service.repository.ApplyBindingChanges(tx, targetUserID, added, removed); err != nil {
				return NewError(CodeInternalError, err)
			}
			version, err = service.versions.EnsureAndIncrement(tx, targetUserID)
			if err != nil {
				return NewError(CodeInternalError, err)
			}
			return nil
		})
	})
	if err != nil {
		if _, ok := CodeOf(err); ok {
			return 0, err
		}
		return 0, NewError(CodeInternalError, err)
	}
	return version, nil
}

// lockUserBindingTargets gathers before locking, then rejects changed bindings
// rather than acquiring a newly discovered lower-ID role out of order.
func (service *Service) lockUserBindingTargets(ctx context.Context, userIDs, targetRoleIDs, extraRoleIDs []uint) (map[uint]domain.Role, []uint, map[uint][]domain.RoleBinding, error) {
	userIDs = uniqueIDs(userIDs)
	rawBindings, err := service.repository.RawUserBindings(ctx, userIDs)
	if err != nil {
		return nil, nil, nil, NewError(CodeInternalError, err)
	}
	roleIDs := append(append([]uint{}, targetRoleIDs...), extraRoleIDs...)
	referencedRoles := make(map[uint]bool, len(rawBindings))
	for _, binding := range rawBindings {
		referencedRoles[binding.RoleID] = true
		roleIDs = append(roleIDs, binding.RoleID)
	}
	roles := make(map[uint]domain.Role, len(roleIDs))
	for _, roleID := range uniqueIDs(roleIDs) {
		role, err := service.repository.LockRole(ctx, roleID)
		if err != nil {
			if errors.Is(err, ErrNotFound) && containsID(targetRoleIDs, roleID) {
				return nil, nil, nil, ErrNotFound
			}
			if errors.Is(err, ErrNotFound) && !referencedRoles[roleID] && containsID(extraRoleIDs, roleID) {
				continue
			}
			if errors.Is(err, ErrNotFound) {
				return nil, nil, nil, NewError(CodeConflict, err)
			}
			return nil, nil, nil, NewError(CodeInternalError, err)
		}
		roles[roleID] = role
	}
	lockedBindings, err := service.repository.LockUserBindings(ctx, userIDs)
	if err != nil {
		return nil, nil, nil, NewError(CodeInternalError, err)
	}
	if !slices.Equal(rawBindings, lockedBindings) {
		return nil, nil, nil, NewError(CodeConflict, nil)
	}
	byUser := make(map[uint][]domain.RoleBinding, len(userIDs))
	protectedSet := make(map[uint]struct{})
	for _, binding := range lockedBindings {
		byUser[binding.UserID] = append(byUser[binding.UserID], binding)
		if role, ok := roles[binding.RoleID]; ok && domain.IsProtectedRole(role.Code) {
			protectedSet[binding.UserID] = struct{}{}
		}
	}
	protected := make([]uint, 0, len(protectedSet))
	for _, userID := range userIDs {
		if _, ok := protectedSet[userID]; ok {
			protected = append(protected, userID)
		}
	}
	return roles, protected, byUser, nil
}

type CreatePermissionRequest struct {
	Name  string
	Code  string
	Group string
	Sort  int
}

type UpdatePermissionRequest struct {
	Name  *string
	Group *string
	Sort  *int
}

type PermissionPage struct {
	List  []domain.Permission
	Total int64
	Page  int
	Size  int
}

func (service *Service) ListPermissions(ctx context.Context, page, size int) (PermissionPage, error) {
	page, size = normalizePage(page, size)
	permissions, total, err := service.repository.ListPermissions(ctx, (page-1)*size, size)
	if err != nil {
		return PermissionPage{}, NewError(CodeInternalError, err)
	}
	return PermissionPage{List: permissions, Total: total, Page: page, Size: size}, nil
}

func (service *Service) CreatePermission(ctx context.Context, request CreatePermissionRequest) (domain.Permission, error) {
	code, err := domain.NewPermissionCode(request.Code)
	if err != nil {
		return domain.Permission{}, NewError(CodeValidationInvalid, err)
	}
	exists, err := service.repository.PermissionCodeExists(ctx, code.String())
	if err != nil {
		return domain.Permission{}, wrapError(err)
	}
	if exists {
		return domain.Permission{}, NewError(CodeConflict, nil)
	}
	permission := domain.Permission{Name: request.Name, Code: code, Group: request.Group, Sort: request.Sort}
	if err := service.repository.CreatePermission(ctx, &permission); err != nil {
		return domain.Permission{}, NewError(CodeInternalError, err)
	}
	return permission, nil
}

func (service *Service) UpdatePermission(ctx context.Context, permissionID uint, request UpdatePermissionRequest) (domain.Permission, error) {
	var permission domain.Permission
	err := service.transactions.Run(ctx, func(tx context.Context) error {
		var err error
		permission, err = service.repository.LockPermission(tx, permissionID)
		if err != nil {
			return permissionError(err)
		}
		if request.Name == nil && request.Group == nil && request.Sort == nil {
			return NewError(CodeValidationInvalid, nil)
		}
		if request.Name != nil {
			if strings.TrimSpace(*request.Name) == "" {
				return NewError(CodeValidationInvalid, nil)
			}
			permission.Name = *request.Name
		}
		if request.Group != nil {
			permission.Group = *request.Group
		}
		if request.Sort != nil {
			permission.Sort = *request.Sort
		}
		return service.repository.UpdatePermission(tx, permission)
	})
	if err != nil {
		if _, ok := CodeOf(err); ok {
			return domain.Permission{}, err
		}
		return domain.Permission{}, wrapError(err)
	}
	return permission, nil
}

func (service *Service) DeletePermission(ctx context.Context, permissionID uint) error {
	return service.transactions.Run(ctx, func(tx context.Context) error {
		if _, err := service.repository.LockPermission(tx, permissionID); err != nil {
			return permissionError(err)
		}
		roleIDs, err := service.repository.RoleIDsByPermission(tx, permissionID)
		if err != nil {
			return err
		}
		for _, roleID := range uniqueIDs(roleIDs) {
			if _, err := service.repository.LockRole(tx, roleID); err != nil {
				return roleError(err)
			}
		}
		if err := service.repository.DeletePermission(tx, permissionID); err != nil {
			return err
		}
		return service.incrementRoles(tx, roleIDs)
	})
}

func (service *Service) AssignPermissionsToRole(ctx context.Context, roleID uint, permissionIDs []uint) error {
	return service.transactions.Run(ctx, func(tx context.Context) error {
		role, err := service.repository.LockRole(tx, roleID)
		if err != nil {
			return roleError(err)
		}
		if domain.IsProtectedRole(role.Code) {
			return NewError(CodeConflict, nil)
		}
		for _, permissionID := range permissionIDs {
			if permissionID == 0 {
				return NewError(CodeValidationInvalid, nil)
			}
		}
		targetIDs := uniqueIDs(permissionIDs)
		for _, permissionID := range targetIDs {
			if _, err := service.repository.LockPermission(tx, permissionID); err != nil {
				if errors.Is(err, ErrNotFound) {
					return NewError(CodeValidationInvalid, err)
				}
				return NewError(CodeInternalError, err)
			}
		}
		currentIDs, err := service.repository.CurrentRolePermissionIDs(tx, roleID)
		if err != nil {
			return NewError(CodeInternalError, err)
		}
		if slices.Equal(currentIDs, targetIDs) {
			return nil
		}
		if err := service.repository.ReplaceRolePermissions(tx, roleID, targetIDs); err != nil {
			return NewError(CodeInternalError, err)
		}
		return service.incrementRoleUsers(tx, roleID)
	})
}

func (service *Service) RolePermissions(ctx context.Context, roleID uint) ([]domain.Permission, error) {
	if _, err := service.repository.FindRole(ctx, roleID); err != nil {
		return nil, NewError(CodeNotFound, err)
	}
	permissions, err := service.repository.PermissionsByRole(ctx, roleID)
	if err != nil {
		return nil, wrapError(err)
	}
	if permissions == nil {
		return []domain.Permission{}, nil
	}
	return permissions, nil
}

func (service *Service) Permissions(ctx context.Context, userID uint) ([]string, error) {
	return service.repository.PermissionCodesForUser(ctx, userID)
}

func (service *Service) AllPermissionCodes(ctx context.Context) ([]string, error) {
	return service.repository.AllPermissionCodes(ctx)
}

func (service *Service) Snapshot(ctx context.Context, principal domain.Principal) (domain.AccessSnapshot, error) {
	if principal.UserID == 0 {
		return domain.AccessSnapshot{}, ErrInvalidUser
	}
	bindings, err := service.repository.BindingsForUser(ctx, principal.UserID)
	if err != nil {
		return domain.AccessSnapshot{}, wrapError(err)
	}
	permissions, err := service.repository.PermissionCodesForUser(ctx, principal.UserID)
	if err != nil {
		return domain.AccessSnapshot{}, wrapError(err)
	}
	version, err := service.versions.Current(ctx, principal.UserID)
	if err != nil {
		return domain.AccessSnapshot{}, wrapError(err)
	}
	roleCodes := make([]string, 0, len(bindings))
	seen := make(map[string]struct{}, len(bindings))
	isAdmin := false
	for _, active := range bindings {
		if domain.IsGlobalAdmin(active.Role.Code, active.Binding.ScopeType, active.Binding.OrganizationID) {
			isAdmin = true
		}
		if _, exists := seen[active.Role.Code]; exists {
			continue
		}
		seen[active.Role.Code] = struct{}{}
		roleCodes = append(roleCodes, active.Role.Code)
	}
	return domain.AccessSnapshot{Principal: principal, Roles: roleCodes, Permissions: permissions, Version: version, Admin: isAdmin}, nil
}

func (service *Service) ResolveUserScope(ctx context.Context, principal domain.Principal, permCode string) (domain.UserScope, error) {
	return service.resolveUserScope(ctx, principal, permCode, false)
}

// ResolveUserManageScope uses current locked facts only for a management
// mutation. Ordinary snapshot readers retain their repeatable-read semantics.
// The caller already holds its gathered user/role targets in the same transaction.
func (service *Service) ResolveUserManageScope(ctx context.Context, principal domain.Principal, permCode string) (domain.UserScope, error) {
	var scope domain.UserScope
	err := service.organizations.WithLockedHierarchy(ctx, func(tx context.Context) error {
		var err error
		scope, err = service.resolveUserScope(tx, principal, permCode, true)
		return err
	})
	return scope, err
}

func (service *Service) resolveUserScope(ctx context.Context, principal domain.Principal, permCode string, current bool) (domain.UserScope, error) {
	all, orgIDs, hasSelf, matched, err := service.resolveOrgAndMatch(ctx, principal.UserID, permCode, current)
	if err != nil {
		return domain.UserScope{}, err
	}
	if all {
		return domain.AllUsersScope(), nil
	}
	if !matched {
		return domain.UserScope{}, nil
	}
	userIDs := make([]uint, 0, len(orgIDs)+1)
	if hasSelf || len(orgIDs) > 0 {
		userIDs = append(userIDs, principal.UserID)
	}
	for _, organizationID := range orgIDs {
		var ids []uint
		if current {
			ids, err = service.organizations.CurrentMemberUserIDs(ctx, organizationID)
		} else {
			ids, err = service.organizations.MemberUserIDs(ctx, organizationID)
		}
		if err != nil {
			return domain.UserScope{}, NewError(CodeInternalError, err)
		}
		userIDs = append(userIDs, ids...)
	}
	return domain.UserScopeForIDs(userIDs), nil
}

func (service *Service) ResolveOrgScope(ctx context.Context, principal domain.Principal, permCode string) (domain.OrganizationScope, error) {
	return service.resolveOrgScope(ctx, principal, permCode, false)
}

// ResolveOrgManageScope is used after the caller's hierarchy and
// current management dependencies have been locked, never by runtime snapshots.
func (service *Service) ResolveOrgManageScope(ctx context.Context, principal domain.Principal, permCode string) (domain.OrganizationScope, error) {
	return service.resolveOrgScope(ctx, principal, permCode, true)
}

func (service *Service) resolveOrgScope(ctx context.Context, principal domain.Principal, permCode string, current bool) (domain.OrganizationScope, error) {
	all, orgIDs, _, _, err := service.resolveOrgAndMatch(ctx, principal.UserID, permCode, current)
	if err != nil {
		return domain.OrganizationScope{}, err
	}
	if all {
		return domain.AllOrganizationsScope(), nil
	}
	return domain.OrganizationScopeForIDs(orgIDs), nil
}

func (service *Service) resolveOrgAndMatch(ctx context.Context, operatorID uint, permCode string, current bool) (bool, []uint, bool, bool, error) {
	permCode = strings.TrimSpace(permCode)
	if permCode == "" {
		return false, nil, false, false, NewError(CodeValidationInvalid, nil)
	}
	if operatorID == 0 {
		return false, nil, false, false, ErrInvalidUser
	}
	var bindings []ActiveBinding
	var err error
	if current {
		if _, _, _, err = service.lockUserBindingTargets(ctx, []uint{operatorID}, nil, nil); err != nil {
			return false, nil, false, false, err
		}
		bindings, err = service.repository.CurrentBindingsForUser(ctx, operatorID)
	} else {
		bindings, err = service.repository.BindingsForUser(ctx, operatorID)
	}
	if err != nil {
		return false, nil, false, false, NewError(CodeInternalError, err)
	}
	for _, active := range bindings {
		if domain.IsGlobalAdmin(active.Role.Code, active.Binding.ScopeType, active.Binding.OrganizationID) {
			return true, nil, false, true, nil
		}
	}
	if len(bindings) == 0 {
		return false, []uint{}, false, false, nil
	}
	roleIDs := make([]uint, 0, len(bindings))
	for _, active := range bindings {
		roleIDs = append(roleIDs, active.Role.ID)
	}
	permFacts, err := service.repository.RolePermissionFacts(ctx, uniqueIDs(roleIDs))
	if err != nil {
		return false, nil, false, false, NewError(CodeInternalError, err)
	}
	roleHasPerm := make(map[uint]bool, len(roleIDs))
	for _, fact := range permFacts {
		if fact.Code == permCode {
			roleHasPerm[fact.RoleID] = true
		}
	}
	directOrgIDs := make([]uint, 0)
	treeRoots := make([]uint, 0)
	hasSelf := false
	matched := false
	for _, active := range bindings {
		if !roleHasPerm[active.Role.ID] {
			continue
		}
		matched = true
		switch active.Binding.ScopeType {
		case domain.BindingGlobal:
			return true, nil, false, true, nil
		case domain.BindingSelf:
			hasSelf = true
		case domain.BindingOrg:
			if active.Binding.OrganizationID > 0 {
				directOrgIDs = append(directOrgIDs, active.Binding.OrganizationID)
			}
		case domain.BindingOrgTree:
			if active.Binding.OrganizationID > 0 {
				treeRoots = append(treeRoots, active.Binding.OrganizationID)
			}
		}
	}
	if !matched {
		return false, []uint{}, false, false, nil
	}
	if len(treeRoots) > 0 {
		descendants, err := service.organizations.DescendantIDs(ctx, uniqueIDs(treeRoots))
		if err != nil {
			return false, nil, false, false, wrapError(err)
		}
		directOrgIDs = append(directOrgIDs, descendants...)
	}
	return false, uniqueIDs(directOrgIDs), hasSelf, true, nil
}

// DependentUserIDs reads individual org_tree bindings referencing changed roots,
// decoupled from user_organizations. The caller holds Organization's hierarchy
// barrier and keeps this transaction open through the hierarchy write and
// access-version increments.
func (service *Service) DependentUserIDs(ctx context.Context, changedRootIDs []uint) ([]uint, error) {
	roots := uniqueIDs(changedRootIDs)
	if len(roots) == 0 {
		return []uint{}, nil
	}
	references, err := service.repository.OrgTreeRefBindings(ctx, roots, false)
	if err != nil {
		return nil, wrapError(err)
	}
	roleIDs := make([]uint, 0, len(references))
	for _, reference := range references {
		roleIDs = append(roleIDs, reference.RoleID)
	}
	roleIDs = uniqueIDs(roleIDs)
	eligible := make(map[uint]bool, len(roleIDs))
	if len(roleIDs) > 0 {
		roles, err := service.repository.LockRoles(ctx, roleIDs)
		if err != nil {
			return nil, wrapError(err)
		}
		for _, role := range roles {
			eligible[role.ID] = role.Status == 1 && !domain.IsProtectedRole(role.Code)
		}
	}
	current, err := service.repository.OrgTreeRefBindings(ctx, roots, true)
	if err != nil {
		return nil, wrapError(err)
	}
	liveReferences := make([]domain.RoleBinding, 0, len(references))
	for _, reference := range references {
		if _, exists := eligible[reference.RoleID]; exists {
			liveReferences = append(liveReferences, reference)
		}
	}
	liveCurrent := make([]domain.RoleBinding, 0, len(current))
	for _, reference := range current {
		if _, gathered := slices.BinarySearch(roleIDs, reference.RoleID); !gathered {
			return nil, NewError(CodeConflict, nil)
		}
		if _, exists := eligible[reference.RoleID]; exists {
			liveCurrent = append(liveCurrent, reference)
		}
	}
	if !slices.Equal(liveReferences, liveCurrent) {
		return nil, NewError(CodeConflict, nil)
	}
	dependents := make([]uint, 0, len(liveCurrent))
	for _, reference := range liveCurrent {
		if eligible[reference.RoleID] {
			dependents = append(dependents, reference.UserID)
		}
	}
	return uniqueIDs(dependents), nil
}

// ProtectedUserIDs locks only actual user-role binding dependencies, not an
// unmatched administrator row. Callers include the operator before reading its
// scope so all role targets are gathered in one ascending ID order.
func (service *Service) ProtectedUserIDs(ctx context.Context, userIDs []uint) ([]uint, error) {
	userIDs = uniqueIDs(userIDs)
	if len(userIDs) == 0 {
		return []uint{}, nil
	}
	if _, err := service.managedUsers.ManagementUsersByIDs(ctx, userIDs); err != nil {
		return nil, wrapError(err)
	}
	_, protected, _, err := service.lockUserBindingTargets(ctx, userIDs, nil, nil)
	return protected, err
}

// LockOrgRefs gathers the operator, current members and raw org/org_tree
// binding roles before any policy scope read acquires role locks.
// The caller already holds Organization's hierarchy barrier.
func (service *Service) LockOrgRefs(ctx context.Context, operatorID, organizationID uint, memberIDs []uint) (bool, error) {
	userIDs := uniqueIDs(append(append([]uint{}, memberIDs...), operatorID))
	if _, err := service.managedUsers.ManagementUsersByIDs(ctx, userIDs); err != nil {
		return false, wrapError(err)
	}
	return service.lockOrgRefs(ctx, organizationID, userIDs)
}

func (service *Service) lockOrgRefs(ctx context.Context, organizationID uint, userIDs []uint) (bool, error) {
	references, err := service.repository.OrgRefBindings(ctx, organizationID, false)
	if err != nil {
		return false, wrapError(err)
	}
	refRoleIDs := make([]uint, 0, len(references))
	for _, binding := range references {
		refRoleIDs = append(refRoleIDs, binding.RoleID)
	}
	roles, _, _, err := service.lockUserBindingTargets(ctx, userIDs, nil, uniqueIDs(refRoleIDs))
	if err != nil {
		return false, err
	}
	current, err := service.repository.OrgRefBindings(ctx, organizationID, true)
	if err != nil {
		return false, wrapError(err)
	}
	if !slices.Equal(references, current) {
		return false, NewError(CodeConflict, nil)
	}
	for _, binding := range current {
		if _, exists := roles[binding.RoleID]; exists {
			return true, nil
		}
	}
	return false, nil
}

func (service *Service) incrementRoleUsers(ctx context.Context, roleID uint) error {
	ids, err := service.repository.UserIDsByRole(ctx, roleID)
	if err != nil {
		return wrapError(err)
	}
	return service.incrementUsers(ctx, ids)
}

func (service *Service) incrementRoles(ctx context.Context, roleIDs []uint) error {
	ids := make([]uint, 0)
	for _, roleID := range uniqueIDs(roleIDs) {
		userIDs, err := service.repository.UserIDsByRole(ctx, roleID)
		if err != nil {
			return wrapError(err)
		}
		ids = append(ids, userIDs...)
	}
	return service.incrementUsers(ctx, ids)
}

func (service *Service) incrementUsers(ctx context.Context, userIDs []uint) error {
	if service.versions == nil {
		return nil
	}
	for _, userID := range uniqueIDs(userIDs) {
		if _, err := service.versions.EnsureAndIncrement(ctx, userID); err != nil {
			return wrapError(err)
		}
	}
	return nil
}

func (service *Service) ListPermissionGroups(ctx context.Context, page, size int) (PermissionGroupPage, error) {
	page, size = normalizePage(page, size)
	groups, total, err := service.repository.ListPermissionGroups(ctx, (page-1)*size, size)
	if err != nil {
		return PermissionGroupPage{}, NewError(CodeInternalError, err)
	}
	return PermissionGroupPage{List: groups, Total: total, Page: page, Size: size}, nil
}

type PermissionGroupPage struct {
	List  []domain.PermissionGroup
	Total int64
	Page  int
	Size  int
}

func (service *Service) CreatePermissionGroup(ctx context.Context, name string, sort int) (domain.PermissionGroup, error) {
	exists, err := service.repository.GroupNameExists(ctx, name, 0)
	if err != nil {
		return domain.PermissionGroup{}, wrapError(err)
	}
	if exists {
		return domain.PermissionGroup{}, NewError(CodeConflict, nil)
	}
	group := domain.PermissionGroup{Name: name, Sort: sort}
	if err := service.repository.CreatePermissionGroup(ctx, &group); err != nil {
		return domain.PermissionGroup{}, NewError(CodeInternalError, err)
	}
	return group, nil
}

func (service *Service) UpdatePermissionGroup(ctx context.Context, groupID uint, name string, sort *int) (domain.PermissionGroup, error) {
	group, err := service.repository.FindPermissionGroup(ctx, groupID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return domain.PermissionGroup{}, NewError(CodeNotFound, err)
		}
		return domain.PermissionGroup{}, NewError(CodeInternalError, err)
	}
	if name == "" && sort == nil {
		return domain.PermissionGroup{}, NewError(CodeValidationInvalid, nil)
	}
	if name != "" {
		exists, err := service.repository.GroupNameExists(ctx, name, groupID)
		if err != nil {
			return domain.PermissionGroup{}, wrapError(err)
		}
		if exists {
			return domain.PermissionGroup{}, NewError(CodeConflict, nil)
		}
		group.Name = name
	}
	if sort != nil {
		group.Sort = *sort
	}
	if err := service.repository.UpdatePermissionGroup(ctx, group); err != nil {
		return domain.PermissionGroup{}, NewError(CodeInternalError, err)
	}
	return service.repository.FindPermissionGroup(ctx, groupID)
}

func (service *Service) DeletePermissionGroup(ctx context.Context, groupID uint) error {
	if _, err := service.repository.FindPermissionGroup(ctx, groupID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return NewError(CodeNotFound, err)
		}
		return NewError(CodeInternalError, err)
	}
	if err := service.repository.DeletePermissionGroup(ctx, groupID); err != nil {
		return NewError(CodeInternalError, err)
	}
	return nil
}

type PermissionSyncResult struct{ Created []string }

func (service *Service) SyncPermissions(ctx context.Context, routes []domain.RouteFact) (PermissionSyncResult, error) {
	result := PermissionSyncResult{Created: []string{}}
	err := service.transactions.Run(ctx, func(tx context.Context) error {
		for _, route := range routes {
			if route.Public {
				continue
			}
			code := route.PermissionCode
			if code == "" {
				code = generatedPermissionCode(route.Method, route.Path)
			}
			permissionCode, err := domain.NewPermissionCode(code)
			if err != nil {
				return err
			}
			exists, err := service.repository.PermissionCodeExists(tx, permissionCode.String())
			if err != nil {
				return err
			}
			if exists {
				continue
			}
			group := permissionCode.String()
			if index := strings.IndexByte(group, '.'); index >= 0 {
				group = group[:index]
			}
			permission := domain.Permission{Name: route.Method + " " + route.Path, Code: permissionCode, Group: group}
			if err := service.repository.CreatePermission(tx, &permission); err != nil {
				return err
			}
			result.Created = append(result.Created, permissionCode.String())
		}
		return nil
	})
	return result, err
}

func generatedPermissionCode(method, path string) string {
	path = strings.TrimPrefix(path, "/api/")
	path = strings.ReplaceAll(path, ":", "")
	path = strings.ReplaceAll(path, "/", ".")
	return path + "." + strings.ToLower(method)
}

func normalizePage(page, size int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if size <= 0 {
		size = 10
	}
	return page, size
}

func roleError(err error) error {
	if errors.Is(err, ErrNotFound) {
		return NewError(CodeNotFound, err)
	}
	return NewError(CodeInternalError, err)
}

func permissionError(err error) error {
	if errors.Is(err, ErrNotFound) {
		return NewError(CodeNotFound, err)
	}
	return NewError(CodeInternalError, err)
}

func uniqueIDs(ids []uint) []uint {
	result := make([]uint, 0, len(ids))
	seen := make(map[uint]struct{}, len(ids))
	for _, id := range ids {
		if id == 0 {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}

func sameIDs(left, right []uint) bool {
	left, right = uniqueIDs(left), uniqueIDs(right)
	if len(left) != len(right) {
		return false
	}
	seen := make(map[uint]struct{}, len(left))
	for _, id := range left {
		seen[id] = struct{}{}
	}
	for _, id := range right {
		if _, ok := seen[id]; !ok {
			return false
		}
	}
	return true
}

type permScopeCap struct {
	all        bool
	hasAny     bool
	orgSet     map[uint]struct{}
	treeOrgSet map[uint]struct{}
}

type operatorGrantCtx struct {
	isAdmin    bool
	putScope   permScopeCap
	permScopes map[string]permScopeCap
	rolePerms  map[uint][]string
}

func (service *Service) buildGrantCtx(ctx context.Context, opBindings []ActiveBinding, rolePerms map[uint][]string) (operatorGrantCtx, error) {
	grantCtx := operatorGrantCtx{
		permScopes: make(map[string]permScopeCap),
		rolePerms:  rolePerms,
	}
	for _, active := range opBindings {
		if domain.IsGlobalAdmin(active.Role.Code, active.Binding.ScopeType, active.Binding.OrganizationID) {
			grantCtx.isAdmin = true
			return grantCtx, nil
		}
	}
	treeCache := make(map[uint][]uint)
	for _, active := range opBindings {
		if active.Binding.ScopeType != domain.BindingOrgTree || active.Binding.OrganizationID == 0 {
			continue
		}
		if _, cached := treeCache[active.Binding.OrganizationID]; cached {
			continue
		}
		descendants, err := service.organizations.DescendantIDs(ctx, []uint{active.Binding.OrganizationID})
		if err != nil {
			return operatorGrantCtx{}, wrapError(err)
		}
		treeCache[active.Binding.OrganizationID] = descendants
	}
	for _, active := range opBindings {
		perms := rolePerms[active.Role.ID]
		for _, perm := range perms {
			cap := grantCtx.permScopes[perm]
			cap.hasAny = true
			switch active.Binding.ScopeType {
			case domain.BindingGlobal:
				cap.all = true
			case domain.BindingOrg:
				if active.Binding.OrganizationID > 0 {
					if cap.orgSet == nil {
						cap.orgSet = make(map[uint]struct{})
					}
					cap.orgSet[active.Binding.OrganizationID] = struct{}{}
				}
			case domain.BindingOrgTree:
				if active.Binding.OrganizationID > 0 {
					if cap.orgSet == nil {
						cap.orgSet = make(map[uint]struct{})
					}
					if cap.treeOrgSet == nil {
						cap.treeOrgSet = make(map[uint]struct{})
					}
					for _, orgID := range treeCache[active.Binding.OrganizationID] {
						cap.orgSet[orgID] = struct{}{}
						cap.treeOrgSet[orgID] = struct{}{}
					}
				}
			}
			grantCtx.permScopes[perm] = cap
		}
	}
	grantCtx.putScope = grantCtx.permScopes[PermUserRoleBindingsPut]
	return grantCtx, nil
}

func canManageBinding(opCtx operatorGrantCtx, role domain.Role, binding domain.RoleBinding) bool {
	if domain.IsProtectedRole(role.Code) {
		return false
	}
	if opCtx.isAdmin {
		return true
	}
	if !opCtx.putScope.hasAny {
		return false
	}
	if !opCtx.putScope.all {
		if role.ScopeLevel != domain.ScopeLevelScoped {
			return false
		}
		switch binding.ScopeType {
		case domain.BindingOrg:
			if _, ok := opCtx.putScope.orgSet[binding.OrganizationID]; !ok {
				return false
			}
		case domain.BindingOrgTree:
			if _, ok := opCtx.putScope.treeOrgSet[binding.OrganizationID]; !ok {
				return false
			}
		default:
			return false
		}
	}
	return checkGrantCeiling(opCtx, role.ID, binding)
}

func checkGrantCeiling(opCtx operatorGrantCtx, roleID uint, binding domain.RoleBinding) bool {
	for _, perm := range opCtx.rolePerms[roleID] {
		cap, ok := opCtx.permScopes[perm]
		if !ok || !cap.hasAny {
			return false
		}
		switch binding.ScopeType {
		case domain.BindingGlobal:
			if !cap.all {
				return false
			}
		case domain.BindingOrg:
			if !cap.all {
				if _, ok := cap.orgSet[binding.OrganizationID]; !ok {
					return false
				}
			}
		case domain.BindingOrgTree:
			if !cap.all {
				if _, ok := cap.treeOrgSet[binding.OrganizationID]; !ok {
					return false
				}
			}
		case domain.BindingSelf:
			if !cap.hasAny {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (service *Service) userInOrgSet(ctx context.Context, userID uint, orgSet map[uint]struct{}, current bool) (bool, error) {
	if len(orgSet) == 0 {
		return false, nil
	}
	orgIDs := make([]uint, 0, len(orgSet))
	for orgID := range orgSet {
		orgIDs = append(orgIDs, orgID)
	}
	sort.Slice(orgIDs, func(i, j int) bool { return orgIDs[i] < orgIDs[j] })
	for _, orgID := range orgIDs {
		var ids []uint
		var err error
		if current {
			ids, err = service.organizations.CurrentMemberUserIDs(ctx, orgID)
		} else {
			ids, err = service.organizations.MemberUserIDs(ctx, orgID)
		}
		if err != nil {
			return false, NewError(CodeInternalError, err)
		}
		if containsID(ids, userID) {
			return true, nil
		}
	}
	return false, nil
}

func bindingVisible(orgScope domain.OrganizationScope, orgSet map[uint]struct{}, scopeType domain.BindingScope, orgID uint) bool {
	if orgScope.All {
		return true
	}
	if scopeType != domain.BindingOrg && scopeType != domain.BindingOrgTree {
		return false
	}
	_, ok := orgSet[orgID]
	return ok
}

func groupRolePerms(facts []RolePermissionFact) map[uint][]string {
	result := make(map[uint][]string)
	for _, fact := range facts {
		result[fact.RoleID] = append(result[fact.RoleID], fact.Code)
	}
	return result
}

func idSet(ids []uint) map[uint]struct{} {
	result := make(map[uint]struct{}, len(ids))
	for _, id := range ids {
		result[id] = struct{}{}
	}
	return result
}

func normalizeBindings(userID uint, inputs []BindingInput) ([]domain.RoleBinding, []uint, []uint, error) {
	bindings := make([]domain.RoleBinding, 0, len(inputs))
	seen := make(map[domain.RoleBinding]struct{}, len(inputs))
	roleIDs := make([]uint, 0, len(inputs))
	orgIDs := make([]uint, 0, len(inputs))
	for _, input := range inputs {
		if input.RoleID == 0 {
			return nil, nil, nil, NewError(CodeValidationInvalid, nil)
		}
		scopeType, err := domain.ParseBindingScope(input.ScopeType)
		if err != nil {
			return nil, nil, nil, NewError(CodeValidationInvalid, err)
		}
		if !domain.ValidBinding(domain.ScopeLevelScoped, scopeType, input.OrganizationID) {
			return nil, nil, nil, NewError(CodeValidationInvalid, nil)
		}
		binding := domain.RoleBinding{
			UserID:         userID,
			RoleID:         input.RoleID,
			ScopeType:      scopeType,
			OrganizationID: input.OrganizationID,
		}
		if _, duplicate := seen[binding]; duplicate {
			continue
		}
		seen[binding] = struct{}{}
		bindings = append(bindings, binding)
		roleIDs = append(roleIDs, binding.RoleID)
		if binding.OrganizationID > 0 {
			orgIDs = append(orgIDs, binding.OrganizationID)
		}
	}
	sort.Slice(bindings, func(i, j int) bool { return compareBinding(bindings[i], bindings[j]) < 0 })
	return bindings, uniqueIDs(roleIDs), uniqueIDs(orgIDs), nil
}

func compareBinding(left, right domain.RoleBinding) int {
	if left.RoleID != right.RoleID {
		if left.RoleID < right.RoleID {
			return -1
		}
		return 1
	}
	if left.ScopeType != right.ScopeType {
		if left.ScopeType < right.ScopeType {
			return -1
		}
		return 1
	}
	if left.OrganizationID != right.OrganizationID {
		if left.OrganizationID < right.OrganizationID {
			return -1
		}
		return 1
	}
	return 0
}

// bindingChanges compares sorted, deduplicated manageable current bindings with
// normalized target bindings. Unmanaged and retained rows are never rewritten.
func bindingChanges(current, target []domain.RoleBinding) (added, removed []domain.RoleBinding) {
	left, right := 0, 0
	for left < len(current) && right < len(target) {
		switch cmp := compareBinding(current[left], target[right]); {
		case cmp < 0:
			removed = append(removed, current[left])
			left++
		case cmp > 0:
			added = append(added, target[right])
			right++
		default:
			left++
			right++
		}
	}
	added = append(added, target[right:]...)
	removed = append(removed, current[left:]...)
	return added, removed
}

func containsID(ids []uint, target uint) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
}
