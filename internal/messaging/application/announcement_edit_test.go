package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	messaginggorm "admin/internal/messaging/adapters/gorm"
	"admin/internal/messaging/application"
	"admin/internal/messaging/domain"
	platformdatabase "admin/internal/platform/database"
	"admin/testsupport/testutil"
)

func TestAnnouncementServiceEditsPublishedCopyAndPreservesReadState(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(messaginggorm.Models()...); err != nil {
		t.Fatalf("migrate Messaging models: %v", err)
	}
	repository := messaginggorm.NewRepository(db)
	for _, category := range []domain.MessageCategory{{OrganizationID: 10, Code: "notice", Name: "Notice", Enabled: true}, {OrganizationID: 10, Code: "news", Name: "News", Enabled: true}} {
		if _, err := repository.CreateCategory(context.Background(), category); err != nil {
			t.Fatalf("create category: %v", err)
		}
	}
	now := time.Date(2026, 8, 24, 1, 2, 3, 0, time.UTC)
	service := newAnnouncementService(repository, db, now)
	created, err := service.CreateAnnouncement(context.Background(), application.CreateAnnouncementRequest{ActorID: 7, CategoryCode: "notice", Title: "Original", Markdown: "Original body", PublishAt: &now, Targets: []application.DynamicAudienceTarget{{OrganizationID: 10, Type: domain.AudienceTypeOrganization}}})
	if err != nil || len(created) != 1 {
		t.Fatalf("CreateAnnouncement() = %#v, %v", created, err)
	}
	if _, err := service.PublishAnnouncement(context.Background(), application.PublishAnnouncementRequest{ActorID: 7, MessageID: created[0].ID}); err != nil {
		t.Fatalf("PublishAnnouncement() = %v", err)
	}
	identity := application.InboxIdentity{UserID: 8, MessageID: created[0].ID, Memberships: []application.OrganizationMembership{{OrganizationID: 10, JoinedAt: now.Add(-time.Hour)}}, Now: now}
	if _, _, err := repository.ListInbox(context.Background(), application.InboxQuery{UserID: identity.UserID, Memberships: identity.Memberships, Now: now}); err != nil {
		t.Fatalf("initialize inbox state: %v", err)
	}
	if changed, err := repository.MarkInboxRead(context.Background(), identity, now.Add(time.Minute)); err != nil || !changed {
		t.Fatalf("MarkInboxRead() = %t, %v", changed, err)
	}

	expiresAt := now.Add(24 * time.Hour)
	edited, err := service.EditAnnouncement(context.Background(), application.EditAnnouncementRequest{ActorID: 7, MessageID: created[0].ID, CategoryCode: "news", Title: "Edited", Markdown: "Edited body", ExpiresAt: &expiresAt, Targets: []application.DynamicAudienceTarget{{OrganizationID: 10, Type: domain.AudienceTypeRole, RoleID: 3}}})
	if err != nil || edited.Status != domain.MessageStatusPublished || edited.AggregateVersion != 3 || edited.Title != "Edited" || edited.CategoryID == created[0].CategoryID {
		t.Fatalf("EditAnnouncement() = %#v, %v", edited, err)
	}
	inbox, total, err := repository.ListInbox(context.Background(), application.InboxQuery{UserID: 8, Memberships: identity.Memberships, RoleIDs: []uint{3}, Now: now.Add(time.Minute)})
	if err != nil || total != 1 || len(inbox) != 1 || inbox[0].Message.ID != edited.ID || inbox[0].ReadAt == nil {
		t.Fatalf("edited inbox = %#v total=%d err=%v", inbox, total, err)
	}
	var outbox messaginggorm.MessageOutbox
	if err := db.Last(&outbox).Error; err != nil || outbox.EventName != domain.EventNameMessageEdited || outbox.AggregateVersion != 3 {
		t.Fatalf("edit outbox = %#v, %v", outbox, err)
	}
}

func TestAnnouncementServiceBindsReferencedImagesWhenEditing(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(messaginggorm.Models()...); err != nil {
		t.Fatalf("migrate Messaging models: %v", err)
	}
	repository := messaginggorm.NewRepository(db)
	if _, err := repository.CreateCategory(context.Background(), domain.MessageCategory{OrganizationID: 10, Code: "notice", Name: "Notice", Enabled: true}); err != nil {
		t.Fatalf("create category: %v", err)
	}
	now := time.Date(2026, 8, 24, 1, 2, 3, 0, time.UTC)
	service := newAnnouncementService(repository, db, now)
	created, err := service.CreateAnnouncement(context.Background(), application.CreateAnnouncementRequest{ActorID: 7, CategoryCode: "notice", Title: "Original", Markdown: "Body", Targets: []application.DynamicAudienceTarget{{OrganizationID: 10, Type: domain.AudienceTypeOrganization}}})
	if err != nil || len(created) != 1 {
		t.Fatalf("CreateAnnouncement() = %#v, %v", created, err)
	}
	if _, err := service.PublishAnnouncement(context.Background(), application.PublishAnnouncementRequest{ActorID: 7, MessageID: created[0].ID}); err != nil {
		t.Fatalf("PublishAnnouncement() = %v", err)
	}
	files := &testMessageFilesFake{}
	editService := application.NewService(application.Dependencies{
		Messages: repository, Categories: repository,
		Authorization: categoryAuthorizationFake{allowed: true, scope: application.MessageOrganizationScope{OrganizationIDs: []uint{10}}},
		Organizations: adminOrganizationFake{descendants: []uint{10}},
		Files:         files, Transactions: platformdatabase.NewTransactionRunner(db), Clock: application.ClockFunc(func() time.Time { return now }),
	})
	edited, err := editService.EditAnnouncement(context.Background(), application.EditAnnouncementRequest{ActorID: 7, MessageID: created[0].ID, Title: "Edited", Markdown: "Body", Targets: []application.DynamicAudienceTarget{{OrganizationID: 10, Type: domain.AudienceTypeOrganization}}, ImageIDs: []uint{92}})
	if err != nil {
		t.Fatalf("EditAnnouncement() = %v", err)
	}
	if files.binding.ActorID != 7 || files.binding.MessageLogicalID != edited.LogicalID || len(files.binding.ImageIDs) != 1 || files.binding.ImageIDs[0] != 92 {
		t.Fatalf("image binding = %#v", files.binding)
	}
}

func TestAnnouncementServiceRejectsEditingRevokedOrExpiredCopy(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(messaginggorm.Models()...); err != nil {
		t.Fatalf("migrate Messaging models: %v", err)
	}
	repository := messaginggorm.NewRepository(db)
	if _, err := repository.CreateCategory(context.Background(), domain.MessageCategory{OrganizationID: 10, Code: "notice", Name: "Notice", Enabled: true}); err != nil {
		t.Fatalf("create category: %v", err)
	}
	now := time.Date(2026, 8, 24, 1, 2, 3, 0, time.UTC)
	service := newAnnouncementService(repository, db, now)
	created, err := service.CreateAnnouncement(context.Background(), application.CreateAnnouncementRequest{ActorID: 7, CategoryCode: "notice", Title: "Original", Markdown: "Body", PublishAt: &now, Targets: []application.DynamicAudienceTarget{{OrganizationID: 10, Type: domain.AudienceTypeOrganization}}})
	if err != nil || len(created) != 1 {
		t.Fatalf("CreateAnnouncement() = %#v, %v", created, err)
	}
	message := created[0]
	revokedAt := now.Add(time.Minute)
	message.Status = domain.MessageStatusRevoked
	message.RevokedAt = &revokedAt
	message.AggregateVersion = 2
	if _, err := repository.ChangeMessage(context.Background(), application.MessageChange{Message: message, Event: domain.MessageEvent{EventID: "announcement-revoked", EventName: domain.EventNameMessageRevoked, EventVersion: 1, MessageCopyID: message.ID, OrganizationID: 10, OccurredAt: revokedAt, AggregateVersion: 2}}); err != nil {
		t.Fatalf("revoke announcement: %v", err)
	}
	if _, err := service.EditAnnouncement(context.Background(), application.EditAnnouncementRequest{ActorID: 7, MessageID: message.ID, Title: "Edited", Markdown: "Body", Targets: []application.DynamicAudienceTarget{{OrganizationID: 10, Type: domain.AudienceTypeOrganization}}}); !errors.Is(err, application.ErrMessageImmutable) {
		t.Fatalf("EditAnnouncement revoked error = %v, want ErrMessageImmutable", err)
	}
}

func TestAnnouncementServiceEditsDraftScheduledAndAllUsersSingleCopy(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(messaginggorm.Models()...); err != nil {
		t.Fatalf("migrate Messaging models: %v", err)
	}
	repository := messaginggorm.NewRepository(db)
	for _, category := range []domain.MessageCategory{
		{OrganizationID: 10, Code: "notice", Name: "Notice", Enabled: true},
		{OrganizationID: 20, Code: "notice", Name: "Notice", Enabled: true},
	} {
		if _, err := repository.CreateCategory(context.Background(), category); err != nil {
			t.Fatalf("create category: %v", err)
		}
	}
	now := time.Date(2026, 8, 24, 1, 2, 3, 0, time.UTC)
	superAdminService := application.NewService(application.Dependencies{
		Messages:      repository,
		Categories:    repository,
		Authorization: categoryAuthorizationFake{allowed: true, scope: application.MessageOrganizationScope{All: true}},
		Organizations: adminOrganizationFake{descendants: []uint{10, 20}, all: []uint{10, 20}},
		Transactions:  platformdatabase.NewTransactionRunner(db),
		Clock:         application.ClockFunc(func() time.Time { return now }),
	})
	orgAdminService := application.NewService(application.Dependencies{
		Messages:      repository,
		Categories:    repository,
		Authorization: categoryAuthorizationFake{allowed: true, scope: application.MessageOrganizationScope{OrganizationIDs: []uint{10}}},
		Organizations: adminOrganizationFake{descendants: []uint{10}},
		Transactions:  platformdatabase.NewTransactionRunner(db),
		Clock:         application.ClockFunc(func() time.Time { return now }),
	})

	// Create all_users draft copies across org 10 and org 20
	copies, err := superAdminService.CreateAnnouncement(context.Background(), application.CreateAnnouncementRequest{
		ActorID: 1, CategoryCode: "notice", Title: "All Users", Markdown: "Original", AllUsers: true,
	})
	if err != nil || len(copies) != 2 {
		t.Fatalf("CreateAnnouncement all_users = %#v, %v", copies, err)
	}
	copy10 := copies[0]
	copy20 := copies[1]
	if copy10.OrganizationID != 10 {
		copy10, copy20 = copy20, copy10
	}

	// Superadmin edits copy10 with all_users=true and future publish_at; no outbox written; copy20 untouched
	futurePublish := now.Add(2 * time.Hour)
	futureExpire := now.Add(5 * time.Hour)
	editedDraft, err := superAdminService.EditAnnouncement(context.Background(), application.EditAnnouncementRequest{
		ActorID: 1, MessageID: copy10.ID, Title: "All Users v2", Markdown: "Updated",
		AllUsers: true, PublishAt: &futurePublish, ExpiresAt: &futureExpire,
	})
	if err != nil || editedDraft.Status != domain.MessageStatusDraft || editedDraft.AggregateVersion != 2 || editedDraft.PublishAt == nil || !editedDraft.PublishAt.Equal(futurePublish) {
		t.Fatalf("EditAnnouncement draft all_users = %#v, %v", editedDraft, err)
	}
	rules10, err := repository.ListAudienceRules(context.Background(), copy10.ID)
	if err != nil || len(rules10) != 1 || rules10[0].Type != domain.AudienceTypeAll || rules10[0].OrganizationID != 10 {
		t.Fatalf("copy10 audiences = %#v, %v", rules10, err)
	}
	sibling20, err := repository.FindMessage(context.Background(), copy20.ID)
	if err != nil || sibling20.Title != "All Users" || sibling20.AggregateVersion != 1 {
		t.Fatalf("copy20 unexpectedly modified: %#v, %v", sibling20, err)
	}
	var outboxCount int64
	if err := db.Model(&messaginggorm.MessageOutbox{}).Count(&outboxCount).Error; err != nil || outboxCount != 0 {
		t.Fatalf("draft edit created outbox=%d", outboxCount)
	}

	// Org admin cannot submit all_users=true
	if _, err := orgAdminService.EditAnnouncement(context.Background(), application.EditAnnouncementRequest{
		ActorID: 7, MessageID: copy10.ID, Title: "Denied", Markdown: "Body", AllUsers: true,
	}); !errors.Is(err, application.ErrOrganizationNotManaged) {
		t.Fatalf("org-admin all_users edit err = %v, want ErrOrganizationNotManaged", err)
	}
	// Superadmin cannot migrate copy10 to org 20
	if _, err := superAdminService.EditAnnouncement(context.Background(), application.EditAnnouncementRequest{
		ActorID: 1, MessageID: copy10.ID, Title: "CrossOrg", Markdown: "Body",
		Targets: []application.DynamicAudienceTarget{{OrganizationID: 20, Type: domain.AudienceTypeOrganization}},
	}); !errors.Is(err, application.ErrOrganizationNotManaged) {
		t.Fatalf("cross-org edit err = %v, want ErrOrganizationNotManaged", err)
	}

	// Schedule copy10 then edit scheduled: missing/past publish_at fails; valid future succeeds without outbox
	scheduled, err := superAdminService.PublishAnnouncement(context.Background(), application.PublishAnnouncementRequest{ActorID: 1, MessageID: copy10.ID})
	if err != nil || scheduled.Status != domain.MessageStatusScheduled {
		t.Fatalf("schedule copy10 = %#v, %v", scheduled, err)
	}
	if _, err := superAdminService.EditAnnouncement(context.Background(), application.EditAnnouncementRequest{
		ActorID: 1, MessageID: copy10.ID, Title: "No time", Markdown: "Body", AllUsers: true,
	}); !errors.Is(err, domain.ErrMessageDatesInvalid) {
		t.Fatalf("scheduled edit without publish_at err = %v, want ErrMessageDatesInvalid", err)
	}
	laterPublish := now.Add(3 * time.Hour)
	editedScheduled, err := superAdminService.EditAnnouncement(context.Background(), application.EditAnnouncementRequest{
		ActorID: 1, MessageID: copy10.ID, Title: "Scheduled v2", Markdown: "Body",
		AllUsers: true, PublishAt: &laterPublish, ExpiresAt: &futureExpire,
	})
	if err != nil || editedScheduled.Status != domain.MessageStatusScheduled || editedScheduled.PublishAt == nil || !editedScheduled.PublishAt.Equal(laterPublish) {
		t.Fatalf("scheduled edit = %#v, %v", editedScheduled, err)
	}
	if err := db.Model(&messaginggorm.MessageOutbox{}).Count(&outboxCount).Error; err != nil || outboxCount != 0 {
		t.Fatalf("scheduled edit created outbox=%d", outboxCount)
	}
}
