package navigation

import (
	"context"
	"sort"
	"strings"
)

func (service *Service) MenuBindingsByAPIs(ctx context.Context, apiIDs []uint) (map[uint][]MenuRef, error) {
	return service.repository.MenusByAPIIDs(ctx, apiIDs, false)
}

type apiAlignPlan struct {
	target       APIAlignTarget
	oldCode      string
	newCode      string
	menuIDs      []uint
	linkedAPIIDs []uint
}

func (service *Service) AlignAPIs(ctx context.Context, targets []APIAlignTarget, guard func(context.Context) error, apply func(context.Context) error) ([]string, error) {
	if len(targets) == 0 {
		return nil, NewError(CodeConflict, nil)
	}
	var reclaimed []string
	var affectedUsers []uint
	err := service.transactions.Run(ctx, func(txCtx context.Context) error {
		reclaimed = nil
		affectedUsers = nil
		if apiSyncFromContext(txCtx) != nil {
			return NewError(CodeConflict, nil)
		}
		targetAPIIDs := make([]uint, 0, len(targets))
		for _, target := range targets {
			targetAPIIDs = append(targetAPIIDs, target.API.ID)
		}
		bindings, err := service.repository.MenusByAPIIDs(txCtx, targetAPIIDs, false)
		if err != nil {
			return err
		}
		plans := make([]apiAlignPlan, 0, len(targets))
		apiIDs := append([]uint{}, targetAPIIDs...)
		var menuIDs []uint
		var allCodes []string
		var oldCodes []string
		for _, target := range targets {
			oldCode := strings.TrimSpace(target.API.PermissionCode)
			newCode := strings.TrimSpace(target.PermissionCode)
			if oldCode != "" {
				allCodes = append(allCodes, oldCode)
			}
			if newCode != "" {
				allCodes = append(allCodes, newCode)
			}
			if oldCode != "" && oldCode != newCode {
				oldCodes = append(oldCodes, oldCode)
			}
			bound := bindings[target.API.ID]
			if newCode == "" {
				if len(bound) > 0 {
					return NewError(CodeConflict, nil)
				}
				plans = append(plans, apiAlignPlan{target: target, oldCode: oldCode, newCode: ""})
				continue
			}
			tMenus := menuRefIDs(bound)
			var linked []uint
			if oldCode != newCode && len(tMenus) > 0 {
				linked, err = service.repository.APIIDsByMenuIDs(txCtx, tMenus, false)
				if err != nil {
					return err
				}
				linked = uniqueUintIDs(linked)
				menuIDs = append(menuIDs, tMenus...)
				apiIDs = append(apiIDs, linked...)
			}
			plans = append(plans, apiAlignPlan{
				target: target, oldCode: oldCode, newCode: newCode,
				menuIDs: tMenus, linkedAPIIDs: linked,
			})
		}
		allCodes = sortedUniqueCodes(allCodes)
		oldCodes = sortedUniqueCodes(oldCodes)
		menuRefs, apiRefs, err := service.inspectCodeRefs(txCtx, oldCodes)
		if err != nil {
			return err
		}
		if err := service.authorization.LockPermissions(txCtx, allCodes); err != nil {
			return err
		}
		lockedAPIs, err := service.apis.LockDependencies(txCtx, uniqueUintIDs(apiIDs), oldCodes)
		if err != nil {
			return err
		}
		lockedMenus, err := service.repository.LockDependencies(txCtx, uniqueUintIDs(menuIDs), oldCodes)
		if err != nil {
			return err
		}
		if err := verifyCodeRefs(oldCodes, menuRefs, apiRefs, lockedMenus, lockedAPIs); err != nil {
			return err
		}
		lockedAPIMap := make(map[uint]APIRecord, len(lockedAPIs))
		for _, api := range lockedAPIs {
			lockedAPIMap[api.ID] = api
		}
		for _, target := range targets {
			current, exists := lockedAPIMap[target.API.ID]
			if !exists || current.Deleted || current != target.API {
				return NewError(CodeConflict, nil)
			}
		}
		lockedMenuMap := make(map[uint]Menu, len(lockedMenus))
		for _, menu := range lockedMenus {
			lockedMenuMap[menu.ID] = menu
		}
		for _, menuID := range uniqueUintIDs(menuIDs) {
			if menu, exists := lockedMenuMap[menuID]; !exists || menu.Deleted {
				return NewError(CodeConflict, nil)
			}
		}
		lockedBindings, err := service.repository.MenusByAPIIDs(txCtx, targetAPIIDs, true)
		if err != nil {
			return err
		}
		for _, plan := range plans {
			currentMenus := menuRefIDs(lockedBindings[plan.target.API.ID])
			if plan.newCode == "" {
				if len(currentMenus) > 0 {
					return NewError(CodeConflict, nil)
				}
				continue
			}
			if plan.oldCode == plan.newCode {
				continue
			}
			if !sameUintIDs(plan.menuIDs, currentMenus) {
				return NewError(CodeConflict, nil)
			}
			currentLinked, err := service.repository.APIIDsByMenuIDs(txCtx, plan.menuIDs, true)
			if err != nil {
				return err
			}
			if !sameUintIDs(plan.linkedAPIIDs, uniqueUintIDs(currentLinked)) {
				return NewError(CodeConflict, nil)
			}
		}
		uniqueMenuIDs := uniqueUintIDs(menuIDs)
		beforeRoles, err := service.affectedRoleIDs(txCtx, uniqueMenuIDs, allCodes)
		if err != nil {
			return err
		}
		lockUsers, err := service.authorization.UserIDsByRoleIDs(txCtx, beforeRoles)
		if err != nil {
			return err
		}
		if err := service.authorization.LockAccessVersions(txCtx, uniqueUintIDs(lockUsers)); err != nil {
			return err
		}
		if guard != nil {
			if err := guard(txCtx); err != nil {
				return err
			}
		}
		for _, plan := range plans {
			if plan.newCode == "" {
				continue
			}
			if _, _, err := service.authorization.EnsurePermission(txCtx, PermissionSeed{
				Code: plan.newCode, Name: plan.target.API.Name, Group: plan.target.API.Group, Sort: plan.target.API.Sort,
			}); err != nil {
				return err
			}
			if plan.oldCode != "" && plan.oldCode != plan.newCode {
				if err := service.mergePermissionRoles(txCtx, plan.oldCode, plan.newCode); err != nil {
					return err
				}
			}
		}
		if err := apply(txCtx); err != nil {
			return err
		}
		for _, plan := range plans {
			if plan.newCode == "" || plan.oldCode == plan.newCode || len(plan.menuIDs) == 0 {
				continue
			}
			if err := service.repository.UpdateMenusPermCode(txCtx, plan.menuIDs, plan.newCode); err != nil {
				return err
			}
			if err := service.apis.SetPermissionCode(txCtx, plan.linkedAPIIDs, plan.newCode); err != nil {
				return err
			}
		}
		afterRoles, err := service.affectedRoleIDs(txCtx, uniqueMenuIDs, allCodes)
		if err != nil {
			return err
		}
		users, err := service.authorization.UserIDsByRoleIDs(txCtx, uniqueUintIDs(append(beforeRoles, afterRoles...)))
		if err != nil {
			return err
		}
		affectedUsers = uniqueUintIDs(users)
		if err := service.authorization.IncrementAccessVersions(txCtx, affectedUsers); err != nil {
			return err
		}
		for _, oldCode := range oldCodes {
			deleted, err := service.cleanupPermission(txCtx, oldCode, "", true)
			if err != nil {
				return err
			}
			if deleted {
				reclaimed = append(reclaimed, oldCode)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(affectedUsers) > 0 {
		service.postCommitInvalidate(ctx, affectedUsers)
	}
	return reclaimed, nil
}

func (service *Service) PruneAPIs(ctx context.Context, apiIDs []uint, guard func(context.Context) error, deleteMany func(context.Context, []uint) error) ([]string, error) {
	apiIDs = uniqueUintIDs(apiIDs)
	if len(apiIDs) == 0 {
		return nil, NewError(CodeConflict, nil)
	}
	var reclaimed []string
	var affectedUsers []uint
	err := service.transactions.Run(ctx, func(txCtx context.Context) error {
		reclaimed = nil
		affectedUsers = nil
		if apiSyncFromContext(txCtx) != nil {
			return NewError(CodeConflict, nil)
		}
		discovered, err := service.apis.ListByIDs(txCtx, apiIDs)
		if err != nil {
			return err
		}
		if len(discovered) != len(apiIDs) {
			return NewError(CodeConflict, nil)
		}
		bindings, err := service.repository.MenusByAPIIDs(txCtx, apiIDs, false)
		if err != nil {
			return err
		}
		for _, id := range apiIDs {
			if len(bindings[id]) > 0 {
				return NewError(CodeConflict, nil)
			}
		}
		var oldCodes []string
		for _, api := range discovered {
			if code := strings.TrimSpace(api.PermissionCode); code != "" {
				oldCodes = append(oldCodes, code)
			}
		}
		oldCodes = sortedUniqueCodes(oldCodes)
		menuRefs, apiRefs, err := service.inspectCodeRefs(txCtx, oldCodes)
		if err != nil {
			return err
		}
		if err := service.authorization.LockPermissions(txCtx, oldCodes); err != nil {
			return err
		}
		lockedAPIs, err := service.apis.LockDependencies(txCtx, apiIDs, oldCodes)
		if err != nil {
			return err
		}
		lockedMenus, err := service.repository.LockDependencies(txCtx, nil, oldCodes)
		if err != nil {
			return err
		}
		if err := verifyCodeRefs(oldCodes, menuRefs, apiRefs, lockedMenus, lockedAPIs); err != nil {
			return err
		}
		lockedAPIMap := make(map[uint]APIRecord, len(lockedAPIs))
		for _, api := range lockedAPIs {
			lockedAPIMap[api.ID] = api
		}
		for _, api := range discovered {
			current, exists := lockedAPIMap[api.ID]
			if !exists || current.Deleted || current != api {
				return NewError(CodeConflict, nil)
			}
		}
		lockedBindings, err := service.repository.MenusByAPIIDs(txCtx, apiIDs, true)
		if err != nil {
			return err
		}
		for _, id := range apiIDs {
			if len(lockedBindings[id]) > 0 {
				return NewError(CodeConflict, nil)
			}
		}
		roles, err := service.affectedRoleIDs(txCtx, nil, oldCodes)
		if err != nil {
			return err
		}
		users, err := service.authorization.UserIDsByRoleIDs(txCtx, roles)
		if err != nil {
			return err
		}
		affectedUsers = uniqueUintIDs(users)
		if err := service.authorization.LockAccessVersions(txCtx, affectedUsers); err != nil {
			return err
		}
		if guard != nil {
			if err := guard(txCtx); err != nil {
				return err
			}
		}
		if err := deleteMany(txCtx, apiIDs); err != nil {
			return err
		}
		if err := service.authorization.IncrementAccessVersions(txCtx, affectedUsers); err != nil {
			return err
		}
		for _, code := range oldCodes {
			deleted, err := service.cleanupPermission(txCtx, code, "", true)
			if err != nil {
				return err
			}
			if deleted {
				reclaimed = append(reclaimed, code)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(affectedUsers) > 0 {
		service.postCommitInvalidate(ctx, affectedUsers)
	}
	return reclaimed, nil
}

func (service *Service) inspectCodeRefs(ctx context.Context, codes []string) (map[string][]uint, map[string][]uint, error) {
	menuRefs := make(map[string][]uint, len(codes))
	apiRefs := make(map[string][]uint, len(codes))
	for _, code := range codes {
		menus, err := service.repository.ListByPermissionCode(ctx, code)
		if err != nil {
			return nil, nil, err
		}
		apis, err := service.apis.ListByPermissionCode(ctx, code)
		if err != nil {
			return nil, nil, err
		}
		menuRefs[code] = menuIDsWithCode(menus, code)
		apiRefs[code] = apiIDsWithCode(apis, code)
	}
	return menuRefs, apiRefs, nil
}

func verifyCodeRefs(codes []string, menuRefs, apiRefs map[string][]uint, lockedMenus []Menu, lockedAPIs []APIRecord) error {
	for _, code := range codes {
		if !sameUintIDs(menuRefs[code], menuIDsWithCode(lockedMenus, code)) ||
			!sameUintIDs(apiRefs[code], apiIDsWithCode(lockedAPIs, code)) {
			return NewError(CodeConflict, nil)
		}
	}
	return nil
}

func menuRefIDs(refs []MenuRef) []uint {
	ids := make([]uint, 0, len(refs))
	for _, ref := range refs {
		ids = append(ids, ref.ID)
	}
	return uniqueUintIDs(ids)
}

func sortedUniqueCodes(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func uniqueMapUintKeys(values map[uint]struct{}) []uint {
	ids := make([]uint, 0, len(values))
	for id := range values {
		if id != 0 {
			ids = append(ids, id)
		}
	}
	return uniqueUintIDs(ids)
}
