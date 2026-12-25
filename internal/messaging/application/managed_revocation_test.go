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

type revocationAuthorizationFake struct {
	scopes map[uint]application.MessageOrganizationScope
}

func (reader revocationAuthorizationFake) HasPermission(context.Context, uint, string) (bool, error) {
	return true, nil
}

func (reader revocationAuthorizationFake) OrganizationScope(_ context.Context, userID uint, _ string) (application.MessageOrganizationScope, error) {
	return reader.scopes[userID], nil
}

func TestManagedRevocationAllowsSuperAdminGloballyAndRejectsNonAnnouncementOrUnpublished(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(messaginggorm.Models()...); err != nil {
		t.Fatalf("migrate Messaging models: %v", err)
	}
	repository := messaginggorm.NewRepository(db)
	now := time.Date(2026, 8, 24, 1, 2, 3, 0, time.UTC)
	service := application.NewService(application.Dependencies{
		Messages:      repository,
		Authorization: revocationAuthorizationFake{scopes: map[uint]application.MessageOrganizationScope{1: {All: true}, 7: {OrganizationIDs: []uint{10}}}},
		Organizations: adminOrganizationFake{descendants: []uint{10}},
		Transactions:  platformdatabase.NewTransactionRunner(db),
		Clock:         application.ClockFunc(func() time.Time { return now }),
	})

	otherOrgAnnouncement := persistAnnouncementForRevocation(t, repository, "other-org-announcement", 20, 9, domain.MessageStatusPublished, now)
	revoked, err := service.RevokeManagedMessage(context.Background(), application.ManagedRevokeRequest{ActorID: 1, MessageID: otherOrgAnnouncement.ID})
	if err != nil || revoked.Status != domain.MessageStatusRevoked || revoked.AggregateVersion != 2 || revoked.RevokedAt == nil {
		t.Fatalf("super-admin revoke = %#v, %v", revoked, err)
	}

	draft := persistAnnouncementForRevocation(t, repository, "draft-announcement", 10, 7, domain.MessageStatusDraft, now)
	if _, err := service.RevokeManagedMessage(context.Background(), application.ManagedRevokeRequest{ActorID: 1, MessageID: draft.ID}); !errors.Is(err, application.ErrRevokeNotAllowed) {
		t.Fatalf("revoke draft error = %v, want ErrRevokeNotAllowed", err)
	}

	legacyBroadcast := messaginggorm.Message{
		LogicalID: "legacy-broadcast", OrganizationID: 10, SenderID: 7, Kind: domain.MessageKind("broadcast"),
		Status: domain.MessageStatusPublished, Title: "Legacy", BodyHTML: "<p>Body</p>", PublishAt: &now, AggregateVersion: 1,
	}
	if err := db.Create(&legacyBroadcast).Error; err != nil {
		t.Fatalf("seed legacy broadcast: %v", err)
	}
	if _, err := service.RevokeManagedMessage(context.Background(), application.ManagedRevokeRequest{ActorID: 1, MessageID: legacyBroadcast.ID}); !errors.Is(err, application.ErrNotFound) {
		t.Fatalf("revoke legacy broadcast error = %v, want ErrNotFound", err)
	}
}

func TestManagedRevocationAllowsAnnouncementPublisherOnlyInManagedScope(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(messaginggorm.Models()...); err != nil {
		t.Fatalf("migrate Messaging models: %v", err)
	}
	repository := messaginggorm.NewRepository(db)
	now := time.Date(2026, 8, 24, 1, 2, 3, 0, time.UTC)
	service := application.NewService(application.Dependencies{
		Messages:      repository,
		Authorization: revocationAuthorizationFake{scopes: map[uint]application.MessageOrganizationScope{1: {All: true}, 7: {OrganizationIDs: []uint{10}}, 8: {}, 9: {OrganizationIDs: []uint{10}}}},
		Organizations: adminOrganizationFake{descendants: []uint{10}},
		Transactions:  platformdatabase.NewTransactionRunner(db),
		Clock:         application.ClockFunc(func() time.Time { return now }),
	})

	own := persistAnnouncementForRevocation(t, repository, "own-announcement", 10, 7, domain.MessageStatusPublished, now)
	if revoked, err := service.RevokeManagedMessage(context.Background(), application.ManagedRevokeRequest{ActorID: 7, MessageID: own.ID}); err != nil || revoked.Status != domain.MessageStatusRevoked {
		t.Fatalf("announcement publisher revoke = %#v, %v", revoked, err)
	}

	otherAdmin := persistAnnouncementForRevocation(t, repository, "other-admin-announcement", 10, 9, domain.MessageStatusPublished, now)
	if _, err := service.RevokeManagedMessage(context.Background(), application.ManagedRevokeRequest{ActorID: 7, MessageID: otherAdmin.ID}); !errors.Is(err, application.ErrRevokeNotAllowed) {
		t.Fatalf("organization-admin revoke other administrator announcement error = %v, want ErrRevokeNotAllowed", err)
	}

	// Even if sender has empty org scope (former ordinary user), org admin cannot revoke another sender's announcement.
	otherSender := persistAnnouncementForRevocation(t, repository, "other-sender-announcement", 10, 8, domain.MessageStatusPublished, now)
	if _, err := service.RevokeManagedMessage(context.Background(), application.ManagedRevokeRequest{ActorID: 7, MessageID: otherSender.ID}); !errors.Is(err, application.ErrRevokeNotAllowed) {
		t.Fatalf("organization-admin revoke other sender announcement error = %v, want ErrRevokeNotAllowed", err)
	}

	unmanagedOrg := persistAnnouncementForRevocation(t, repository, "unmanaged-org-announcement", 20, 7, domain.MessageStatusPublished, now)
	if _, err := service.RevokeManagedMessage(context.Background(), application.ManagedRevokeRequest{ActorID: 7, MessageID: unmanagedOrg.ID}); !errors.Is(err, application.ErrOrganizationNotManaged) {
		t.Fatalf("organization-admin revoke unmanaged org announcement error = %v, want ErrOrganizationNotManaged", err)
	}

	// Single-org scope must not expand to child org even if DescendantIDs includes it.
	childOnlyService := application.NewService(application.Dependencies{
		Messages:      repository,
		Authorization: revocationAuthorizationFake{scopes: map[uint]application.MessageOrganizationScope{7: {OrganizationIDs: []uint{10}}}},
		Organizations: adminOrganizationFake{descendants: []uint{10, 11}},
		Transactions:  platformdatabase.NewTransactionRunner(db),
		Clock:         application.ClockFunc(func() time.Time { return now }),
	})
	childOrgMsg := persistAnnouncementForRevocation(t, repository, "child-org-announcement", 11, 7, domain.MessageStatusPublished, now)
	if _, err := childOnlyService.RevokeManagedMessage(context.Background(), application.ManagedRevokeRequest{ActorID: 7, MessageID: childOrgMsg.ID}); !errors.Is(err, application.ErrOrganizationNotManaged) {
		t.Fatalf("single-org revoke child org announcement error = %v, want ErrOrganizationNotManaged", err)
	}
}

func persistAnnouncementForRevocation(t *testing.T, repository *messaginggorm.Repository, logicalID string, organizationID, senderID uint, status domain.MessageStatus, now time.Time) domain.Message {
	t.Helper()
	persistence := application.MessagePersistence{
		Message:   domain.Message{LogicalID: logicalID, OrganizationID: organizationID, SenderID: senderID, Kind: domain.MessageKindAnnouncement, Status: status, Title: "Announcement", BodyHTML: "<p>Body</p>", PublishAt: &now, AggregateVersion: 1},
		Audiences: []domain.AudienceRule{{OrganizationID: organizationID, Type: domain.AudienceTypeOrganization}},
	}
	if status == domain.MessageStatusPublished {
		persistence.Event = &domain.MessageEvent{EventID: logicalID + "-event", EventName: domain.EventNameMessagePublished, EventVersion: 1, OrganizationID: organizationID, OccurredAt: now, AggregateVersion: 1}
	}
	message, err := repository.PersistMessage(context.Background(), persistence)
	if err != nil {
		t.Fatalf("persist announcement: %v", err)
	}
	return message
}
