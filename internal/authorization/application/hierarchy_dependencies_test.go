package application_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	authgorm "admin/internal/authorization/adapters/gorm"
	"admin/internal/authorization/application"
	"admin/internal/authorization/domain"
	"admin/internal/organization"
)

func hierarchyDependencyService(fixture authorizationFixture, repository application.Repository, organizations application.OrganizationScopeReader) *application.Service {
	return application.NewService(repository, fixture.transactions, organizations, fixture.users, fixture.versions, nil, nil, fixture.users, fixture.roleMenus)
}

func hierarchyDependencyUnit(t *testing.T, fixture authorizationFixture, code string, parentID uint) organization.Unit {
	t.Helper()
	unit := organization.Unit{Name: code, Code: code, ParentID: parentID, Status: 1}
	if err := fixture.organizations.CreateUnit(context.Background(), &unit); err != nil {
		t.Fatal(err)
	}
	return unit
}

// DependentUserIDs depends exclusively on enabled non-admin org_tree role bindings
// anchored on changed roots, completely decoupled from user_organizations.
func TestHierarchyDependenciesUseOrgTreeBindingsDecoupledFromMemberships(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()
	common := hierarchyDependencyUnit(t, fixture, "common", 0)
	oldRoot := hierarchyDependencyUnit(t, fixture, "old", common.ID)
	newRoot := hierarchyDependencyUnit(t, fixture, "new", common.ID)
	moved := hierarchyDependencyUnit(t, fixture, "moved", oldRoot.ID)
	unrelated := hierarchyDependencyUnit(t, fixture, "unrelated", 0)

	activeRole := createAssignmentRole(t, fixture, "active-role", 1, domain.ScopeLevelScoped)
	duplicateRole := createAssignmentRole(t, fixture, "dup-role", 1, domain.ScopeLevelScoped)
	disabledRole := createAssignmentRole(t, fixture, "disabled-role", 0, domain.ScopeLevelScoped)
	deletedRole := createAssignmentRole(t, fixture, "deleted-role", 1, domain.ScopeLevelScoped)
	missingRole := createAssignmentRole(t, fixture, "missing-role", 1, domain.ScopeLevelScoped)
	globalRole := createAssignmentRole(t, fixture, "global-role", 1, domain.ScopeLevelGlobal)
	adminRole := createAssignmentRole(t, fixture, "admin", 1, domain.ScopeLevelGlobal)

	type bindingSpec struct {
		roleID    uint
		scopeType domain.BindingScope
		orgID     uint
	}
	cases := []struct {
		userID      uint
		memberOrgs  []uint // deliberately independent from role bindings
		bindings    []bindingSpec
		wantInvalid bool
	}{
		// User 20: org_tree on oldRoot, ZERO user_organizations membership -> MUST still be invalidated!
		{20, nil, []bindingSpec{{activeRole.ID, domain.BindingOrgTree, oldRoot.ID}}, true},
		// User 21: org_tree on newRoot -> invalidated
		{21, nil, []bindingSpec{{activeRole.ID, domain.BindingOrgTree, newRoot.ID}}, true},
		// User 22: holds global role AND org_tree on oldRoot -> individual org_tree dependency still invalidates
		{22, nil, []bindingSpec{{globalRole.ID, domain.BindingGlobal, 0}, {activeRole.ID, domain.BindingOrgTree, oldRoot.ID}}, true},
		// User 23: two org_tree bindings on oldRoot & newRoot -> deduplicated once
		{23, nil, []bindingSpec{{activeRole.ID, domain.BindingOrgTree, oldRoot.ID}, {duplicateRole.ID, domain.BindingOrgTree, newRoot.ID}}, true},
		// User 24: org_tree on common ancestor -> NOT invalidated
		{24, []uint{oldRoot.ID}, []bindingSpec{{activeRole.ID, domain.BindingOrgTree, common.ID}}, false},
		// User 25: org_tree on unrelated root, even though member of oldRoot -> NOT invalidated
		{25, []uint{oldRoot.ID}, []bindingSpec{{activeRole.ID, domain.BindingOrgTree, unrelated.ID}}, false},
		// User 26: disabled role org_tree on oldRoot -> NOT invalidated
		{26, nil, []bindingSpec{{disabledRole.ID, domain.BindingOrgTree, oldRoot.ID}}, false},
		// User 27: deleted role org_tree on oldRoot -> NOT invalidated
		{27, nil, []bindingSpec{{deletedRole.ID, domain.BindingOrgTree, oldRoot.ID}}, false},
		// User 28: single-org binding on oldRoot -> NOT invalidated (org does not cover descendants)
		{28, []uint{oldRoot.ID}, []bindingSpec{{activeRole.ID, domain.BindingOrg, oldRoot.ID}}, false},
		// User 29: self binding while member of oldRoot -> NOT invalidated
		{29, []uint{oldRoot.ID}, []bindingSpec{{activeRole.ID, domain.BindingSelf, 0}}, false},
		// User 30: global binding while member of oldRoot -> NOT invalidated
		{30, []uint{oldRoot.ID}, []bindingSpec{{globalRole.ID, domain.BindingGlobal, 0}}, false},
		// User 31: admin(global) only -> NOT invalidated
		{31, []uint{oldRoot.ID}, []bindingSpec{{adminRole.ID, domain.BindingGlobal, 0}}, false},
		// User 32: admin(global) + activeRole(org_tree, oldRoot) -> invalidated
		{32, nil, []bindingSpec{{adminRole.ID, domain.BindingGlobal, 0}, {activeRole.ID, domain.BindingOrgTree, oldRoot.ID}}, true},
		// User 33: org_tree on moved node itself -> NOT invalidated (changed roots are oldRoot, newRoot)
		{33, nil, []bindingSpec{{activeRole.ID, domain.BindingOrgTree, moved.ID}}, false},
		// User 34: missing (hard-deleted) role org_tree -> NOT invalidated
		{34, nil, []bindingSpec{{missingRole.ID, domain.BindingOrgTree, oldRoot.ID}}, false},
		// User 35: member of oldRoot with no bindings -> NOT invalidated
		{35, []uint{oldRoot.ID}, nil, false},
	}

	wantIDs := []uint{}
	for _, tc := range cases {
		if len(tc.memberOrgs) > 0 {
			memberships := make([]organization.Membership, len(tc.memberOrgs))
			for i, orgID := range tc.memberOrgs {
				memberships[i] = organization.Membership{UserID: tc.userID, OrganizationID: orgID}
			}
			if err := fixture.organizations.CreateMemberships(ctx, memberships); err != nil {
				t.Fatal(err)
			}
		}
		for _, spec := range tc.bindings {
			if err := addFixtureBinding(ctx, fixture.repository, tc.userID, spec.roleID, spec.scopeType, spec.orgID); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := fixture.versions.Ensure(ctx, tc.userID); err != nil {
			t.Fatal(err)
		}
		if tc.wantInvalid {
			wantIDs = append(wantIDs, tc.userID)
		}
	}
	if err := fixture.db.Delete(&authgorm.Role{}, deletedRole.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.Unscoped().Delete(&authgorm.Role{}, missingRole.ID).Error; err != nil {
		t.Fatal(err)
	}

	service := hierarchyDependencyService(fixture, fixture.repository, organizationScopeReaderForTest(fixture))
	var gotIDs []uint
	err := fixture.transactions.Run(ctx, func(tx context.Context) error {
		return organizationScopeReaderForTest(fixture).WithLockedHierarchy(tx, func(tx context.Context) error {
			var err error
			gotIDs, err = service.DependentUserIDs(tx, []uint{oldRoot.ID, newRoot.ID})
			if err != nil {
				return err
			}
			return fixture.versions.Increment(tx, gotIDs)
		})
	})
	if err != nil {
		t.Fatalf("DependentUserIDs error = %v", err)
	}
	if !reflect.DeepEqual(gotIDs, wantIDs) {
		t.Fatalf("DependentUserIDs = %v; want %v", gotIDs, wantIDs)
	}
	for _, tc := range cases {
		wantVer := 1
		if tc.wantInvalid {
			wantVer = 2
		}
		if ver, err := fixture.versions.Current(ctx, tc.userID); err != nil || ver != wantVer {
			t.Fatalf("user %d version = %d, %v; want %d", tc.userID, ver, err, wantVer)
		}
	}
}

type failingHierarchyFacts struct {
	application.Repository
	stage   string
	failure error
	locked  bool
}

func (repository *failingHierarchyFacts) OrgTreeRefBindings(ctx context.Context, ids []uint, lock bool) ([]domain.RoleBinding, error) {
	if repository.stage == "references" && !lock {
		return nil, repository.failure
	}
	if repository.stage == "recheck" && lock && repository.locked {
		return nil, repository.failure
	}
	return repository.Repository.OrgTreeRefBindings(ctx, ids, lock)
}

func (repository *failingHierarchyFacts) LockRoles(ctx context.Context, ids []uint) ([]domain.Role, error) {
	if repository.stage == "metadata" {
		return nil, repository.failure
	}
	roles, err := repository.Repository.LockRoles(ctx, ids)
	repository.locked = true
	return roles, err
}

func TestHierarchyDependencyFactFailuresRollBackCallerRelationsAndVersions(t *testing.T) {
	for _, stage := range []string{"references", "metadata", "recheck"} {
		t.Run(stage, func(t *testing.T) {
			fixture := newAuthorizationFixture(t)
			ctx := context.Background()
			root := hierarchyDependencyUnit(t, fixture, "root", 0)
			child := createAssignmentRole(t, fixture, "child", 1, domain.ScopeLevelScoped)
			extra := createAssignmentRole(t, fixture, "extra", 1, domain.ScopeLevelScoped)
			if err := addFixtureBinding(ctx, fixture.repository, 20, child.ID, domain.BindingOrgTree, root.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := fixture.versions.Ensure(ctx, 20); err != nil {
				t.Fatal(err)
			}
			beforeRows := bindingRows(t, fixture)
			beforeVersions := membershipVersionRows(t, fixture)
			failure := errors.New("hierarchy dependency " + stage + " failure")
			repository := &failingHierarchyFacts{Repository: fixture.repository, stage: stage, failure: failure}
			organizations := organizationScopeReaderForTest(fixture)
			service := hierarchyDependencyService(fixture, repository, organizations)
			err := fixture.transactions.Run(ctx, func(tx context.Context) error {
				if err := addFixtureBinding(tx, fixture.repository, 20, extra.ID, domain.BindingSelf, 0); err != nil {
					return err
				}
				if _, err := fixture.versions.EnsureAndIncrement(tx, 20); err != nil {
					return err
				}
				return organizations.WithLockedHierarchy(tx, func(tx context.Context) error {
					_, err := service.DependentUserIDs(tx, []uint{root.ID})
					return err
				})
			})
			if code, ok := application.CodeOf(err); !ok || code != application.CodeInternalError || !errors.Is(err, failure) {
				t.Fatalf("%s failure = %v, want wrapped internal error with original cause", stage, err)
			}
			if rows := bindingRows(t, fixture); !reflect.DeepEqual(rows, beforeRows) {
				t.Fatalf("%s failure committed caller bindings: %v -> %v", stage, beforeRows, rows)
			}
			if versions := membershipVersionRows(t, fixture); !reflect.DeepEqual(versions, beforeVersions) {
				t.Fatalf("%s failure committed caller versions: %v -> %v", stage, beforeVersions, versions)
			}
		})
	}
}

type afterHierarchyRoleLock struct {
	application.Repository
	after func(context.Context) error
}

func (repository afterHierarchyRoleLock) LockRoles(ctx context.Context, ids []uint) ([]domain.Role, error) {
	roles, err := repository.Repository.LockRoles(ctx, ids)
	if err != nil {
		return nil, err
	}
	if err := repository.after(ctx); err != nil {
		return nil, err
	}
	return roles, nil
}

func TestHierarchyDependencyReferenceRecheckRejectsNewLowerRoleAndRollsBack(t *testing.T) {
	fixture := newAuthorizationFixture(t)
	ctx := context.Background()
	root := hierarchyDependencyUnit(t, fixture, "root", 0)
	lower := createAssignmentRole(t, fixture, "lower", 1, domain.ScopeLevelScoped)
	candidate := createAssignmentRole(t, fixture, "candidate", 1, domain.ScopeLevelScoped)
	if err := addFixtureBinding(ctx, fixture.repository, 20, candidate.ID, domain.BindingOrgTree, root.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.versions.Ensure(ctx, 20); err != nil {
		t.Fatal(err)
	}
	beforeRows := bindingRows(t, fixture)
	beforeVersions := membershipVersionRows(t, fixture)
	organizations := organizationScopeReaderForTest(fixture)
	service := hierarchyDependencyService(fixture, afterHierarchyRoleLock{
		Repository: fixture.repository,
		after: func(tx context.Context) error {
			return addFixtureBinding(tx, fixture.repository, 20, lower.ID, domain.BindingOrgTree, root.ID)
		},
	}, organizations)
	err := fixture.transactions.Run(ctx, func(tx context.Context) error {
		return organizations.WithLockedHierarchy(tx, func(tx context.Context) error {
			_, err := service.DependentUserIDs(tx, []uint{root.ID})
			return err
		})
	})
	if code, ok := application.CodeOf(err); !ok || code != application.CodeConflict {
		t.Fatalf("concurrent new lower role error = %v; want %q", err, application.CodeConflict)
	}
	if rows := bindingRows(t, fixture); !reflect.DeepEqual(rows, beforeRows) {
		t.Fatalf("recheck conflict mutated bindings: %v -> %v", beforeRows, rows)
	}
	if versions := membershipVersionRows(t, fixture); !reflect.DeepEqual(versions, beforeVersions) {
		t.Fatalf("recheck conflict mutated versions: %v -> %v", beforeVersions, versions)
	}
}
