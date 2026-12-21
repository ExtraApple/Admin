package domain_test

import (
	"testing"

	"admin/internal/authorization/domain"
)

func TestScopeLevelAndBindingValidation(t *testing.T) {
	defaultLevel, err := domain.ParseScopeLevel("")
	if err != nil || defaultLevel != domain.ScopeLevelScoped {
		t.Fatalf("empty scope level = %q, %v; want scoped", defaultLevel, err)
	}
	for _, level := range []domain.ScopeLevel{domain.ScopeLevelGlobal, domain.ScopeLevelScoped} {
		parsed, err := domain.ParseScopeLevel(string(level))
		if err != nil || parsed != level {
			t.Fatalf("ParseScopeLevel(%q) = %q, %v", level, parsed, err)
		}
	}
	if _, err := domain.ParseScopeLevel("unknown"); err == nil {
		t.Fatal("invalid scope level accepted")
	}

	if _, err := domain.ParseBindingScope(""); err == nil {
		t.Fatal("empty binding scope accepted")
	}
	for _, scope := range []domain.BindingScope{
		domain.BindingGlobal,
		domain.BindingSelf,
		domain.BindingOrg,
		domain.BindingOrgTree,
	} {
		parsed, err := domain.ParseBindingScope(string(scope))
		if err != nil || parsed != scope {
			t.Fatalf("ParseBindingScope(%q) = %q, %v", scope, parsed, err)
		}
	}
	if _, err := domain.ParseBindingScope("custom"); err == nil {
		t.Fatal("legacy custom binding scope accepted")
	}

	cases := []struct {
		level domain.ScopeLevel
		scope domain.BindingScope
		orgID uint
		want  bool
	}{
		{domain.ScopeLevelGlobal, domain.BindingGlobal, 0, true},
		{domain.ScopeLevelGlobal, domain.BindingGlobal, 1, false},
		{domain.ScopeLevelGlobal, domain.BindingSelf, 0, false},
		{domain.ScopeLevelGlobal, domain.BindingOrg, 1, false},
		{domain.ScopeLevelGlobal, domain.BindingOrgTree, 1, false},
		{domain.ScopeLevelScoped, domain.BindingGlobal, 0, true},
		{domain.ScopeLevelScoped, domain.BindingSelf, 0, true},
		{domain.ScopeLevelScoped, domain.BindingSelf, 2, false},
		{domain.ScopeLevelScoped, domain.BindingOrg, 0, false},
		{domain.ScopeLevelScoped, domain.BindingOrg, 2, true},
		{domain.ScopeLevelScoped, domain.BindingOrgTree, 0, false},
		{domain.ScopeLevelScoped, domain.BindingOrgTree, 2, true},
	}
	for _, tc := range cases {
		if got := domain.ValidBinding(tc.level, tc.scope, tc.orgID); got != tc.want {
			t.Fatalf("ValidBinding(%q, %q, %d) = %v; want %v", tc.level, tc.scope, tc.orgID, got, tc.want)
		}
	}

	if !domain.IsGlobalAdmin("admin", domain.BindingGlobal, 0) {
		t.Fatal("global admin binding should be recognized")
	}
	if domain.IsGlobalAdmin("admin", domain.BindingOrg, 1) || domain.IsGlobalAdmin("user", domain.BindingGlobal, 0) {
		t.Fatal("non-global or non-admin binding must not satisfy IsGlobalAdmin")
	}

	self := domain.UserScopeForSelf(42)
	if self.All || len(self.UserIDs) != 1 || self.UserIDs[0] != 42 {
		t.Fatalf("self user scope = %#v", self)
	}
	orgSelf := domain.OrganizationScopeForSelf()
	if orgSelf.All || len(orgSelf.OrganizationIDs) != 0 {
		t.Fatalf("self organization scope = %#v", orgSelf)
	}
	allUsers := domain.AllUsersScope()
	if !allUsers.All || len(allUsers.UserIDs) != 0 {
		t.Fatalf("all user scope = %#v", allUsers)
	}
}

func TestPermissionCodeNormalizesAndRejectsInvalidValues(t *testing.T) {
	code, err := domain.NewPermissionCode("  admin.users.get ")
	if err != nil || code.String() != "admin.users.get" {
		t.Fatalf("normalized code = %q, %v", code.String(), err)
	}
	if _, err := domain.NewPermissionCode(""); err == nil {
		t.Fatal("empty permission code accepted")
	}
	if _, err := domain.NewPermissionCode("\n"); err == nil {
		t.Fatal("control-only permission code accepted")
	}
}

func TestAdminRoleIsProtected(t *testing.T) {
	if !domain.IsProtectedRole("admin") {
		t.Fatal("admin role is not protected")
	}
	if domain.IsProtectedRole("administrator") {
		t.Fatal("non-admin role was protected")
	}
}
