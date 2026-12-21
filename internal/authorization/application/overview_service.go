package application

import (
	"context"
	"sort"
	"strings"

	"admin/internal/authorization/domain"
)

type authorizationOverviewSnapshot struct {
	scope AuthorizationOverviewScope
	facts AuthorizationOverviewFacts
}

func (service *Service) GetAuthorizationOverview(ctx context.Context, operatorID uint) (AuthorizationOverview, error) {
	snapshot, err := service.readOverviewSnapshot(ctx, operatorID, PermAuthzOverviewGet)
	if err != nil {
		return AuthorizationOverview{}, err
	}
	risks := buildAuthorizationRisks(snapshot.facts, snapshot.scope)
	return AuthorizationOverview{
		Scope:   overviewScopeResult(snapshot),
		Summary: buildOverviewSummary(snapshot.facts, snapshot.scope),
		Risks: AuthorizationRiskSummary{
			Items:   cloneAuthorizationRisks(limitAuthorizationRisks(risks, authorizationOverviewRiskLimit)),
			Total:   int64(len(risks)),
			Limit:   authorizationOverviewRiskLimit,
			HasMore: len(risks) > authorizationOverviewRiskLimit,
		},
	}, nil
}

func overviewScopeResult(snapshot authorizationOverviewSnapshot) AuthorizationOverviewScope {
	return AuthorizationOverviewScope{ScopeMode: snapshot.scope.ScopeMode, OrganizationCount: len(snapshot.facts.Organizations)}
}

func overviewScopeMode(userScope domain.UserScope, orgScope domain.OrganizationScope) string {
	if userScope.All || orgScope.All {
		return "global"
	}
	if len(orgScope.OrganizationIDs) > 0 {
		return "scoped"
	}
	return "self"
}

func (service *Service) ListAuthorizationRisks(ctx context.Context, operatorID uint, request AuthorizationRiskListRequest) (AuthorizationRiskPage, error) {
	if err := validateRiskQuery(request); err != nil {
		return AuthorizationRiskPage{}, err
	}
	request = normalizeRiskQuery(request)
	snapshot, err := service.readOverviewSnapshot(ctx, operatorID, PermAuthzRisksGet)
	if err != nil {
		return AuthorizationRiskPage{}, err
	}
	risks := filterAuthorizationRisks(buildAuthorizationRisks(snapshot.facts, snapshot.scope), request)
	start := (request.Page - 1) * request.Size
	if start >= len(risks) {
		return AuthorizationRiskPage{Scope: overviewScopeResult(snapshot), List: []AuthorizationRisk{}, Total: int64(len(risks)), Page: request.Page, Size: request.Size}, nil
	}
	end := start + request.Size
	if end > len(risks) {
		end = len(risks)
	}
	return AuthorizationRiskPage{Scope: overviewScopeResult(snapshot), List: cloneAuthorizationRisks(risks[start:end]), Total: int64(len(risks)), Page: request.Page, Size: request.Size}, nil
}

func (service *Service) readOverviewSnapshot(ctx context.Context, operatorID uint, permCode string) (authorizationOverviewSnapshot, error) {
	if service.overviewNavigation == nil || service.overviewOrganizations == nil || service.users == nil {
		return authorizationOverviewSnapshot{}, NewError(CodeInternalError, nil)
	}
	if operatorID == 0 {
		return authorizationOverviewSnapshot{}, ErrInvalidUser
	}
	var snapshot authorizationOverviewSnapshot
	err := service.transactions.Run(ctx, func(tx context.Context) error {
		userScope, err := service.ResolveUserScope(tx, domain.Principal{UserID: operatorID}, permCode)
		if err != nil {
			return err
		}
		organizationScope, err := service.ResolveOrgScope(tx, domain.Principal{UserID: operatorID}, permCode)
		if err != nil {
			return err
		}
		overviewScope := AuthorizationOverviewScope{
			ScopeMode:    overviewScopeMode(userScope, organizationScope),
			User:         userScope,
			Organization: organizationScope,
		}
		facts, err := service.readOverviewFacts(tx, overviewScope)
		if err != nil {
			return err
		}
		facts = restrictOverviewFacts(facts.ensureArrays(), overviewScope)
		snapshot = authorizationOverviewSnapshot{scope: overviewScope, facts: facts}
		return nil
	})
	if err == nil {
		return snapshot, nil
	}
	if _, classified := CodeOf(err); classified {
		return authorizationOverviewSnapshot{}, err
	}
	return authorizationOverviewSnapshot{}, NewError(CodeInternalError, err)
}

func (service *Service) readOverviewFacts(ctx context.Context, scope AuthorizationOverviewScope) (AuthorizationOverviewFacts, error) {
	userIDs, err := service.overviewVisibleUserIDs(ctx, scope.User)
	if err != nil {
		return AuthorizationOverviewFacts{}, err
	}
	users, err := service.users.ListUsersByIDs(ctx, userIDs)
	if err != nil {
		return AuthorizationOverviewFacts{}, err
	}
	bindingSummaries, err := service.repository.UserBindingSummaries(ctx, userIDs)
	if err != nil {
		return AuthorizationOverviewFacts{}, err
	}
	roles, _, err := service.repository.ListRoles(ctx, 0, -1)
	if err != nil {
		return AuthorizationOverviewFacts{}, err
	}
	organizationFacts, visibleOrganizationIDs, allOrgs, err := service.overviewVisibleOrgs(ctx, scope.Organization)
	if err != nil {
		return AuthorizationOverviewFacts{}, err
	}
	treeDescendants, err := service.expandOverviewTrees(ctx, bindingSummaries, allOrgs)
	if err != nil {
		return AuthorizationOverviewFacts{}, err
	}

	userRoleIDs := make(map[uint][]uint, len(users))
	roleUserIDs := make(map[uint][]uint, len(roles))
	roleBindings := make(map[uint][]OverviewRoleBinding, len(roles))
	for _, summary := range bindingSummaries {
		userRoleIDs[summary.UserID] = append(userRoleIDs[summary.UserID], summary.RoleID)
		roleUserIDs[summary.RoleID] = append(roleUserIDs[summary.RoleID], summary.UserID)
		var expanded []uint
		if summary.ScopeType == domain.BindingOrgTree && summary.OrganizationID > 0 {
			expanded = treeDescendants[summary.OrganizationID]
		}
		roleBindings[summary.RoleID] = append(roleBindings[summary.RoleID], OverviewRoleBinding{
			UserID:         summary.UserID,
			ScopeType:      summary.ScopeType,
			OrganizationID: summary.OrganizationID,
			ExpandedOrgIDs: expanded,
		})
	}
	visibleRoleIDs := make([]uint, 0, len(roles))
	roleFacts := make([]AuthorizationOverviewRoleFact, 0, len(roles))
	roleIndexByID := make(map[uint]int, len(roles))
	for _, role := range roles {
		assignedUsers := uniqueOverviewIDs(roleUserIDs[role.ID])
		if !scope.User.All && len(assignedUsers) == 0 {
			continue
		}
		roleIndexByID[role.ID] = len(roleFacts)
		visibleRoleIDs = append(visibleRoleIDs, role.ID)
		bindings := roleBindings[role.ID]
		if bindings == nil {
			bindings = []OverviewRoleBinding{}
		}
		roleFacts = append(roleFacts, AuthorizationOverviewRoleFact{
			ID:         role.ID,
			Name:       role.Name,
			Code:       role.Code,
			Status:     role.Status,
			ScopeLevel: string(role.ScopeLevel),
			UserIDs:    assignedUsers,
			Bindings:   bindings,
		})
	}

	permissionFacts, err := service.repository.RolePermissionFacts(ctx, visibleRoleIDs)
	if err != nil {
		return AuthorizationOverviewFacts{}, err
	}
	permissionsByRole := make(map[uint][]string, len(visibleRoleIDs))
	for _, fact := range permissionFacts {
		permissionsByRole[fact.RoleID] = append(permissionsByRole[fact.RoleID], fact.Code)
	}
	menuAssignments, err := service.overviewNavigation.RoleMenuAssignments(ctx, visibleRoleIDs)
	if err != nil {
		return AuthorizationOverviewFacts{}, err
	}
	menus, err := service.overviewNavigation.ListMenus(ctx)
	if err != nil {
		return AuthorizationOverviewFacts{}, err
	}
	menuIDs := make(map[uint]struct{}, len(menuAssignments))
	for _, assignment := range menuAssignments {
		menuIDs[assignment.MenuID] = struct{}{}
		if index, ok := roleIndexByID[assignment.RoleID]; ok {
			roleFacts[index].MenuIDs = append(roleFacts[index].MenuIDs, assignment.MenuID)
		}
	}
	menuFacts := make([]AuthorizationOverviewMenuFact, 0, len(menus))
	for _, menu := range menus {
		if _, exists := menuIDs[menu.ID]; !exists {
			continue
		}
		menuFacts = append(menuFacts, menu)
	}
	for index := range roleFacts {
		roleFacts[index].PermissionCodes = append([]string{}, permissionsByRole[roleFacts[index].ID]...)
		if roleFacts[index].UserIDs == nil {
			roleFacts[index].UserIDs = []uint{}
		}
		if roleFacts[index].MenuIDs == nil {
			roleFacts[index].MenuIDs = []uint{}
		}
		if roleFacts[index].PermissionCodes == nil {
			roleFacts[index].PermissionCodes = []string{}
		}
	}

	organizationFactsByUser, err := service.overviewOrganizations.UserOrganizationFacts(ctx, userIDs)
	if err != nil {
		return AuthorizationOverviewFacts{}, err
	}
	allowedOrganizations := make(map[uint]struct{}, len(visibleOrganizationIDs))
	for _, organizationID := range visibleOrganizationIDs {
		allowedOrganizations[organizationID] = struct{}{}
	}
	organizationsByUser := make(map[uint][]uint, len(users))
	for _, fact := range organizationFactsByUser {
		if _, allowed := allowedOrganizations[fact.OrganizationID]; !allowed {
			continue
		}
		organizationsByUser[fact.UserID] = append(organizationsByUser[fact.UserID], fact.OrganizationID)
	}
	userFacts := make([]AuthorizationOverviewUserFact, 0, len(users))
	for _, user := range users {
		userFacts = append(userFacts, AuthorizationOverviewUserFact{
			User:            user,
			RoleIDs:         uniqueOverviewIDs(userRoleIDs[user.ID]),
			OrganizationIDs: uniqueOverviewIDs(organizationsByUser[user.ID]),
		})
	}
	return AuthorizationOverviewFacts{
		Roles:         roleFacts,
		Menus:         menuFacts,
		Users:         userFacts,
		Organizations: organizationFacts,
	}, nil
}

func (service *Service) overviewVisibleUserIDs(ctx context.Context, scope domain.UserScope) ([]uint, error) {
	if !scope.All {
		return append([]uint(nil), scope.UserIDs...), nil
	}
	ids, err := service.users.ListUserIDs(ctx)
	if err != nil {
		return nil, err
	}
	return uniqueOverviewIDs(ids), nil
}

func (service *Service) overviewVisibleOrgs(ctx context.Context, scope domain.OrganizationScope) ([]AuthorizationOverviewOrganizationFact, []uint, []OverviewOrganizationSummary, error) {
	var summaries []OverviewOrganizationSummary
	var allOrgs []OverviewOrganizationSummary
	var err error
	if scope.All {
		summaries, err = service.overviewOrganizations.AllOrganizations(ctx)
		allOrgs = summaries
	} else {
		summaries, err = service.overviewOrganizations.OrganizationsByIDs(ctx, scope.OrganizationIDs)
	}
	if err != nil {
		return nil, nil, nil, err
	}
	facts := make([]AuthorizationOverviewOrganizationFact, len(summaries))
	ids := make([]uint, len(summaries))
	for index, summary := range summaries {
		facts[index] = AuthorizationOverviewOrganizationFact{ID: summary.ID, Name: summary.Name, Manageable: true}
		ids[index] = summary.ID
	}
	return facts, ids, allOrgs, nil
}

func uniqueOverviewIDs(ids []uint) []uint {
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
	return result
}

func (service *Service) expandOverviewTrees(ctx context.Context, summaries []UserBindingSummary, allOrgs []OverviewOrganizationSummary) (map[uint][]uint, error) {
	roots := make([]uint, 0)
	seenRoots := make(map[uint]struct{})
	for _, summary := range summaries {
		if summary.ScopeType != domain.BindingOrgTree || summary.OrganizationID == 0 {
			continue
		}
		if _, exists := seenRoots[summary.OrganizationID]; exists {
			continue
		}
		seenRoots[summary.OrganizationID] = struct{}{}
		roots = append(roots, summary.OrganizationID)
	}
	result := make(map[uint][]uint, len(roots))
	if len(roots) == 0 {
		return result, nil
	}
	if allOrgs == nil && service.overviewOrganizations != nil {
		loaded, err := service.overviewOrganizations.AllOrganizations(ctx)
		if err != nil {
			return nil, err
		}
		allOrgs = loaded
	}
	childrenByParent := make(map[uint][]uint, len(allOrgs))
	for _, org := range allOrgs {
		childrenByParent[org.ParentID] = append(childrenByParent[org.ParentID], org.ID)
	}
	for _, root := range roots {
		queue := []uint{root}
		visited := map[uint]struct{}{root: {}}
		expanded := make([]uint, 0, 1)
		for len(queue) > 0 {
			current := queue[0]
			queue = queue[1:]
			expanded = append(expanded, current)
			for _, child := range childrenByParent[current] {
				if _, ok := visited[child]; ok {
					continue
				}
				visited[child] = struct{}{}
				queue = append(queue, child)
			}
		}
		result[root] = expanded
	}
	return result, nil
}

func restrictOverviewFacts(facts AuthorizationOverviewFacts, scope AuthorizationOverviewScope) AuthorizationOverviewFacts {
	visibleUsers := make(map[uint]struct{}, len(facts.Users))
	for _, user := range facts.Users {
		if scope.User.All || containsOverviewID(scope.User.UserIDs, user.User.ID) {
			visibleUsers[user.User.ID] = struct{}{}
		}
	}
	visibleOrganizations := make(map[uint]struct{}, len(facts.Organizations))
	organizations := make([]AuthorizationOverviewOrganizationFact, 0, len(facts.Organizations))
	for _, organization := range facts.Organizations {
		if scope.Organization.All || containsOverviewID(scope.Organization.OrganizationIDs, organization.ID) {
			visibleOrganizations[organization.ID] = struct{}{}
			organizations = append(organizations, organization)
		}
	}
	users := make([]AuthorizationOverviewUserFact, 0, len(visibleUsers))
	for _, user := range facts.Users {
		if _, visible := visibleUsers[user.User.ID]; !visible {
			continue
		}
		organizationIDs := make([]uint, 0, len(user.OrganizationIDs))
		for _, organizationID := range user.OrganizationIDs {
			if _, visible := visibleOrganizations[organizationID]; visible {
				organizationIDs = append(organizationIDs, organizationID)
			}
		}
		user.OrganizationIDs = organizationIDs
		if user.RoleIDs == nil {
			user.RoleIDs = []uint{}
		}
		if user.OrganizationIDs == nil {
			user.OrganizationIDs = []uint{}
		}
		users = append(users, user)
	}
	roles := make([]AuthorizationOverviewRoleFact, 0, len(facts.Roles))
	for _, role := range facts.Roles {
		if !scope.User.All {
			role.UserIDs = filterOverviewIDsBySet(role.UserIDs, visibleUsers)
			if len(role.UserIDs) == 0 {
				continue
			}
		}
		filteredBindings := make([]OverviewRoleBinding, 0, len(role.Bindings))
		for _, binding := range role.Bindings {
			if _, ok := visibleUsers[binding.UserID]; ok {
				filteredBindings = append(filteredBindings, binding)
			}
		}
		role.Bindings = filteredBindings
		if role.UserIDs == nil {
			role.UserIDs = []uint{}
		}
		if role.MenuIDs == nil {
			role.MenuIDs = []uint{}
		}
		if role.PermissionCodes == nil {
			role.PermissionCodes = []string{}
		}
		roles = append(roles, role)
	}
	facts.Roles = roles
	facts.Users = users
	facts.Organizations = organizations
	return facts
}

func buildOverviewSummary(facts AuthorizationOverviewFacts, scope AuthorizationOverviewScope) AuthorizationOverviewSummary {
	facts = facts.ensureArrays()
	roles := AuthorizationOverviewCount{Total: len(facts.Roles)}
	for _, role := range facts.Roles {
		if role.Status == 1 {
			roles.Enabled++
		}
		if len(role.UserIDs) > 0 {
			roles.Used++
		}
	}
	users := AuthorizationOverviewCount{Total: len(facts.Users)}
	for _, user := range facts.Users {
		if user.User.Status == 1 {
			users.Enabled++
		}
		if len(user.RoleIDs) == 0 {
			users.WithoutRole++
		}
	}
	organizations := AuthorizationOverviewCount{Total: len(facts.Organizations)}
	for _, organization := range facts.Organizations {
		if organization.Manageable {
			organizations.Manageable++
		}
	}
	_ = scope
	return AuthorizationOverviewSummary{Roles: roles, Users: users, Organizations: organizations}
}

func buildAuthorizationRisks(facts AuthorizationOverviewFacts, scope AuthorizationOverviewScope) []AuthorizationRisk {
	facts = facts.ensureArrays()
	visibleUsers := make(map[uint]AuthorizationOverviewUserFact, len(facts.Users))
	for _, user := range facts.Users {
		if scope.User.All || containsOverviewID(scope.User.UserIDs, user.User.ID) {
			user.OrganizationIDs = visibleOrganizationIDs(user.OrganizationIDs, scope.Organization)
			visibleUsers[user.User.ID] = user
		}
	}
	visibleOrganizations := make(map[uint]struct{}, len(facts.Organizations))
	for _, organization := range facts.Organizations {
		if scope.Organization.All || containsOverviewID(scope.Organization.OrganizationIDs, organization.ID) {
			visibleOrganizations[organization.ID] = struct{}{}
		}
	}
	menus := make(map[uint]AuthorizationOverviewMenuFact, len(facts.Menus))
	for _, menu := range facts.Menus {
		menus[menu.ID] = menu
	}
	risks := make([]AuthorizationRisk, 0)
	for _, role := range facts.Roles {
		userIDs := filterOverviewIDs(role.UserIDs, visibleUsers)
		if !scope.User.All && len(userIDs) == 0 {
			continue
		}
		permissionSet := make(map[string]struct{}, len(role.PermissionCodes))
		for _, code := range role.PermissionCodes {
			permissionSet[code] = struct{}{}
		}
		disabledMenus := 0
		missingPermissions := 0
		for _, menuID := range role.MenuIDs {
			menu, exists := menus[menuID]
			if !exists {
				continue
			}
			if menu.Status != 1 {
				disabledMenus++
			}
			if menu.PermissionCode != "" {
				if _, exists := permissionSet[menu.PermissionCode]; !exists {
					missingPermissions++
				}
			}
		}
		kinds := make([]RiskKind, 0, 3)
		issueCount := 0
		if disabledMenus > 0 {
			kinds = append(kinds, RiskKindDisabledAssignedMenu)
			issueCount += disabledMenus
		}
		if missingPermissions > 0 {
			kinds = append(kinds, RiskKindMissingMenuPermission)
			issueCount += missingPermissions
		}
		if role.Status == 1 && len(userIDs) > 0 && len(role.PermissionCodes) == 0 {
			kinds = append(kinds, RiskKindUsedRoleWithoutPermissions)
			issueCount++
		}
		if issueCount == 0 {
			continue
		}
		risks = append(risks, AuthorizationRisk{
			Resource: RiskResourceRole, ResourceID: role.ID, ResourceName: role.Name,
			IssueCount: issueCount, IssueKinds: kinds,
			PotentiallyAffectedUsers:         len(userIDs),
			PotentiallyAffectedOrganizations: affectedOrgsForRole(role, userIDs, visibleUsers, visibleOrganizations),
			SessionPolicy:                    SessionPolicy{RevalidateOnNextRequest: true},
		})
	}
	for _, user := range visibleUsers {
		if len(user.RoleIDs) != 0 {
			continue
		}
		name := user.User.Nickname
		if strings.TrimSpace(name) == "" {
			name = user.User.Username
		}
		risks = append(risks, AuthorizationRisk{
			Resource: RiskResourceUser, ResourceID: user.User.ID, ResourceName: name,
			IssueCount: 1, IssueKinds: []RiskKind{RiskKindManagedUserWithoutRole},
			PotentiallyAffectedUsers: 1, PotentiallyAffectedOrganizations: len(user.OrganizationIDs),
			SessionPolicy: SessionPolicy{RevalidateOnNextRequest: true},
		})
	}
	sort.SliceStable(risks, func(left, right int) bool {
		if risks[left].PotentiallyAffectedUsers != risks[right].PotentiallyAffectedUsers {
			return risks[left].PotentiallyAffectedUsers > risks[right].PotentiallyAffectedUsers
		}
		if risks[left].PotentiallyAffectedOrganizations != risks[right].PotentiallyAffectedOrganizations {
			return risks[left].PotentiallyAffectedOrganizations > risks[right].PotentiallyAffectedOrganizations
		}
		if risks[left].Resource != risks[right].Resource {
			return risks[left].Resource < risks[right].Resource
		}
		return risks[left].ResourceID < risks[right].ResourceID
	})
	return risks
}

func affectedOrgsForRole(role AuthorizationOverviewRoleFact, userIDs []uint, users map[uint]AuthorizationOverviewUserFact, visibleOrganizations map[uint]struct{}) int {
	if len(userIDs) == 0 {
		return 0
	}
	userSet := make(map[uint]struct{}, len(userIDs))
	for _, userID := range userIDs {
		userSet[userID] = struct{}{}
	}
	organizations := make(map[uint]struct{})
	for _, binding := range role.Bindings {
		if _, ok := userSet[binding.UserID]; !ok {
			continue
		}
		switch binding.ScopeType {
		case domain.BindingGlobal:
			return len(visibleOrganizations)
		case domain.BindingOrg:
			if _, ok := visibleOrganizations[binding.OrganizationID]; ok {
				organizations[binding.OrganizationID] = struct{}{}
			}
		case domain.BindingOrgTree:
			if len(binding.ExpandedOrgIDs) > 0 {
				for _, orgID := range binding.ExpandedOrgIDs {
					if _, ok := visibleOrganizations[orgID]; ok {
						organizations[orgID] = struct{}{}
					}
				}
			} else if _, ok := visibleOrganizations[binding.OrganizationID]; ok {
				organizations[binding.OrganizationID] = struct{}{}
			}
		case domain.BindingSelf:
			for _, organizationID := range users[binding.UserID].OrganizationIDs {
				if _, ok := visibleOrganizations[organizationID]; ok {
					organizations[organizationID] = struct{}{}
				}
			}
		}
	}
	return len(organizations)
}

func filterAuthorizationRisks(risks []AuthorizationRisk, request AuthorizationRiskListRequest) []AuthorizationRisk {
	if request.Kind == "" && request.Resource == "" && request.Keyword == "" {
		return risks
	}
	keyword := strings.ToLower(request.Keyword)
	filtered := make([]AuthorizationRisk, 0, len(risks))
	for _, risk := range risks {
		if request.Resource != "" && risk.Resource != request.Resource {
			continue
		}
		if request.Kind != "" && !containsRiskKind(risk.IssueKinds, request.Kind) {
			continue
		}
		if keyword != "" && !strings.Contains(strings.ToLower(risk.ResourceName), keyword) {
			continue
		}
		filtered = append(filtered, risk)
	}
	return filtered
}

func limitAuthorizationRisks(risks []AuthorizationRisk, limit int) []AuthorizationRisk {
	if len(risks) > limit {
		return risks[:limit]
	}
	return risks
}

func cloneAuthorizationRisks(risks []AuthorizationRisk) []AuthorizationRisk {
	result := make([]AuthorizationRisk, len(risks))
	for index, risk := range risks {
		result[index] = risk
		result[index].IssueKinds = append([]RiskKind(nil), risk.IssueKinds...)
	}
	if result == nil {
		return []AuthorizationRisk{}
	}
	return result
}

func containsRiskKind(kinds []RiskKind, target RiskKind) bool {
	for _, kind := range kinds {
		if kind == target {
			return true
		}
	}
	return false
}

func containsOverviewID(ids []uint, target uint) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
}

func filterOverviewIDs(ids []uint, users map[uint]AuthorizationOverviewUserFact) []uint {
	result := make([]uint, 0, len(ids))
	seen := make(map[uint]struct{}, len(ids))
	for _, id := range ids {
		if _, exists := users[id]; !exists {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result
}
func filterOverviewIDsBySet(ids []uint, visible map[uint]struct{}) []uint {
	result := make([]uint, 0, len(ids))
	seen := make(map[uint]struct{}, len(ids))
	for _, id := range ids {
		if _, exists := visible[id]; !exists {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result
}

func visibleOrganizationIDs(ids []uint, scope domain.OrganizationScope) []uint {
	result := make([]uint, 0, len(ids))
	for _, id := range ids {
		if scope.All || containsOverviewID(scope.OrganizationIDs, id) {
			result = append(result, id)
		}
	}
	return result
}
