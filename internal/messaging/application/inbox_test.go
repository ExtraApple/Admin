package application_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"admin/internal/messaging/application"
	"admin/internal/messaging/domain"
)

type inboxStoreFake struct {
	query             application.InboxQuery
	identity          application.InboxIdentity
	countQuery        application.InboxQuery
	listItems         []application.InboxMessage
	detail            application.InboxMessage
	visible           bool
	windowCategoryIDs []uint
}

func (store *inboxStoreFake) ListInbox(_ context.Context, query application.InboxQuery) ([]application.InboxMessage, int64, error) {
	store.query = query
	if store.listItems != nil {
		copied := append([]application.InboxMessage(nil), store.listItems...)
		return copied, int64(len(copied)), nil
	}
	return []application.InboxMessage{{Message: domain.Message{ID: 7, Kind: domain.MessageKindAnnouncement}, ReadAt: nil}}, 1, nil
}
func (store *inboxStoreFake) FindInboxMessage(_ context.Context, identity application.InboxIdentity) (application.InboxMessage, bool, error) {
	store.identity = identity
	return store.detail, store.visible, nil
}
func (store *inboxStoreFake) MarkInboxRead(_ context.Context, identity application.InboxIdentity, _ time.Time) (bool, error) {
	store.identity = identity
	return true, nil
}
func (store *inboxStoreFake) CountUnreadInbox(_ context.Context, query application.InboxQuery) (application.UnreadInboxCount, error) {
	store.countQuery = query
	return application.UnreadInboxCount{Announcement: 4, Total: 4}, nil
}
func (store *inboxStoreFake) ListInboxCategoryIDs(_ context.Context, query application.InboxQuery) ([]uint, error) {
	store.query = query
	return append([]uint(nil), store.windowCategoryIDs...), nil
}

func TestInboxServicePassesCurrentMembershipsFiltersAndPagination(t *testing.T) {
	now := time.Date(2026, 8, 24, 1, 2, 3, 0, time.UTC)
	store := &inboxStoreFake{}
	service := application.NewService(application.Dependencies{
		Inbox:         store,
		Organizations: testOrganizationFake{memberships: map[uint][]application.OrganizationMembership{7: {{OrganizationID: 10, JoinedAt: now.Add(-time.Hour)}}}},
		Clock:         application.ClockFunc(func() time.Time { return now }),
	})
	result, err := service.ListInbox(context.Background(), application.InboxQueryRequest{UserID: 7, RoleIDs: []uint{3}, CategoryID: 9, Read: boolPtr(false), Keyword: "release", Offset: 20, Limit: 10})
	if err != nil || result.Total != 1 || len(result.Items) != 1 {
		t.Fatalf("ListInbox() = %#v, %v", result, err)
	}
	if store.query.UserID != 7 || store.query.RoleIDs[0] != 3 || store.query.Memberships[0].OrganizationID != 10 || !store.query.Memberships[0].JoinedAt.Equal(now.Add(-time.Hour)) || store.query.Offset != 20 || store.query.Limit != 10 || store.query.CategoryID != 9 || store.query.Keyword != "release" || store.query.Read == nil || *store.query.Read {
		t.Fatalf("inbox query = %#v", store.query)
	}
}
func TestInboxServiceMarksReadAndReturnsUnreadCounts(t *testing.T) {
	now := time.Date(2026, 8, 24, 1, 2, 3, 0, time.UTC)
	store := &inboxStoreFake{}
	service := application.NewService(application.Dependencies{Inbox: store, Organizations: testOrganizationFake{memberships: map[uint][]application.OrganizationMembership{7: {{OrganizationID: 10, JoinedAt: now.Add(-time.Hour)}}}}, Clock: application.ClockFunc(func() time.Time { return now })})
	if err := service.MarkInboxRead(context.Background(), application.InboxIdentityRequest{UserID: 7, MessageID: 41, RoleIDs: []uint{3}}); err != nil {
		t.Fatalf("MarkInboxRead() = %v", err)
	}
	if store.identity.UserID != 7 || store.identity.MessageID != 41 || len(store.identity.RoleIDs) != 1 || store.identity.Memberships[0].OrganizationID != 10 {
		t.Fatalf("read identity = %#v", store.identity)
	}
	counts, err := service.CountUnreadInbox(context.Background(), application.UnreadInboxRequest{UserID: 7, RoleIDs: []uint{3}})
	if err != nil || counts.Total != 4 || counts.Announcement != 4 {
		t.Fatalf("CountUnreadInbox() = %#v, %v", counts, err)
	}
}
func TestInboxServiceReturnsOnlyCurrentlyVisibleMessageDetails(t *testing.T) {
	now := time.Date(2026, 8, 24, 1, 2, 3, 0, time.UTC)
	store := &inboxStoreFake{detail: application.InboxMessage{Message: domain.Message{ID: 41, Kind: domain.MessageKindAnnouncement, Title: "hello"}}, visible: true}
	service := application.NewService(application.Dependencies{
		Inbox:         store,
		Organizations: testOrganizationFake{memberships: map[uint][]application.OrganizationMembership{7: {{OrganizationID: 10}}}},
		Clock:         application.ClockFunc(func() time.Time { return now }),
	})
	item, err := service.GetInboxMessage(context.Background(), application.InboxIdentityRequest{UserID: 7, MessageID: 41, RoleIDs: []uint{3}})
	if err != nil || item.Message.ID != 41 || item.Message.Title != "hello" || store.identity.UserID != 7 || store.identity.MessageID != 41 {
		t.Fatalf("GetInboxMessage() = %#v, %v identity=%#v", item, err, store.identity)
	}
}

type roleAwareOrganizationFake struct {
	testOrganizationFake
	roleIDs []uint
}

func (organization roleAwareOrganizationFake) RoleIDs(context.Context, uint) ([]uint, error) {
	return append([]uint(nil), organization.roleIDs...), nil
}

func TestInboxServiceUsesCurrentRoleIDsInsteadOfCallerFilter(t *testing.T) {
	store := &inboxStoreFake{}
	service := application.NewService(application.Dependencies{Inbox: store, Organizations: roleAwareOrganizationFake{testOrganizationFake: testOrganizationFake{memberships: map[uint][]application.OrganizationMembership{7: {{OrganizationID: 10}}}}, roleIDs: []uint{3}}})
	if _, err := service.ListInbox(context.Background(), application.InboxQueryRequest{UserID: 7, RoleIDs: []uint{999}}); err != nil {
		t.Fatalf("ListInbox() = %v", err)
	}
	if len(store.query.RoleIDs) != 1 || store.query.RoleIDs[0] != 3 {
		t.Fatalf("role filter = %#v, want current role IDs", store.query.RoleIDs)
	}
}

func boolPtr(value bool) *bool { return &value }

type namedOrganizationFake struct {
	testOrganizationFake
	names map[uint]string
}

func (organization namedOrganizationFake) OrganizationNames(_ context.Context, ids []uint) (map[uint]string, error) {
	result := make(map[uint]string, len(ids))
	for _, id := range ids {
		if name, ok := organization.names[id]; ok {
			result[id] = name
		}
	}
	return result, nil
}

type imageIDsFilesFake struct {
	visibleMessageImageFilesFake
	requestedLogicalIDs []string
	byLogicalID         map[string][]uint
}

func (files *imageIDsFilesFake) ListBoundMessageImageIDs(_ context.Context, logicalIDs []string) (map[string][]uint, error) {
	files.requestedLogicalIDs = append([]string(nil), logicalIDs...)
	result := make(map[string][]uint, len(logicalIDs))
	for _, logicalID := range logicalIDs {
		if ids := files.byLogicalID[logicalID]; len(ids) > 0 {
			result[logicalID] = append([]uint(nil), ids...)
		}
	}
	return result, nil
}

func TestInboxServiceEnrichesDisplayMetadataAndHidesImagesForInactiveMessages(t *testing.T) {
	now := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	past := now.Add(-time.Minute)
	future := now.Add(time.Hour)
	store := &inboxStoreFake{
		listItems: []application.InboxMessage{
			{Message: domain.Message{ID: 1, LogicalID: "pub-1", OrganizationID: 10, CategoryID: 100, Kind: domain.MessageKindAnnouncement, Status: domain.MessageStatusPublished, ExpiresAt: &future}},
			{Message: domain.Message{ID: 2, LogicalID: "exp-2", OrganizationID: 10, CategoryID: 100, Kind: domain.MessageKindAnnouncement, Status: domain.MessageStatusPublished, ExpiresAt: &past}, ImageIDs: []uint{99}},
			{Message: domain.Message{ID: 3, LogicalID: "rev-3", OrganizationID: 20, CategoryID: 999, Kind: domain.MessageKindAnnouncement, Status: domain.MessageStatusRevoked}, ImageIDs: []uint{88}},
		},
		detail:  application.InboxMessage{Message: domain.Message{ID: 1, LogicalID: "pub-1", OrganizationID: 10, CategoryID: 100, Kind: domain.MessageKindAnnouncement, Status: domain.MessageStatusPublished, ExpiresAt: &future}},
		visible: true,
	}
	categories := &categoryStoreFake{categories: map[uint]domain.MessageCategory{
		100: {ID: 100, OrganizationID: 10, Code: "ops", Name: "运维公告", Enabled: true},
	}}
	files := &imageIDsFilesFake{byLogicalID: map[string][]uint{
		"pub-1": {5, 9},
		"exp-2": {11},
		"rev-3": {12},
	}}
	service := application.NewService(application.Dependencies{
		Inbox:         store,
		Categories:    categories,
		Organizations: namedOrganizationFake{testOrganizationFake: testOrganizationFake{memberships: map[uint][]application.OrganizationMembership{7: {{OrganizationID: 10}}}}, names: map[uint]string{10: "总部"}},
		Files:         files,
		Clock:         application.ClockFunc(func() time.Time { return now }),
	})

	list, err := service.ListInbox(context.Background(), application.InboxQueryRequest{UserID: 7})
	if err != nil || len(list.Items) != 3 {
		t.Fatalf("ListInbox() = %#v, %v", list, err)
	}
	if !reflect.DeepEqual(files.requestedLogicalIDs, []string{"pub-1"}) {
		t.Fatalf("requestedLogicalIDs = %#v, want only published non-expired logical ID", files.requestedLogicalIDs)
	}
	if list.Items[0].CategoryName != "运维公告" || list.Items[0].OrganizationName != "总部" || !reflect.DeepEqual(list.Items[0].ImageIDs, []uint{5, 9}) {
		t.Fatalf("published item = %#v", list.Items[0])
	}
	if list.Items[1].CategoryName != "运维公告" || list.Items[1].OrganizationName != "总部" || len(list.Items[1].ImageIDs) != 0 {
		t.Fatalf("effectively expired item must omit images: %#v", list.Items[1])
	}
	if list.Items[2].CategoryName != "" || list.Items[2].OrganizationName != "" || len(list.Items[2].ImageIDs) != 0 {
		t.Fatalf("revoked item with missing names should degrade gracefully and omit images: %#v", list.Items[2])
	}

	detail, err := service.GetInboxMessage(context.Background(), application.InboxIdentityRequest{UserID: 7, MessageID: 1})
	if err != nil || detail.CategoryName != "运维公告" || detail.OrganizationName != "总部" || !reflect.DeepEqual(detail.ImageIDs, []uint{5, 9}) {
		t.Fatalf("GetInboxMessage() = %#v, err=%v", detail, err)
	}
}

func TestInboxServiceListsUserCategoriesIncludingDisabledWindowCategories(t *testing.T) {
	now := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	categories := &categoryStoreFake{categories: map[uint]domain.MessageCategory{
		1: {ID: 1, OrganizationID: 20, Code: "b", Name: "公告", Sort: 2, Enabled: true},
		2: {ID: 2, OrganizationID: 10, Code: "a", Name: "公告", Sort: 1, Enabled: true},
		3: {ID: 3, OrganizationID: 10, Code: "old", Name: "旧分类", Sort: 5, Enabled: false},
		4: {ID: 4, OrganizationID: 10, Code: "unused-old", Name: "未引用旧分类", Sort: 6, Enabled: false},
		5: {ID: 5, OrganizationID: 30, Code: "other", Name: "其他组织", Sort: 1, Enabled: true},
	}}
	store := &inboxStoreFake{windowCategoryIDs: []uint{2, 3}}
	orgs := namedOrganizationFake{
		testOrganizationFake: testOrganizationFake{memberships: map[uint][]application.OrganizationMembership{
			7: {{OrganizationID: 10}, {OrganizationID: 20}},
		}},
		names: map[uint]string{10: "总部", 20: "分部"},
	}
	service := application.NewService(application.Dependencies{
		Inbox:         store,
		Categories:    categories,
		Organizations: orgs,
		Clock:         application.ClockFunc(func() time.Time { return now }),
	})

	got, err := service.ListUserCategories(context.Background(), application.UserCategoryListRequest{UserID: 7})
	if err != nil {
		t.Fatalf("ListUserCategories() err = %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("ListUserCategories() len=%d got=%#v, want 3", len(got), got)
	}
	if got[0].Category.ID != 2 || got[0].OrganizationName != "总部" || !got[0].Category.Enabled ||
		got[1].Category.ID != 3 || got[1].OrganizationName != "总部" || got[1].Category.Enabled ||
		got[2].Category.ID != 1 || got[2].OrganizationName != "分部" || !got[2].Category.Enabled {
		t.Fatalf("ListUserCategories() order/fields = %#v", got)
	}

	empty, err := service.ListUserCategories(context.Background(), application.UserCategoryListRequest{UserID: 99})
	if err != nil || len(empty) != 0 {
		t.Fatalf("ListUserCategories(no orgs) = %#v, err=%v", empty, err)
	}
}
