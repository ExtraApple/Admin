package application

import (
	"context"

	"admin/internal/apimetadata/domain"
)

type CreateInput struct {
	Name           string
	Method         string
	Path           string
	Group          string
	PermissionCode string
	Remark         string
	Sort           int
	Status         *int
	NeedAuth       *int
	NeedAudit      *int
}

type UpdateInput struct {
	Name                *string
	Method              *string
	Path                *string
	Group               *string
	PermissionCode      *string
	Remark              *string
	Sort                *int
	Status              *int
	NeedAuth            *int
	NeedAudit           *int
	ExpectedFingerprint string
}

type MethodOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type Button struct {
	ID             uint   `json:"id"`
	ParentID       uint   `json:"parent_id"`
	Name           string `json:"name"`
	Path           string `json:"path"`
	Component      string `json:"component"`
	Icon           string `json:"icon"`
	PermissionCode string `json:"permission_code"`
	Sort           int    `json:"sort"`
	Type           int    `json:"type"`
	Status         int    `json:"status"`
}

type RouteFact struct {
	Method                string
	Path                  string
	Name                  string
	Group                 string
	Authenticated         bool
	PermissionControlled  bool
	DefaultPermissionCode string
	NeedAudit             bool
}

type RouteSource interface {
	Routes(context.Context) ([]RouteFact, error)
}

type BlockedAPI struct {
	APIID  uint        `json:"api_id"`
	Name   string      `json:"name,omitempty"`
	Method string      `json:"method"`
	Path   string      `json:"path"`
	Menus  []BoundMenu `json:"menus"`
}

type ClearAPIItem struct {
	APIID          uint   `json:"api_id"`
	Name           string `json:"name,omitempty"`
	Method         string `json:"method"`
	Path           string `json:"path"`
	PermissionCode string `json:"permission_code"`
}

type AlignAPIItem struct {
	APIID                  uint   `json:"api_id"`
	Name                   string `json:"name,omitempty"`
	Method                 string `json:"method"`
	Path                   string `json:"path"`
	CurrentNeedAuth        int    `json:"current_need_auth"`
	ExpectedNeedAuth       int    `json:"expected_need_auth"`
	CurrentPermissionCode  string `json:"current_permission_code"`
	ExpectedPermissionCode string `json:"expected_permission_code"`
}

type PruneAPIItem struct {
	APIID          uint   `json:"api_id"`
	Name           string `json:"name,omitempty"`
	Method         string `json:"method"`
	Path           string `json:"path"`
	PermissionCode string `json:"permission_code,omitempty"`
}

type PermSyncResult struct {
	Created   []string     `json:"created"`
	Updated   int          `json:"updated_api"`
	Cleared   int          `json:"cleared_api,omitempty"`
	Reclaimed []string     `json:"reclaimed_permissions,omitempty"`
	Blocked   []BlockedAPI `json:"blocked,omitempty"`
}

type AlignInput struct {
	APIIDs              []uint
	ExpectedFingerprint string
}

type AlignResult struct {
	Aligned   []domain.API
	Reclaimed []string
	Blocked   []BlockedAPI
}

type PruneResult struct {
	DeletedIDs []uint
	Reclaimed  []string
	Blocked    []BlockedAPI
}
