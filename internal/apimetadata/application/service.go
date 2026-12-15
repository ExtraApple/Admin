package application

import (
	"context"
	"strings"

	"admin/internal/apimetadata/domain"
)

type Service struct {
	core        *Core
	coordinator PermissionCoordinator
	routes      RouteSource
}

type ServiceOption func(*Service)

func WithRouteSource(routes RouteSource) ServiceOption {
	return func(service *Service) {
		service.routes = routes
	}
}

func NewService(core *Core, coordinator PermissionCoordinator, options ...ServiceOption) *Service {
	service := &Service{core: core, coordinator: coordinator}
	for _, option := range options {
		option(service)
	}
	return service
}
func (service *Service) List(ctx context.Context, page, size int, filter Filter) ([]domain.API, int64, error) {
	filter.RouteState = strings.TrimSpace(filter.RouteState)
	if filter.RouteState != "" {
		return service.listByRouteState(ctx, page, size, filter)
	}
	apis, total, err := service.core.List(ctx, page, size, filter)
	if err != nil {
		return nil, 0, err
	}
	apis, err = service.projectRouteStates(ctx, apis)
	return apis, total, err
}

func (service *Service) listByRouteState(ctx context.Context, page, size int, filter Filter) ([]domain.API, int64, error) {
	if !isSupportedRouteState(filter.RouteState) {
		return nil, 0, NewError(CodeValidationInvalid, nil)
	}
	page, size = normalizePage(page, size)
	apis, err := service.core.ListAll(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	apis, err = service.projectRouteStates(ctx, apis)
	if err != nil {
		return nil, 0, err
	}
	filtered := make([]domain.API, 0, len(apis))
	for _, api := range apis {
		if api.RouteState == filter.RouteState {
			filtered = append(filtered, api)
		}
	}
	total := int64(len(filtered))
	start := (page - 1) * size
	if start >= len(filtered) {
		return []domain.API{}, total, nil
	}
	end := start + size
	if end > len(filtered) {
		end = len(filtered)
	}
	return filtered[start:end], total, nil
}

func (service *Service) Get(ctx context.Context, id uint) (domain.API, error) {
	api, err := service.core.Get(ctx, id)
	if err != nil {
		return domain.API{}, err
	}
	projected, err := service.projectRouteStates(ctx, []domain.API{api})
	if err != nil {
		return domain.API{}, err
	}
	return projected[0], nil
}

func (service *Service) Create(ctx context.Context, input CreateInput) (domain.API, error) {
	return service.core.Create(ctx, input)
}

func (service *Service) Update(ctx context.Context, id uint, input UpdateInput) (domain.API, error) {
	guard := func(transactionContext context.Context) error {
		return service.verifyAPIFingerprint(transactionContext, input.ExpectedFingerprint, ImpactPreviewInput{Operation: ImpactUpdateAPI, APIID: id, Update: input})
	}
	if input.PermissionCode == nil || service.coordinator == nil {
		return service.core.UpdateWithGuard(ctx, id, input, guard)
	}
	var updated domain.API
	err := service.coordinator.ChangeAPICodeGuarded(ctx, id, strings.TrimSpace(*input.PermissionCode), guard, func(transactionContext context.Context) error {
		var err error
		updated, err = service.core.Update(transactionContext, id, input)
		return err
	})
	return updated, err
}

func (service *Service) Delete(ctx context.Context, id uint, expectedFingerprints ...string) error {
	expectedFingerprint := optionalAPIFingerprint(expectedFingerprints)
	guard := func(transactionContext context.Context) error {
		return service.verifyAPIFingerprint(transactionContext, expectedFingerprint, ImpactPreviewInput{Operation: ImpactDeleteAPI, APIID: id})
	}
	if service.coordinator == nil {
		return service.core.DeleteWithGuard(ctx, id, guard)
	}
	return service.coordinator.DeleteAPI(ctx, id, func(transactionContext context.Context) error {
		return service.core.DeleteWithGuard(transactionContext, id, guard)
	})
}

func (service *Service) Groups(ctx context.Context) ([]domain.GroupOption, error) {
	return service.core.Groups(ctx)
}

func (service *Service) Methods() []MethodOption {
	return service.core.Methods()
}

func (service *Service) GenerateMenuButton(ctx context.Context, apiID, parentID uint, name string, sort int, expectedFingerprints ...string) (Button, error) {
	if service.coordinator == nil {
		return Button{}, NewError(CodeInternalError, nil)
	}
	expectedFingerprint := optionalAPIFingerprint(expectedFingerprints)
	guard := func(transactionContext context.Context) error {
		return service.verifyAPIFingerprint(transactionContext, expectedFingerprint, ImpactPreviewInput{Operation: ImpactGenerateMenuButton, APIID: apiID, ButtonParentID: parentID, ButtonName: name, ButtonSort: sort})
	}
	return service.coordinator.CreateButtonGuarded(ctx, apiID, parentID, name, sort, guard)
}

func (service *Service) SyncPermissions(ctx context.Context, expectedFingerprints ...string) (PermSyncResult, error) {
	expectedFingerprint := optionalAPIFingerprint(expectedFingerprints)
	if service.routes == nil || service.coordinator == nil || service.core.transactions == nil {
		return PermSyncResult{}, NewError(CodeInternalError, nil)
	}
	var result PermSyncResult
	err := service.core.transactions.Run(ctx, func(transactionContext context.Context) error {
		plan, err := service.collectPermSyncPlan(transactionContext)
		if err != nil {
			return err
		}
		const (
			existedBefore uint8 = 1 << iota
			existedActiveBefore
			retainedAfter
		)
		codes := make([]string, 0, len(plan.targets))
		clearCodes := make([]string, 0, len(plan.clearItems))
		ensureCodes := make([]string, 0, len(plan.targets))
		codeStates := make(map[string]uint8, len(plan.targets))
		clearSeen := make(map[string]struct{}, len(plan.clearItems))
		ensureSeen := make(map[string]struct{}, len(plan.targets))
		for _, target := range plan.targets {
			if target.Clear {
				oldCode := strings.TrimSpace(target.API.PermissionCode)
				if oldCode == "" {
					continue
				}
				if _, seen := codeStates[oldCode]; !seen {
					codes = append(codes, oldCode)
					codeStates[oldCode] = 0
				}
				if _, seen := clearSeen[oldCode]; !seen {
					clearSeen[oldCode] = struct{}{}
					clearCodes = append(clearCodes, oldCode)
				}
				continue
			}
			code := strings.TrimSpace(target.Code)
			if code == "" {
				continue
			}
			if _, seen := codeStates[code]; !seen {
				codes = append(codes, code)
				codeStates[code] = 0
			}
			if _, seen := ensureSeen[code]; !seen {
				ensureSeen[code] = struct{}{}
				ensureCodes = append(ensureCodes, code)
			}
		}
		attempt := PermSyncResult{Created: make([]string, 0, len(ensureCodes)), Blocked: plan.blocked}
		err = service.coordinator.WithAPIPermissionSync(transactionContext, plan.targets, func(preparedContext context.Context) error {
			if err := service.verifyAPIFingerprint(preparedContext, expectedFingerprint, ImpactPreviewInput{Operation: ImpactSyncPermissions}); err != nil {
				return err
			}
			if len(plan.targets) == 0 && len(plan.blocked) > 0 {
				return NewError(CodeConflict, nil)
			}
			before, err := service.coordinator.ExistingPermissionCodes(preparedContext, codes, true)
			if err != nil {
				return NewError(CodeInternalError, err)
			}
			for _, code := range before {
				codeStates[code] |= existedBefore
			}
			if len(clearCodes) > 0 {
				beforeActive, err := service.coordinator.ExistingPermissionCodes(preparedContext, clearCodes, false)
				if err != nil {
					return NewError(CodeInternalError, err)
				}
				for _, code := range beforeActive {
					codeStates[code] |= existedActiveBefore
				}
			}
			for _, target := range plan.targets {
				if target.Clear {
					empty := ""
					if err := service.coordinator.ChangeAPIPermissionCode(preparedContext, target.API.ID, "", func(updateContext context.Context) error {
						_, err := service.core.Update(updateContext, target.API.ID, UpdateInput{PermissionCode: &empty})
						return err
					}); err != nil {
						return err
					}
					attempt.Cleared++
					continue
				}
				api := target.API
				code := strings.TrimSpace(api.PermissionCode)
				if code == "" {
					code = target.Code
					if err := service.coordinator.ChangeAPIPermissionCode(preparedContext, api.ID, code, func(updateContext context.Context) error {
						_, err := service.core.Update(updateContext, api.ID, UpdateInput{PermissionCode: &code})
						return err
					}); err != nil {
						return err
					}
					api.PermissionCode = code
					attempt.Updated++
				}
				if _, err := service.coordinator.EnsureAPIPermission(preparedContext, api); err != nil {
					return err
				}
			}
			after, err := service.coordinator.ExistingPermissionCodes(preparedContext, codes, false)
			if err != nil {
				return NewError(CodeInternalError, err)
			}
			for _, code := range after {
				codeStates[code] |= retainedAfter
			}
			for _, code := range ensureCodes {
				if (codeStates[code]&existedBefore) == 0 && (codeStates[code]&retainedAfter) != 0 {
					attempt.Created = append(attempt.Created, code)
				}
			}
			for _, code := range clearCodes {
				if (codeStates[code]&existedActiveBefore) != 0 && (codeStates[code]&retainedAfter) == 0 {
					attempt.Reclaimed = append(attempt.Reclaimed, code)
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		result = attempt
		return nil
	})
	if err != nil {
		return PermSyncResult{}, err
	}
	return result, nil
}

func DerivePermissionCode(method, path string) string {
	code := strings.TrimPrefix(path, "/api/")
	code = strings.ReplaceAll(code, ":", "")
	code = strings.ReplaceAll(code, "/", ".")
	code = strings.Trim(code, ".")
	return strings.ToLower(code + "." + strings.ToUpper(method))
}
