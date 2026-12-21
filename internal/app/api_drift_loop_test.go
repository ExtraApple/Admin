package app

import (
	"context"
	"reflect"
	"testing"

	apigorm "admin/internal/apimetadata/adapters/gorm"
	apiapplication "admin/internal/apimetadata/application"
	authgorm "admin/internal/authorization/adapters/gorm"
	"admin/internal/identity"
	"admin/internal/navigation"
	"admin/internal/routecatalog"

	"gorm.io/gorm"
)

func TestAPIDriftExpectedFieldsProjection(t *testing.T) {
	fixture := newAtomicSyncFixture(t)
	apis := []apigorm.API{
		{Model: gorm.Model{ID: 1}, Name: "Public", Method: "GET", Path: "/api/public", NeedAuth: 1},
		{Model: gorm.Model{ID: 2}, Name: "Profile", Method: "GET", Path: "/api/user/profile", NeedAuth: 1, PermissionCode: "user.profile.get"},
		{Model: gorm.Model{ID: 3}, Name: "Users", Method: "GET", Path: "/api/admin/users", NeedAuth: 1, PermissionCode: "admin.users.get"},
		{Model: gorm.Model{ID: 4}, Name: "Legacy", Method: "GET", Path: "/api/deprecated/old", NeedAuth: 1, PermissionCode: "legacy.old"},
	}
	atomicSyncCreate(t, fixture.db, &apis)
	if err := fixture.db.Model(&apigorm.API{}).Where("id = ?", 1).Update("need_auth", 0).Error; err != nil {
		t.Fatalf("mark public API: %v", err)
	}
	fixture.routeSource.Set([]routecatalog.Descriptor{
		{Method: "GET", Path: "/api/public", Access: routecatalog.Public},
		{Method: "GET", Path: "/api/user/profile", Access: routecatalog.Authenticated},
		{Method: "GET", Path: "/api/admin/users", Access: routecatalog.PermissionControlled, DefaultPermissionCode: "admin.users.get"},
	})

	ctx := context.Background()
	listed, total, err := fixture.composition.APIService.List(ctx, 1, 20, apiapplication.Filter{})
	if err != nil || total != 4 {
		t.Fatalf("List() = (%d, %d, %v)", len(listed), total, err)
	}
	byID := make(map[uint]apiapplication.RouteFact)
	_ = byID
	for _, item := range listed {
		switch item.ID {
		case 1:
			if item.RouteState != apiapplication.RouteStateMatched || item.ExpectedNeedAuth == nil || *item.ExpectedNeedAuth != 0 || item.ExpectedPermissionCode == nil || *item.ExpectedPermissionCode != "" {
				t.Fatalf("public projection = %#v", item)
			}
		case 2:
			if item.RouteState != apiapplication.RouteStateAccessMismatch || item.ExpectedNeedAuth == nil || *item.ExpectedNeedAuth != 1 || item.ExpectedPermissionCode == nil || *item.ExpectedPermissionCode != "" {
				t.Fatalf("authenticated mismatch projection = %#v", item)
			}
		case 3:
			if item.RouteState != apiapplication.RouteStateMatched || item.ExpectedNeedAuth == nil || *item.ExpectedNeedAuth != 1 || item.ExpectedPermissionCode == nil || *item.ExpectedPermissionCode != "admin.users.get" {
				t.Fatalf("controlled projection = %#v", item)
			}
		case 4:
			if item.RouteState != apiapplication.RouteStateMetadataOnly || item.ExpectedNeedAuth != nil || item.ExpectedPermissionCode != nil {
				t.Fatalf("metadata_only projection = %#v", item)
			}
		}
	}
}

func TestAPIPermissionSyncNarrowsAndReclaimsPollutedAdminOnlyPermissions(t *testing.T) {
	fixture := newAtomicSyncFixture(t)
	ctx := context.Background()

	// Protected admin role + normal custom role + users
	atomicSyncCreate(t, fixture.db, &[]authgorm.Role{
		{Model: gorm.Model{ID: 1}, Name: "Admin", Code: "admin", Status: 1},
		{Model: gorm.Model{ID: 2}, Name: "Operator", Code: "operator", Status: 1},
	})
	atomicSyncCreate(t, fixture.db, &[]identity.User{
		{Model: gorm.Model{ID: 10}, Username: "admin", Password: "x", Email: "admin@test.local", Status: 1},
		{Model: gorm.Model{ID: 11}, Username: "op", Password: "x", Email: "op@test.local", Status: 1},
	})
	atomicSyncCreate(t, fixture.db, &[]authgorm.UserRoleBinding{{UserID: 10, RoleID: 1, ScopeType: "global"}, {UserID: 11, RoleID: 2, ScopeType: "global"}})
	atomicSyncCreate(t, fixture.db, &[]authgorm.UserAccessVersion{{UserID: 10, Version: 1}, {UserID: 11, Version: 1}})

	// Polluted permissions seeded onto admin; one also granted to operator
	atomicSyncCreate(t, fixture.db, &[]authgorm.Permission{
		{Model: gorm.Model{ID: 50}, Name: "Polluted Admin Only", Code: "user.profile.get"},
		{Model: gorm.Model{ID: 51}, Name: "Polluted Normal Role", Code: "user.custom.get"},
		{Model: gorm.Model{ID: 52}, Name: "Polluted Bound", Code: "user.bound.get"},
	})
	atomicSyncCreate(t, fixture.db, &[]authgorm.RolePermission{
		{RoleID: 1, PermissionID: 50},
		{RoleID: 1, PermissionID: 51},
		{RoleID: 2, PermissionID: 51},
		{RoleID: 1, PermissionID: 52},
	})

	atomicSyncCreate(t, fixture.db, &[]apigorm.API{
		{Model: gorm.Model{ID: 101}, Name: "Controlled Blank", Method: "GET", Path: "/api/admin/items", NeedAuth: 1},
		{Model: gorm.Model{ID: 102}, Name: "Auth Clean", Method: "GET", Path: "/api/user/inbox", NeedAuth: 1},
		{Model: gorm.Model{ID: 103}, Name: "Auth Polluted AdminOnly", Method: "GET", Path: "/api/user/profile", NeedAuth: 1, PermissionCode: "user.profile.get"},
		{Model: gorm.Model{ID: 104}, Name: "Auth Polluted CustomRole", Method: "GET", Path: "/api/user/custom", NeedAuth: 1, PermissionCode: "user.custom.get"},
		{Model: gorm.Model{ID: 105}, Name: "Auth Polluted Bound", Method: "GET", Path: "/api/user/bound", NeedAuth: 1, PermissionCode: "user.bound.get"},
		{Model: gorm.Model{ID: 106}, Name: "Deprecated MetadataOnly", Method: "GET", Path: "/api/old/removed", NeedAuth: 1},
	})
	atomicSyncCreate(t, fixture.db, &navigation.MenuModel{Model: gorm.Model{ID: 30}, Name: "Bound Button", PermissionCode: "user.bound.get", Type: 3})
	atomicSyncCreate(t, fixture.db, &navigation.MenuAPIModel{MenuID: 30, APIID: 105})

	fixture.routeSource.Set([]routecatalog.Descriptor{
		{Method: "GET", Path: "/api/admin/items", Access: routecatalog.PermissionControlled, DefaultPermissionCode: "admin.items.read"},
		{Method: "GET", Path: "/api/user/inbox", Access: routecatalog.Authenticated},
		{Method: "GET", Path: "/api/user/profile", Access: routecatalog.Authenticated},
		{Method: "GET", Path: "/api/user/custom", Access: routecatalog.Authenticated},
		{Method: "GET", Path: "/api/user/bound", Access: routecatalog.Authenticated},
	})

	result, err := syncPermissionsWithPreview(t, fixture)
	if err != nil {
		t.Fatalf("SyncPermissions() error = %v", err)
	}
	if !reflect.DeepEqual(result.Created, []string{"admin.items.read"}) || result.Updated != 1 || result.Cleared != 2 {
		t.Fatalf("unexpected sync result = %#v", result)
	}
	if !reflect.DeepEqual(result.Reclaimed, []string{"user.profile.get"}) {
		t.Fatalf("reclaimed = %v, want [user.profile.get]", result.Reclaimed)
	}
	if len(result.Blocked) != 1 || result.Blocked[0].APIID != 105 || len(result.Blocked[0].Menus) != 1 || result.Blocked[0].Menus[0].ID != 30 {
		t.Fatalf("blocked = %#v", result.Blocked)
	}

	// Verify API rows
	facts := atomicSyncFacts(t, fixture.db)
	apiCodes := map[uint]string{}
	for _, a := range facts.APIs {
		apiCodes[a.ID] = a.PermissionCode
	}
	if apiCodes[101] != "admin.items.read" || apiCodes[102] != "" || apiCodes[103] != "" || apiCodes[104] != "" || apiCodes[105] != "user.bound.get" || apiCodes[106] != "" {
		t.Fatalf("unexpected api codes = %#v", apiCodes)
	}
	// Verify admin-only polluted permission was deleted while custom-role permission was kept
	permCodes := map[string]bool{}
	for _, p := range facts.Permissions {
		if !p.Deleted {
			permCodes[p.Code] = true
		}
	}
	if permCodes["user.profile.get"] {
		t.Fatal("admin-only polluted permission was not reclaimed")
	}
	if !permCodes["user.custom.get"] || !permCodes["admin.items.read"] || !permCodes["user.bound.get"] {
		t.Fatalf("unexpected surviving permissions = %#v", permCodes)
	}
	if permCodes["old.removed.get"] {
		t.Fatal("metadata_only route should never have permission generated")
	}
	// Verify admin access version incremented when admin-only permission was reclaimed
	versionByUser := map[uint]int{}
	for _, v := range facts.Versions {
		versionByUser[v.UserID] = v.Version
	}
	if versionByUser[10] <= 1 || versionByUser[11] <= 1 {
		t.Fatalf("expected user access versions incremented, got %#v", versionByUser)
	}

	// When only the blocked item remains and no executable PermissionControlled/clear targets exist, commit must reject with conflict.
	fixture.routeSource.Set([]routecatalog.Descriptor{
		{Method: "GET", Path: "/api/user/bound", Access: routecatalog.Authenticated},
	})
	preview, err := fixture.composition.APIService.PreviewImpact(ctx, apiapplication.ImpactPreviewInput{Operation: apiapplication.ImpactSyncPermissions})
	if err != nil {
		t.Fatalf("preview blocked-only sync-permissions: %v", err)
	}
	if len(preview.Summary.AffectedAPIIDs) != 0 || preview.Summary.SkippedCount != 1 {
		t.Fatalf("blocked-only preview summary = %#v", preview.Summary)
	}
	if _, err := fixture.composition.APIService.SyncPermissions(ctx, preview.Fingerprint); err == nil {
		t.Fatal("blocked-only SyncPermissions should fail with conflict")
	} else if code, ok := apiapplication.CodeOf(err); !ok || code != apiapplication.CodeConflict {
		t.Fatalf("blocked-only SyncPermissions error = %v, want %s", err, apiapplication.CodeConflict)
	}
}

func TestAPIAlignRoutesSingleBatchMenuPropagationAndBlocking(t *testing.T) {
	fixture := newAtomicSyncFixture(t)
	ctx := context.Background()

	atomicSyncCreate(t, fixture.db, &[]authgorm.Role{
		{Model: gorm.Model{ID: 1}, Name: "Admin", Code: "admin", Status: 1},
		{Model: gorm.Model{ID: 2}, Name: "Operator", Code: "operator", Status: 1},
	})
	atomicSyncCreate(t, fixture.db, &[]identity.User{
		{Model: gorm.Model{ID: 10}, Username: "admin", Password: "x", Email: "admin@test.local", Status: 1},
		{Model: gorm.Model{ID: 11}, Username: "op", Password: "x", Email: "op@test.local", Status: 1},
	})
	atomicSyncCreate(t, fixture.db, &[]authgorm.UserRoleBinding{{UserID: 10, RoleID: 1, ScopeType: "global"}, {UserID: 11, RoleID: 2, ScopeType: "global"}})
	atomicSyncCreate(t, fixture.db, &[]authgorm.UserAccessVersion{{UserID: 10, Version: 1}, {UserID: 11, Version: 1}})
	atomicSyncCreate(t, fixture.db, &[]authgorm.Permission{
		{Model: gorm.Model{ID: 60}, Name: "Old Public", Code: "public.old"},
		{Model: gorm.Model{ID: 61}, Name: "Old Controlled", Code: "admin.old.code"},
		{Model: gorm.Model{ID: 62}, Name: "Bound Auth", Code: "auth.bound.code"},
	})
	atomicSyncCreate(t, fixture.db, &[]authgorm.RolePermission{
		{RoleID: 1, PermissionID: 60},
		{RoleID: 2, PermissionID: 61},
		{RoleID: 1, PermissionID: 62},
	})

	atomicSyncCreate(t, fixture.db, &[]apigorm.API{
		{Model: gorm.Model{ID: 201}, Name: "Drifted Public", Method: "POST", Path: "/api/refresh", NeedAuth: 1, PermissionCode: "public.old"},
		{Model: gorm.Model{ID: 202}, Name: "Drifted Controlled", Method: "GET", Path: "/api/admin/widgets", NeedAuth: 1, PermissionCode: "admin.old.code"},
		{Model: gorm.Model{ID: 203}, Name: "Linked Sibling", Method: "POST", Path: "/api/admin/widgets/extra", NeedAuth: 1, PermissionCode: "admin.old.code"},
		{Model: gorm.Model{ID: 204}, Name: "Bound Auth", Method: "GET", Path: "/api/user/me", NeedAuth: 1, PermissionCode: "auth.bound.code"},
		{Model: gorm.Model{ID: 205}, Name: "Metadata Only", Method: "GET", Path: "/api/gone", NeedAuth: 1},
	})
	atomicSyncCreate(t, fixture.db, &[]navigation.MenuModel{
		{Model: gorm.Model{ID: 40}, Name: "Widgets Button", PermissionCode: "admin.old.code", Type: 3},
		{Model: gorm.Model{ID: 41}, Name: "Me Button", PermissionCode: "auth.bound.code", Type: 3},
	})
	atomicSyncCreate(t, fixture.db, &[]navigation.MenuAPIModel{
		{MenuID: 40, APIID: 202}, {MenuID: 40, APIID: 203},
		{MenuID: 41, APIID: 204},
	})
	atomicSyncCreate(t, fixture.db, &navigation.RoleMenuModel{RoleID: 2, MenuID: 40})

	fixture.routeSource.Set([]routecatalog.Descriptor{
		{Method: "POST", Path: "/api/refresh", Access: routecatalog.Public},
		{Method: "GET", Path: "/api/admin/widgets", Access: routecatalog.PermissionControlled, DefaultPermissionCode: "admin.widgets.get"},
		{Method: "POST", Path: "/api/admin/widgets/extra", Access: routecatalog.PermissionControlled, DefaultPermissionCode: "admin.widgets.get"},
		{Method: "GET", Path: "/api/user/me", Access: routecatalog.Authenticated},
	})

	// 1. Single align of NeedAuth + PermissionCode drift on Public route
	singlePreview, err := fixture.composition.APIService.PreviewImpact(ctx, apiapplication.ImpactPreviewInput{
		Operation: apiapplication.ImpactAlignAPIs, APIIDs: []uint{201},
	})
	if err != nil || len(singlePreview.Summary.AffectedAPIIDs) != 1 || singlePreview.Summary.ConflictCount != 0 {
		t.Fatalf("single align preview = (%#v, %v)", singlePreview, err)
	}
	singleRes, err := fixture.composition.APIService.AlignRoutes(ctx, apiapplication.AlignInput{
		APIIDs: []uint{201}, ExpectedFingerprint: singlePreview.Fingerprint,
	})
	if err != nil || len(singleRes.Aligned) != 1 || singleRes.Aligned[0].NeedAuth != 0 || singleRes.Aligned[0].PermissionCode != "" || singleRes.Aligned[0].RouteState != apiapplication.RouteStateMatched {
		t.Fatalf("single align result = (%#v, %v)", singleRes, err)
	}
	if !reflect.DeepEqual(singleRes.Reclaimed, []string{"public.old"}) {
		t.Fatalf("single align reclaimed = %v, want [public.old]", singleRes.Reclaimed)
	}

	// 2. Single align blocked by menu_apis when aligning Authenticated route to empty code
	blockedPreview, err := fixture.composition.APIService.PreviewImpact(ctx, apiapplication.ImpactPreviewInput{
		Operation: apiapplication.ImpactAlignAPIs, APIIDs: []uint{204},
	})
	if err != nil || blockedPreview.Summary.ConflictCount != 1 || len(blockedPreview.Summary.AffectedAPIIDs) != 0 {
		t.Fatalf("blocked single preview = (%#v, %v)", blockedPreview, err)
	}
	if _, err := fixture.composition.APIService.AlignRoutes(ctx, apiapplication.AlignInput{
		APIIDs: []uint{204}, ExpectedFingerprint: blockedPreview.Fingerprint,
	}); err == nil {
		t.Fatal("single align on menu-bound Authenticated API must fail")
	} else if code, ok := apiapplication.CodeOf(err); !ok || code != apiapplication.CodeConflict {
		t.Fatalf("blocked single align error = %v, want %s", err, apiapplication.CodeConflict)
	}

	// 3. Explicit align validation/conflict checks
	if _, err := fixture.composition.APIService.PreviewImpact(ctx, apiapplication.ImpactPreviewInput{Operation: apiapplication.ImpactAlignAPIs, APIIDs: []uint{205}}); err == nil {
		t.Fatal("aligning metadata_only ID must return conflict")
	}
	if _, err := fixture.composition.APIService.PreviewImpact(ctx, apiapplication.ImpactPreviewInput{Operation: apiapplication.ImpactAlignAPIs, APIIDs: []uint{9999}}); err == nil {
		t.Fatal("aligning missing ID must return not found")
	}
	if _, err := fixture.composition.APIService.PreviewImpact(ctx, apiapplication.ImpactPreviewInput{Operation: apiapplication.ImpactAlignAPIs, APIIDs: []uint{0}}); err == nil {
		t.Fatal("aligning zero ID must return validation error")
	}

	// 4. Batch align aligns PermissionControlled (propagating to menu 40 and sibling 203) while skipping blocked 204
	batchPreview, err := fixture.composition.APIService.PreviewImpact(ctx, apiapplication.ImpactPreviewInput{Operation: apiapplication.ImpactAlignAPIs})
	if err != nil || batchPreview.Summary.ConflictCount != 0 || batchPreview.Summary.SkippedCount != 1 {
		t.Fatalf("batch align preview = (%#v, %v)", batchPreview, err)
	}
	if !reflect.DeepEqual(batchPreview.Summary.AffectedMenuIDs, []uint{40}) {
		t.Fatalf("batch align affected menus = %v, want [40]", batchPreview.Summary.AffectedMenuIDs)
	}
	batchRes, err := fixture.composition.APIService.AlignRoutes(ctx, apiapplication.AlignInput{ExpectedFingerprint: batchPreview.Fingerprint})
	if err != nil || len(batchRes.Aligned) != 2 || len(batchRes.Blocked) != 1 || batchRes.Blocked[0].APIID != 204 {
		t.Fatalf("batch align result = (%#v, %v)", batchRes, err)
	}
	facts := atomicSyncFacts(t, fixture.db)
	for _, menu := range facts.Menus {
		if menu.ID == 40 && menu.PermissionCode != "admin.widgets.get" {
			t.Fatalf("menu 40 permission code = %q, want admin.widgets.get", menu.PermissionCode)
		}
		if menu.ID == 41 && menu.PermissionCode != "auth.bound.code" {
			t.Fatalf("blocked menu 41 was modified: %q", menu.PermissionCode)
		}
	}
}

func TestAPIPruneMetadataOnlyAndConcurrentMenuBindingConflict(t *testing.T) {
	fixture := newAtomicSyncFixture(t)
	ctx := context.Background()

	atomicSyncCreate(t, fixture.db, &authgorm.Role{Model: gorm.Model{ID: 1}, Name: "Admin", Code: "admin", Status: 1})
	atomicSyncCreate(t, fixture.db, &identity.User{Model: gorm.Model{ID: 10}, Username: "admin", Password: "x", Email: "admin@test.local", Status: 1})
	atomicSyncCreate(t, fixture.db, &authgorm.UserRoleBinding{UserID: 10, RoleID: 1, ScopeType: "global"})
	atomicSyncCreate(t, fixture.db, &authgorm.UserAccessVersion{UserID: 10, Version: 1})
	atomicSyncCreate(t, fixture.db, &[]authgorm.Permission{
		{Model: gorm.Model{ID: 80}, Name: "Legacy Unbound", Code: "legacy.unbound.get"},
		{Model: gorm.Model{ID: 81}, Name: "Legacy Bound", Code: "legacy.bound.get"},
	})
	atomicSyncCreate(t, fixture.db, &[]authgorm.RolePermission{
		{RoleID: 1, PermissionID: 80},
		{RoleID: 1, PermissionID: 81},
	})
	atomicSyncCreate(t, fixture.db, &[]apigorm.API{
		{Model: gorm.Model{ID: 301}, Name: "Live API", Method: "GET", Path: "/api/live", NeedAuth: 1, PermissionCode: "live.get"},
		{Model: gorm.Model{ID: 302}, Name: "Old Unbound", Method: "GET", Path: "/api/legacy/unbound", NeedAuth: 1, PermissionCode: "legacy.unbound.get"},
		{Model: gorm.Model{ID: 303}, Name: "Old Bound", Method: "GET", Path: "/api/legacy/bound", NeedAuth: 1, PermissionCode: "legacy.bound.get"},
	})
	atomicSyncCreate(t, fixture.db, &navigation.MenuModel{Model: gorm.Model{ID: 50}, Name: "Legacy Menu", PermissionCode: "legacy.bound.get", Type: 3})
	atomicSyncCreate(t, fixture.db, &navigation.MenuAPIModel{MenuID: 50, APIID: 303})

	fixture.routeSource.Set([]routecatalog.Descriptor{
		{Method: "GET", Path: "/api/live", Access: routecatalog.PermissionControlled, DefaultPermissionCode: "live.get"},
	})

	// 1. Concurrent menu binding after preview rejects commit
	stalePreview, err := fixture.composition.APIService.PreviewImpact(ctx, apiapplication.ImpactPreviewInput{Operation: apiapplication.ImpactPruneMetadataOnly})
	if err != nil || !reflect.DeepEqual(stalePreview.Summary.AffectedAPIIDs, []uint{302}) || stalePreview.Summary.SkippedCount != 1 {
		t.Fatalf("prune preview = (%#v, %v)", stalePreview, err)
	}
	atomicSyncCreate(t, fixture.db, &navigation.MenuAPIModel{MenuID: 50, APIID: 302})
	if _, err := fixture.composition.APIService.PruneMetadataOnly(ctx, stalePreview.Fingerprint); err == nil {
		t.Fatal("PruneMetadataOnly succeeded despite concurrent menu binding")
	} else if code, ok := apiapplication.CodeOf(err); !ok || code != apiapplication.CodeConflict {
		t.Fatalf("concurrent bind prune error = %v, want %s", err, apiapplication.CodeConflict)
	}
	// Remove test concurrent link and run fresh preview + commit
	if err := fixture.db.Where("menu_id = ? AND api_id = ?", 50, 302).Delete(&navigation.MenuAPIModel{}).Error; err != nil {
		t.Fatalf("remove concurrent link: %v", err)
	}
	freshPreview, err := fixture.composition.APIService.PreviewImpact(ctx, apiapplication.ImpactPreviewInput{Operation: apiapplication.ImpactPruneMetadataOnly})
	if err != nil {
		t.Fatalf("fresh prune preview: %v", err)
	}
	pruneRes, err := fixture.composition.APIService.PruneMetadataOnly(ctx, freshPreview.Fingerprint)
	if err != nil {
		t.Fatalf("PruneMetadataOnly() error = %v", err)
	}
	if !reflect.DeepEqual(pruneRes.DeletedIDs, []uint{302}) || !reflect.DeepEqual(pruneRes.Reclaimed, []string{"legacy.unbound.get"}) || len(pruneRes.Blocked) != 1 || pruneRes.Blocked[0].APIID != 303 {
		t.Fatalf("prune result = %#v", pruneRes)
	}
	facts := atomicSyncFacts(t, fixture.db)
	if len(facts.APIs) != 2 {
		t.Fatalf("remaining APIs = %#v, want 2 (live + menu-bound)", facts.APIs)
	}
	for _, perm := range facts.Permissions {
		if perm.Code == "legacy.unbound.get" {
			t.Fatal("orphaned legacy.unbound.get permission was not reclaimed")
		}
	}

	// 2. Repeating prune when only menu-bound metadata_only remains must fail with conflict
	emptyPreview, err := fixture.composition.APIService.PreviewImpact(ctx, apiapplication.ImpactPreviewInput{Operation: apiapplication.ImpactPruneMetadataOnly})
	if err != nil || len(emptyPreview.Summary.AffectedAPIIDs) != 0 {
		t.Fatalf("empty prune preview = (%#v, %v)", emptyPreview, err)
	}
	if _, err := fixture.composition.APIService.PruneMetadataOnly(ctx, emptyPreview.Fingerprint); err == nil {
		t.Fatal("PruneMetadataOnly with zero executable items must fail")
	}
}

func TestUpdateAllowsClearingUnboundAuthenticatedPermissionCodeAndRejectsMenuBound(t *testing.T) {
	fixture := newAtomicSyncFixture(t)
	ctx := context.Background()
	atomicSyncCreate(t, fixture.db, &[]apigorm.API{
		{Model: gorm.Model{ID: 401}, Name: "Unbound Auth", Method: "GET", Path: "/api/user/a", NeedAuth: 1, PermissionCode: "user.a.get"},
		{Model: gorm.Model{ID: 402}, Name: "Bound Auth", Method: "GET", Path: "/api/user/b", NeedAuth: 1, PermissionCode: "user.b.get"},
	})
	atomicSyncCreate(t, fixture.db, &navigation.MenuModel{Model: gorm.Model{ID: 60}, Name: "Menu B", PermissionCode: "user.b.get", Type: 3})
	atomicSyncCreate(t, fixture.db, &navigation.MenuAPIModel{MenuID: 60, APIID: 402})
	fixture.routeSource.Set([]routecatalog.Descriptor{
		{Method: "GET", Path: "/api/user/a", Access: routecatalog.Authenticated},
		{Method: "GET", Path: "/api/user/b", Access: routecatalog.Authenticated},
	})

	empty := ""
	previewUnbound, err := fixture.composition.APIService.PreviewImpact(ctx, apiapplication.ImpactPreviewInput{
		Operation: apiapplication.ImpactUpdateAPI, APIID: 401, Update: apiapplication.UpdateInput{PermissionCode: &empty},
	})
	if err != nil {
		t.Fatalf("preview clear unbound: %v", err)
	}
	updated, err := fixture.composition.APIService.Update(ctx, 401, apiapplication.UpdateInput{PermissionCode: &empty, ExpectedFingerprint: previewUnbound.Fingerprint})
	if err != nil || updated.PermissionCode != "" {
		t.Fatalf("clear unbound API = (%#v, %v), want empty permission_code", updated, err)
	}

	previewBound, err := fixture.composition.APIService.PreviewImpact(ctx, apiapplication.ImpactPreviewInput{
		Operation: apiapplication.ImpactUpdateAPI, APIID: 402, Update: apiapplication.UpdateInput{PermissionCode: &empty},
	})
	if err != nil {
		t.Fatalf("preview clear bound: %v", err)
	}
	if _, err := fixture.composition.APIService.Update(ctx, 402, apiapplication.UpdateInput{PermissionCode: &empty, ExpectedFingerprint: previewBound.Fingerprint}); err == nil {
		t.Fatal("clearing permission_code on menu-bound API must fail with conflict")
	} else if code, ok := apiapplication.CodeOf(err); !ok || code != apiapplication.CodeConflict {
		t.Fatalf("clear bound error = %v, want %s", err, apiapplication.CodeConflict)
	}
}
