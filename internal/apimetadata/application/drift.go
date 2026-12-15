package application

import (
	"context"
	"sort"
	"strings"

	"admin/internal/apimetadata/domain"
)

type permSyncPlan struct {
	facts       []RouteFact
	allAPIs     []domain.API
	targets     []PermSyncTarget
	affectedIDs []uint
	clearItems  []ClearAPIItem
	blocked     []BlockedAPI
	bindings    map[uint][]BoundMenu
}

type alignPlan struct {
	facts           []RouteFact
	requestedIDs    []uint
	singleExplicit  bool
	consideredAPIs  []domain.API
	targets         []AlignTarget
	alignItems      []AlignAPIItem
	blocked         []BlockedAPI
	affectedMenuIDs []uint
	bindings        map[uint][]BoundMenu
}

type prunePlan struct {
	facts         []RouteFact
	metadataOnly  []domain.API
	executableIDs []uint
	pruneItems    []PruneAPIItem
	blocked       []BlockedAPI
	bindings      map[uint][]BoundMenu
}

func (service *Service) AlignRoutes(ctx context.Context, input AlignInput) (AlignResult, error) {
	if service.routes == nil || service.coordinator == nil || service.core.transactions == nil {
		return AlignResult{}, NewError(CodeInternalError, nil)
	}
	plan, err := service.collectAlignCandidates(ctx, input.APIIDs)
	if err != nil {
		return AlignResult{}, err
	}
	if plan.singleExplicit && len(plan.blocked) > 0 {
		return AlignResult{}, NewError(CodeConflict, nil)
	}
	if len(plan.targets) == 0 {
		return AlignResult{}, NewError(CodeConflict, nil)
	}
	guard := func(txCtx context.Context) error {
		return service.verifyAPIFingerprint(txCtx, input.ExpectedFingerprint, ImpactPreviewInput{
			Operation: ImpactAlignAPIs,
			APIIDs:    input.APIIDs,
		})
	}
	var aligned []domain.API
	apply := func(txCtx context.Context, items []AlignTarget) error {
		aligned = make([]domain.API, 0, len(items))
		for _, item := range items {
			needAuth := item.NeedAuth
			permCode := item.PermissionCode
			updated, err := service.core.Update(txCtx, item.API.ID, UpdateInput{
				NeedAuth:       &needAuth,
				PermissionCode: &permCode,
			})
			if err != nil {
				return err
			}
			aligned = append(aligned, updated)
		}
		return nil
	}
	reclaimed, err := service.coordinator.AlignAPIs(ctx, plan.targets, guard, apply)
	if err != nil {
		return AlignResult{}, err
	}
	aligned, err = service.projectRouteStates(ctx, aligned)
	if err != nil {
		return AlignResult{}, err
	}
	return AlignResult{Aligned: aligned, Reclaimed: reclaimed, Blocked: plan.blocked}, nil
}

func (service *Service) PruneMetadataOnly(ctx context.Context, expectedFingerprint string) (PruneResult, error) {
	if service.routes == nil || service.coordinator == nil || service.core.transactions == nil {
		return PruneResult{}, NewError(CodeInternalError, nil)
	}
	plan, err := service.collectPruneCandidates(ctx)
	if err != nil {
		return PruneResult{}, err
	}
	if len(plan.executableIDs) == 0 {
		return PruneResult{}, NewError(CodeConflict, nil)
	}
	guard := func(txCtx context.Context) error {
		return service.verifyAPIFingerprint(txCtx, expectedFingerprint, ImpactPreviewInput{Operation: ImpactPruneMetadataOnly})
	}
	reclaimed, err := service.coordinator.PruneAPIs(ctx, plan.executableIDs, guard, service.core.DeleteMany)
	if err != nil {
		return PruneResult{}, err
	}
	return PruneResult{DeletedIDs: plan.executableIDs, Reclaimed: reclaimed, Blocked: plan.blocked}, nil
}

func (service *Service) collectPermSyncPlan(ctx context.Context) (permSyncPlan, error) {
	if service.routes == nil {
		return permSyncPlan{}, NewError(CodeInternalError, nil)
	}
	facts, err := service.routes.Routes(ctx)
	if err != nil {
		return permSyncPlan{}, NewError(CodeInternalError, err)
	}
	apis, _, err := service.core.repository.List(ctx, 0, -1, Filter{})
	if err != nil {
		return permSyncPlan{}, NewError(CodeInternalError, err)
	}
	catalog := catalogFactMap(facts)
	pollutedIDs := make([]uint, 0)
	for _, api := range apis {
		fact, exists := catalog[routeKey(api.Method, api.Path)]
		if !exists || fact.PermissionControlled {
			continue
		}
		if strings.TrimSpace(api.PermissionCode) != "" {
			pollutedIDs = append(pollutedIDs, api.ID)
		}
	}
	bindings, err := service.menuBindings(ctx, pollutedIDs)
	if err != nil {
		return permSyncPlan{}, err
	}
	plan := permSyncPlan{
		facts:    facts,
		allAPIs:  apis,
		bindings: bindings,
	}
	for _, api := range apis {
		fact, exists := catalog[routeKey(api.Method, api.Path)]
		if !exists {
			continue
		}
		if fact.PermissionControlled {
			if api.NeedAuth != 1 {
				continue
			}
			code := strings.TrimSpace(api.PermissionCode)
			if code == "" {
				_, code = routeAccessValues(fact)
			}
			plan.targets = append(plan.targets, PermSyncTarget{API: api, Code: code})
			plan.affectedIDs = append(plan.affectedIDs, api.ID)
			continue
		}
		oldCode := strings.TrimSpace(api.PermissionCode)
		if oldCode == "" {
			continue
		}
		if menus := bindings[api.ID]; len(menus) > 0 {
			plan.blocked = append(plan.blocked, BlockedAPI{
				APIID: api.ID, Name: api.Name, Method: api.Method, Path: api.Path, Menus: menus,
			})
			continue
		}
		plan.targets = append(plan.targets, PermSyncTarget{API: api, Code: "", Clear: true})
		plan.clearItems = append(plan.clearItems, ClearAPIItem{
			APIID: api.ID, Name: api.Name, Method: api.Method, Path: api.Path, PermissionCode: oldCode,
		})
		plan.affectedIDs = append(plan.affectedIDs, api.ID)
	}
	plan.affectedIDs = sortedUniqueUint(plan.affectedIDs)
	sortBlockedAPIs(plan.blocked)
	sort.Slice(plan.clearItems, func(i, j int) bool { return plan.clearItems[i].APIID < plan.clearItems[j].APIID })
	return plan, nil
}

func (service *Service) collectAlignCandidates(ctx context.Context, requestedIDs []uint) (alignPlan, error) {
	if service.routes == nil {
		return alignPlan{}, NewError(CodeInternalError, nil)
	}
	facts, err := service.routes.Routes(ctx)
	if err != nil {
		return alignPlan{}, NewError(CodeInternalError, err)
	}
	catalog := catalogFactMap(facts)
	for _, id := range requestedIDs {
		if id == 0 {
			return alignPlan{}, NewError(CodeValidationInvalid, nil)
		}
	}
	normalizedIDs := sortedUniqueUint(requestedIDs)
	explicit := len(normalizedIDs) > 0
	var considered []domain.API
	if explicit {
		considered, err = service.core.repository.ListByIDs(ctx, normalizedIDs)
		if err != nil {
			return alignPlan{}, NewError(CodeInternalError, err)
		}
		if len(considered) != len(normalizedIDs) {
			return alignPlan{}, NewError(CodeNotFound, nil)
		}
	} else {
		considered, _, err = service.core.repository.List(ctx, 0, -1, Filter{})
		if err != nil {
			return alignPlan{}, NewError(CodeInternalError, err)
		}
	}
	sort.Slice(considered, func(i, j int) bool { return considered[i].ID < considered[j].ID })
	mismatched := make([]domain.API, 0, len(considered))
	for _, api := range considered {
		fact, exists := catalog[routeKey(api.Method, api.Path)]
		if !exists {
			if explicit {
				return alignPlan{}, NewError(CodeConflict, nil)
			}
			continue
		}
		if !routeAccessMatches(api, fact) {
			mismatched = append(mismatched, api)
		}
	}
	bindings, err := service.menuBindings(ctx, apiIDsOf(mismatched))
	if err != nil {
		return alignPlan{}, err
	}
	plan := alignPlan{
		facts:          facts,
		requestedIDs:   normalizedIDs,
		singleExplicit: len(normalizedIDs) == 1,
		consideredAPIs: considered,
		bindings:       bindings,
	}
	var menuIDs []uint
	for _, api := range mismatched {
		fact := catalog[routeKey(api.Method, api.Path)]
		expectedAuth, expectedCode := routeAccessValues(fact)
		currentCode := strings.TrimSpace(api.PermissionCode)
		menus := bindings[api.ID]
		if expectedCode == "" && len(menus) > 0 {
			plan.blocked = append(plan.blocked, BlockedAPI{
				APIID: api.ID, Name: api.Name, Method: api.Method, Path: api.Path, Menus: menus,
			})
			continue
		}
		plan.targets = append(plan.targets, AlignTarget{
			API:            api,
			NeedAuth:       expectedAuth,
			PermissionCode: expectedCode,
		})
		plan.alignItems = append(plan.alignItems, AlignAPIItem{
			APIID:                  api.ID,
			Name:                   api.Name,
			Method:                 api.Method,
			Path:                   api.Path,
			CurrentNeedAuth:        api.NeedAuth,
			ExpectedNeedAuth:       expectedAuth,
			CurrentPermissionCode:  currentCode,
			ExpectedPermissionCode: expectedCode,
		})
		if expectedCode != "" && currentCode != expectedCode {
			for _, menu := range menus {
				menuIDs = append(menuIDs, menu.ID)
			}
		}
	}
	plan.affectedMenuIDs = sortedUniqueUint(menuIDs)
	sortBlockedAPIs(plan.blocked)
	return plan, nil
}

func (service *Service) collectPruneCandidates(ctx context.Context) (prunePlan, error) {
	if service.routes == nil {
		return prunePlan{}, NewError(CodeInternalError, nil)
	}
	facts, err := service.routes.Routes(ctx)
	if err != nil {
		return prunePlan{}, NewError(CodeInternalError, err)
	}
	catalog := catalogFactMap(facts)
	apis, _, err := service.core.repository.List(ctx, 0, -1, Filter{})
	if err != nil {
		return prunePlan{}, NewError(CodeInternalError, err)
	}
	sort.Slice(apis, func(i, j int) bool { return apis[i].ID < apis[j].ID })
	metadataOnly := make([]domain.API, 0)
	for _, api := range apis {
		if _, exists := catalog[routeKey(api.Method, api.Path)]; !exists {
			metadataOnly = append(metadataOnly, api)
		}
	}
	bindings, err := service.menuBindings(ctx, apiIDsOf(metadataOnly))
	if err != nil {
		return prunePlan{}, err
	}
	plan := prunePlan{
		facts:        facts,
		metadataOnly: metadataOnly,
		bindings:     bindings,
	}
	for _, api := range metadataOnly {
		if menus := bindings[api.ID]; len(menus) > 0 {
			plan.blocked = append(plan.blocked, BlockedAPI{
				APIID: api.ID, Name: api.Name, Method: api.Method, Path: api.Path, Menus: menus,
			})
			continue
		}
		plan.executableIDs = append(plan.executableIDs, api.ID)
		plan.pruneItems = append(plan.pruneItems, PruneAPIItem{
			APIID:          api.ID,
			Name:           api.Name,
			Method:         api.Method,
			Path:           api.Path,
			PermissionCode: strings.TrimSpace(api.PermissionCode),
		})
	}
	sortBlockedAPIs(plan.blocked)
	return plan, nil
}

func (service *Service) menuBindings(ctx context.Context, apiIDs []uint) (map[uint][]BoundMenu, error) {
	apiIDs = sortedUniqueUint(apiIDs)
	if len(apiIDs) == 0 || service.coordinator == nil {
		return map[uint][]BoundMenu{}, nil
	}
	bindings, err := service.coordinator.MenuBindingsByAPIs(ctx, apiIDs)
	if err != nil {
		return nil, err
	}
	normalized := make(map[uint][]BoundMenu, len(bindings))
	for apiID, menus := range bindings {
		if len(menus) == 0 {
			continue
		}
		cloned := append([]BoundMenu(nil), menus...)
		sort.Slice(cloned, func(i, j int) bool { return cloned[i].ID < cloned[j].ID })
		normalized[apiID] = cloned
	}
	return normalized, nil
}

func menuBindingFacts(bindings map[uint][]BoundMenu) []apiMenuBindingFact {
	if len(bindings) == 0 {
		return nil
	}
	ids := make([]uint, 0, len(bindings))
	for apiID, menus := range bindings {
		if len(menus) > 0 {
			ids = append(ids, apiID)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	facts := make([]apiMenuBindingFact, 0, len(ids))
	for _, apiID := range ids {
		facts = append(facts, apiMenuBindingFact{APIID: apiID, Menus: bindings[apiID]})
	}
	return facts
}

func sortBlockedAPIs(items []BlockedAPI) {
	sort.Slice(items, func(i, j int) bool { return items[i].APIID < items[j].APIID })
}

func apiIDsOf(apis []domain.API) []uint {
	ids := make([]uint, 0, len(apis))
	for _, api := range apis {
		ids = append(ids, api.ID)
	}
	return ids
}

func sortedUniqueUint(values []uint) []uint {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[uint]struct{}, len(values))
	result := make([]uint, 0, len(values))
	for _, value := range values {
		if value == 0 {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}
