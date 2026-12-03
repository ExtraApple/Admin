package gormadapter_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	messaginggorm "admin/internal/messaging/adapters/gorm"
	"admin/internal/messaging/application"
	"admin/internal/messaging/domain"
)

func TestRepositoryConcealsRevokedAndExpiredPlaceholdersAndExcludesFromUnread(t *testing.T) {
	repository, _ := openRepository(t)
	ctx := context.Background()
	now := time.Date(2026, 8, 24, 1, 2, 3, 0, time.UTC)
	joinedAt := now.Add(-2 * time.Hour)

	active, err := repository.PersistMessage(ctx, application.MessagePersistence{
		Message:   newMessage("logical-active", 10, 7, 0, domain.MessageKindAnnouncement, now),
		Audiences: []domain.AudienceRule{{OrganizationID: 10, Type: domain.AudienceTypeOrganization}},
		Event:     event("event-active", 0, 10, 1, now),
	})
	if err != nil {
		t.Fatalf("persist active announcement: %v", err)
	}

	// Published announcement whose expires_at has already passed even before background cleanup transitions it.
	effectiveExpiredTime := now.Add(30 * time.Second)
	effectiveExpiredMsg := newMessage("logical-effective-expired", 10, 7, 0, domain.MessageKindAnnouncement, now.Add(10*time.Second))
	effectiveExpiredMsg.ExpiresAt = &effectiveExpiredTime
	effectiveExpired, err := repository.PersistMessage(ctx, application.MessagePersistence{
		Message:   effectiveExpiredMsg,
		Audiences: []domain.AudienceRule{{OrganizationID: 10, Type: domain.AudienceTypeOrganization}},
		Event:     event("event-effective-expired", 0, 10, 1, now.Add(10*time.Second)),
	})
	if err != nil {
		t.Fatalf("persist effective-expired announcement: %v", err)
	}

	revokedMsg, err := repository.PersistMessage(ctx, application.MessagePersistence{
		Message:   newMessage("logical-revoked", 10, 7, 0, domain.MessageKindAnnouncement, now.Add(20*time.Second)),
		Audiences: []domain.AudienceRule{{OrganizationID: 10, Type: domain.AudienceTypeOrganization}},
		Event:     event("event-revoked-published", 0, 10, 1, now.Add(20*time.Second)),
	})
	if err != nil {
		t.Fatalf("persist revoked announcement: %v", err)
	}
	revokedAt := now.Add(time.Minute)
	revokedMsg.Status = domain.MessageStatusRevoked
	revokedMsg.RevokedAt = &revokedAt
	revokedMsg.AggregateVersion = 2
	revokeEvent := *event("event-revoked", revokedMsg.ID, 10, 2, revokedAt)
	revokeEvent.EventName = domain.EventNameMessageRevoked
	if _, err := repository.ChangeMessage(ctx, application.MessageChange{Message: revokedMsg, Event: revokeEvent}); err != nil {
		t.Fatalf("revoke announcement: %v", err)
	}

	checkTime := now.Add(2 * time.Minute)
	memberships := []application.OrganizationMembership{{OrganizationID: 10, JoinedAt: joinedAt}}
	inbox, total, err := repository.ListInbox(ctx, application.InboxQuery{UserID: 8, Memberships: memberships, Now: checkTime})
	if err != nil || total != 3 || len(inbox) != 3 {
		t.Fatalf("ListInbox() = %#v total=%d err=%v", inbox, total, err)
	}
	byID := make(map[uint]application.InboxMessage, len(inbox))
	for _, item := range inbox {
		byID[item.Message.ID] = item
	}
	if byID[active.ID].Message.Status != domain.MessageStatusPublished || byID[active.ID].Message.BodyHTML == "" {
		t.Fatalf("active item = %#v", byID[active.ID])
	}
	if byID[effectiveExpired.ID].Message.Status != domain.MessageStatusExpired || byID[effectiveExpired.ID].Message.BodyHTML != "" {
		t.Fatalf("effective expired item = %#v, want expired with empty BodyHTML", byID[effectiveExpired.ID])
	}
	if byID[revokedMsg.ID].Message.Status != domain.MessageStatusRevoked || byID[revokedMsg.ID].Message.BodyHTML != "" {
		t.Fatalf("revoked item = %#v, want revoked with empty BodyHTML", byID[revokedMsg.ID])
	}

	counts, err := repository.CountUnreadInbox(ctx, application.InboxQuery{UserID: 8, Memberships: memberships, Now: checkTime})
	if err != nil || counts.Announcement != 1 || counts.Total != 1 {
		t.Fatalf("CountUnreadInbox() = %#v, err=%v; want only active published announcement counted", counts, err)
	}
}

func TestRepositoryEnforces100ItemInboxRetentionWindowAcrossQueriesAndIsolation(t *testing.T) {
	repository, db := openRepository(t)
	ctx := context.Background()
	baseTime := time.Date(2026, 8, 24, 0, 0, 0, 0, time.UTC)
	joinedAt := baseTime.Add(-time.Hour)

	specialCategory, err := repository.CreateCategory(ctx, domain.MessageCategory{OrganizationID: 10, Code: "special", Name: "Special", Enabled: true})
	if err != nil {
		t.Fatalf("create special category: %v", err)
	}
	generalCategory, err := repository.CreateCategory(ctx, domain.MessageCategory{OrganizationID: 10, Code: "general", Name: "General", Enabled: true})
	if err != nil {
		t.Fatalf("create general category: %v", err)
	}

	// Insert one legacy non-announcement row directly in DB to ensure runtime queries ignore historical non-announcement data.
	legacyPublishAt := baseTime.Add(500 * time.Minute)
	if err := db.Create(&messaginggorm.Message{
		LogicalID: "logical-legacy-broadcast", OrganizationID: 10, SenderID: 7, CategoryID: generalCategory.ID,
		Kind: domain.MessageKind("broadcast"), Status: domain.MessageStatusPublished,
		Title: "Legacy Broadcast", BodyHTML: "<p>Legacy</p>", PublishAt: &legacyPublishAt, AggregateVersion: 1,
	}).Error; err != nil {
		t.Fatalf("seed legacy broadcast: %v", err)
	}

	// Persist 101 announcements in org 10: #1 is oldest with a unique keyword & special category, #101 is newest.
	var org10Messages []domain.Message
	for i := 1; i <= 101; i++ {
		publishedAt := baseTime.Add(time.Duration(i) * time.Minute)
		categoryID := generalCategory.ID
		title := fmt.Sprintf("Announcement %03d", i)
		if i == 1 {
			categoryID = specialCategory.ID
			title = "UniqueOldestNeedle Announcement 001"
		}
		msg := newMessage(fmt.Sprintf("logical-org10-%03d", i), 10, 7, categoryID, domain.MessageKindAnnouncement, publishedAt)
		msg.Title = title
		persisted, err := repository.PersistMessage(ctx, application.MessagePersistence{
			Message:   msg,
			Audiences: []domain.AudienceRule{{OrganizationID: 10, Type: domain.AudienceTypeOrganization}},
			Event:     event(fmt.Sprintf("event-org10-%03d", i), 0, 10, 1, publishedAt),
		})
		if err != nil {
			t.Fatalf("persist org10 announcement %d: %v", i, err)
		}
		org10Messages = append(org10Messages, persisted)
	}

	// Persist one announcement in org 20 so we can verify another organization's inbox is unaffected.
	org20PublishedAt := baseTime.Add(time.Minute)
	org20Msg, err := repository.PersistMessage(ctx, application.MessagePersistence{
		Message:   newMessage("logical-org20-001", 20, 7, 0, domain.MessageKindAnnouncement, org20PublishedAt),
		Audiences: []domain.AudienceRule{{OrganizationID: 20, Type: domain.AudienceTypeOrganization}},
		Event:     event("event-org20-001", 0, 20, 1, org20PublishedAt),
	})
	if err != nil {
		t.Fatalf("persist org20 announcement: %v", err)
	}

	now := baseTime.Add(200 * time.Minute)
	org10Memberships := []application.OrganizationMembership{{OrganizationID: 10, JoinedAt: joinedAt}}
	oldest := org10Messages[0]
	newest := org10Messages[100]

	// 1. ListInbox caps at 100 items, newest first, oldest slid out.
	inbox, total, err := repository.ListInbox(ctx, application.InboxQuery{UserID: 8, Memberships: org10Memberships, Now: now})
	if err != nil || total != application.DefaultInboxRetentionLimit || len(inbox) != application.DefaultInboxRetentionLimit {
		t.Fatalf("ListInbox() total=%d len=%d err=%v, want 100", total, len(inbox), err)
	}
	if inbox[0].Message.ID != newest.ID || inbox[len(inbox)-1].Message.ID != org10Messages[1].ID {
		t.Fatalf("window bounds first=%d last=%d, want newest=%d secondOldest=%d", inbox[0].Message.ID, inbox[len(inbox)-1].Message.ID, newest.ID, org10Messages[1].ID)
	}

	// 2. Keyword or category filter MUST NOT recall the slid-out 101st oldest announcement.
	byKeyword, keywordTotal, err := repository.ListInbox(ctx, application.InboxQuery{UserID: 8, Memberships: org10Memberships, Keyword: "UniqueOldestNeedle", Now: now})
	if err != nil || keywordTotal != 0 || len(byKeyword) != 0 {
		t.Fatalf("keyword filter recalled slid-out announcement: items=%#v total=%d err=%v", byKeyword, keywordTotal, err)
	}
	byCategory, categoryTotal, err := repository.ListInbox(ctx, application.InboxQuery{UserID: 8, Memberships: org10Memberships, CategoryID: specialCategory.ID, Now: now})
	if err != nil || categoryTotal != 0 || len(byCategory) != 0 {
		t.Fatalf("category filter recalled slid-out announcement: items=%#v total=%d err=%v", byCategory, categoryTotal, err)
	}
	windowCategoryIDs, err := repository.ListInboxCategoryIDs(ctx, application.InboxQuery{UserID: 8, Memberships: org10Memberships, Now: now})
	if err != nil {
		t.Fatalf("ListInboxCategoryIDs() err = %v", err)
	}
	for _, id := range windowCategoryIDs {
		if id == specialCategory.ID {
			t.Fatalf("ListInboxCategoryIDs recalled slid-out category %d: %#v", specialCategory.ID, windowCategoryIDs)
		}
	}
	lookedUp, err := repository.ListCategoriesByIDs(ctx, []uint{specialCategory.ID, specialCategory.ID, 0})
	if err != nil || len(lookedUp) != 1 || lookedUp[0].ID != specialCategory.ID {
		t.Fatalf("ListCategoriesByIDs() = %#v err=%v", lookedUp, err)
	}

	// 3. FindInboxMessage and MarkInboxRead reject the slid-out oldest announcement, while allowing newest.
	if _, visible, err := repository.FindInboxMessage(ctx, application.InboxIdentity{UserID: 8, MessageID: oldest.ID, Memberships: org10Memberships, Now: now}); err != nil || visible {
		t.Fatalf("FindInboxMessage(oldest) = visible:%t err:%v, want false", visible, err)
	}
	if changed, err := repository.MarkInboxRead(ctx, application.InboxIdentity{UserID: 8, MessageID: oldest.ID, Memberships: org10Memberships, Now: now}, now); err != nil || changed {
		t.Fatalf("MarkInboxRead(oldest) = changed:%t err:%v, want false", changed, err)
	}
	if _, visible, err := repository.FindInboxMessage(ctx, application.InboxIdentity{UserID: 8, MessageID: newest.ID, Memberships: org10Memberships, Now: now}); err != nil || !visible {
		t.Fatalf("FindInboxMessage(newest) = visible:%t err:%v, want true", visible, err)
	}

	// 4. Unread count is capped at 100 and never counts the slid-out announcement.
	counts, err := repository.CountUnreadInbox(ctx, application.InboxQuery{UserID: 8, Memberships: org10Memberships, Now: now})
	if err != nil || counts.Announcement != 100 || counts.Total != 100 {
		t.Fatalf("CountUnreadInbox() = %#v, err=%v; want 100", counts, err)
	}

	// 5. Lazy user-state initialization only wrote rows for the 100 window records, not the slid-out one.
	var stateCount int64
	if err := db.Model(&messaginggorm.MessageUserState{}).Where("user_id = ?", 8).Count(&stateCount).Error; err != nil || stateCount != 100 {
		t.Fatalf("message_user_states count = %d err=%v, want 100", stateCount, err)
	}

	// 6. Another organization's inbox is completely unaffected.
	org20Memberships := []application.OrganizationMembership{{OrganizationID: 20, JoinedAt: joinedAt}}
	org20Inbox, org20Total, err := repository.ListInbox(ctx, application.InboxQuery{UserID: 9, Memberships: org20Memberships, Now: now})
	if err != nil || org20Total != 1 || len(org20Inbox) != 1 || org20Inbox[0].Message.ID != org20Msg.ID {
		t.Fatalf("org20 inbox = %#v total=%d err=%v", org20Inbox, org20Total, err)
	}

	// 7. Management list still sees full announcement history (all 101 announcements in org 10) and excludes legacy broadcast.
	managed, managedTotal, err := repository.ListMessages(ctx, application.MessageListQuery{OrganizationIDs: []uint{10}})
	if err != nil || managedTotal != 101 || len(managed) != 101 {
		t.Fatalf("ListMessages(org10) total=%d len=%d err=%v, want 101", managedTotal, len(managed), err)
	}
}
