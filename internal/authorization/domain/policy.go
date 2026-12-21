package domain

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

type ScopeLevel string

const (
	ScopeLevelGlobal ScopeLevel = "global"
	ScopeLevelScoped ScopeLevel = "scoped"
)

type BindingScope string

const (
	BindingGlobal  BindingScope = "global"
	BindingSelf    BindingScope = "self"
	BindingOrg     BindingScope = "org"
	BindingOrgTree BindingScope = "org_tree"
)

func ParseScopeLevel(value string) (ScopeLevel, error) {
	if value == "" {
		return ScopeLevelScoped, nil
	}
	level := ScopeLevel(value)
	switch level {
	case ScopeLevelGlobal, ScopeLevelScoped:
		return level, nil
	default:
		return "", fmt.Errorf("角色模板层级不合法")
	}
}

func ParseBindingScope(value string) (BindingScope, error) {
	scope := BindingScope(value)
	switch scope {
	case BindingGlobal, BindingSelf, BindingOrg, BindingOrgTree:
		return scope, nil
	default:
		return "", fmt.Errorf("绑定作用域不合法")
	}
}

func ValidBinding(level ScopeLevel, scope BindingScope, orgID uint) bool {
	switch scope {
	case BindingGlobal, BindingSelf:
		if orgID != 0 {
			return false
		}
	case BindingOrg, BindingOrgTree:
		if orgID == 0 {
			return false
		}
	default:
		return false
	}
	switch level {
	case ScopeLevelGlobal:
		return scope == BindingGlobal
	case ScopeLevelScoped:
		return true
	default:
		return false
	}
}

func IsProtectedRole(code string) bool { return strings.TrimSpace(code) == "admin" }

func IsGlobalAdmin(roleCode string, scope BindingScope, orgID uint) bool {
	return IsProtectedRole(roleCode) && scope == BindingGlobal && orgID == 0
}

type PermissionCode struct{ value string }

func NewPermissionCode(value string) (PermissionCode, error) {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 100 {
		return PermissionCode{}, errors.New("权限码不合法")
	}
	for _, character := range value {
		if unicode.IsControl(character) {
			return PermissionCode{}, errors.New("权限码不合法")
		}
	}
	return PermissionCode{value: value}, nil
}

func (code PermissionCode) String() string { return code.value }

type Principal struct{ UserID uint }

type AccessSnapshot struct {
	Principal   Principal
	Roles       []string
	Permissions []string
	Version     int
	Admin       bool
}

func (snapshot AccessSnapshot) IsAdmin() bool { return snapshot.Admin }

type UserScope struct {
	All     bool
	UserIDs []uint
}

func AllUsersScope() UserScope { return UserScope{All: true} }

func UserScopeForSelf(userID uint) UserScope {
	if userID == 0 {
		return UserScope{}
	}
	return UserScope{UserIDs: []uint{userID}}
}

func UserScopeForIDs(ids []uint) UserScope { return UserScope{UserIDs: uniqueIDs(ids)} }

type OrganizationScope struct {
	All             bool
	OrganizationIDs []uint
}

func AllOrganizationsScope() OrganizationScope { return OrganizationScope{All: true} }

func OrganizationScopeForSelf() OrganizationScope { return OrganizationScope{} }

func OrganizationScopeForIDs(ids []uint) OrganizationScope {
	return OrganizationScope{OrganizationIDs: uniqueIDs(ids)}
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
	return result
}
