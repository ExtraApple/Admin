package application_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	messaginggorm "admin/internal/messaging/adapters/gorm"
	"admin/internal/messaging/application"
	"admin/internal/messaging/domain"
	"admin/testsupport/testutil"
)

type notificationMessageStoreFake struct {
	message domain.Message
	rules   []domain.AudienceRule
}

func (store notificationMessageStoreFake) PersistMessage(context.Context, application.MessagePersistence) (domain.Message, error) {
	panic("unused")
}
func (store notificationMessageStoreFake) FindMessage(context.Context, uint) (domain.Message, error) {
	return store.message, nil
}
func (store notificationMessageStoreFake) ListMessages(context.Context, application.MessageListQuery) ([]domain.Message, int64, error) {
	panic("unused")
}
func (store notificationMessageStoreFake) ChangeMessage(context.Context, application.MessageChange) (domain.Message, error) {
	panic("unused")
}
func (store notificationMessageStoreFake) ListAudienceRules(context.Context, uint) ([]domain.AudienceRule, error) {
	return append([]domain.AudienceRule(nil), store.rules...), nil
}
func (store notificationMessageStoreFake) DeleteDraftMessage(context.Context, uint, uint64) (bool, error) {
	panic("unused")
}
func (store notificationMessageStoreFake) ListAudienceRulesByMessageIDs(context.Context, []uint) (map[uint][]domain.AudienceRule, error) {
	panic("unused")
}

type notificationInboxStoreFake struct {
	items map[uint]application.InboxMessage
}

func (store notificationInboxStoreFake) ListInbox(context.Context, application.InboxQuery) ([]application.InboxMessage, int64, error) {
	panic("unused")
}
func (store notificationInboxStoreFake) FindInboxMessage(_ context.Context, identity application.InboxIdentity) (application.InboxMessage, bool, error) {
	item, ok := store.items[identity.UserID]
	return item, ok, nil
}
func (notificationInboxStoreFake) MarkInboxRead(context.Context, application.InboxIdentity, time.Time) (bool, error) {
	panic("unused")
}
func (notificationInboxStoreFake) CountUnreadInbox(context.Context, application.InboxQuery) (application.UnreadInboxCount, error) {
	panic("unused")
}
func (notificationInboxStoreFake) ListInboxCategoryIDs(context.Context, application.InboxQuery) ([]uint, error) {
	panic("unused")
}

type notificationOrganizationFake struct {
	memberships map[uint][]application.OrganizationMembership
	members     map[uint][]uint
	roleUsers   map[uint][]uint
}

func (organization notificationOrganizationFake) Memberships(_ context.Context, userID uint) ([]application.OrganizationMembership, error) {
	return append([]application.OrganizationMembership(nil), organization.memberships[userID]...), nil
}
func (notificationOrganizationFake) DescendantOrganizationIDs(context.Context, []uint) ([]uint, error) {
	panic("unused")
}
func (organization notificationOrganizationFake) MemberUserIDs(_ context.Context, organizationID uint) ([]uint, error) {
	return append([]uint(nil), organization.members[organizationID]...), nil
}
func (organization notificationOrganizationFake) RoleUserIDs(_ context.Context, roleID uint) ([]uint, error) {
	return append([]uint(nil), organization.roleUsers[roleID]...), nil
}

type notificationIdentityFake struct {
	users map[uint]application.IdentityUser
}

func (identity notificationIdentityFake) LookupUser(_ context.Context, userID uint) (application.IdentityUser, error) {
	return identity.users[userID], nil
}
func (notificationIdentityFake) LookupVerifiedEmail(context.Context, uint) (application.VerifiedEmail, bool, error) {
	panic("unused")
}

func TestNotificationProjectionReturnsOnlyCurrentUnreadDynamicAudience(t *testing.T) {
	now := time.Date(2026, 8, 24, 1, 2, 3, 0, time.UTC)
	message := domain.Message{ID: 41, LogicalID: "logical-41", OrganizationID: 10, SenderID: 7, Kind: domain.MessageKindAnnouncement, Status: domain.MessageStatusPublished, Title: "Release", BodyHTML: "<p>Hello <strong>world</strong></p>", PublishAt: projectionTimePtr(now.Add(-time.Hour)), AggregateVersion: 2}
	service := application.NewService(application.Dependencies{
		Messages: notificationMessageStoreFake{message: message, rules: []domain.AudienceRule{{OrganizationID: 10, Type: domain.AudienceTypeOrganization}}},
		Inbox: notificationInboxStoreFake{items: map[uint]application.InboxMessage{
			7: {Message: message},
			8: {Message: message, ReadAt: projectionTimePtr(now.Add(-time.Minute))},
		}},
		Organizations: notificationOrganizationFake{memberships: map[uint][]application.OrganizationMembership{7: {{OrganizationID: 10}}, 8: {{OrganizationID: 10}}}, members: map[uint][]uint{10: {7, 8}}},
		Identity:      notificationIdentityFake{users: map[uint]application.IdentityUser{7: {ID: 7, DisplayName: "Alice", Enabled: true}, 8: {ID: 8, DisplayName: "Bob", Enabled: true}}},
		Clock:         application.ClockFunc(func() time.Time { return now }),
	})

	projections, err := service.ProjectNotificationRecipients(context.Background(), application.NotificationProjectionRequest{Event: domain.MessageEvent{EventID: "event-41", EventName: domain.EventNameMessagePublished, EventVersion: 1, MessageCopyID: 41, OrganizationID: 10, OccurredAt: now, AggregateVersion: 2}})
	if err != nil || len(projections) != 1 {
		t.Fatalf("ProjectNotificationRecipients() = %#v, %v", projections, err)
	}
	projection := projections[0]
	if projection.UserID != 7 || projection.DisplayName != "Alice" || projection.Title != "Release" || projection.BodyHTML != message.BodyHTML || projection.BodyText != "Hello world" || projection.MessageCopyID != 41 || projection.EventVersion != 1 {
		t.Fatalf("projection = %#v", projection)
	}
}

func TestNotificationProjectionDeduplicatesOverlappingAudienceRulesPerCopy(t *testing.T) {
	now := time.Date(2026, 8, 24, 1, 2, 3, 0, time.UTC)
	message := domain.Message{ID: 42, LogicalID: "logical-overlap", OrganizationID: 10, SenderID: 7, Kind: domain.MessageKindAnnouncement, Status: domain.MessageStatusPublished, Title: "Overlap", BodyHTML: "<p>Body</p>", PublishAt: projectionTimePtr(now.Add(-time.Hour)), AggregateVersion: 1}
	service := application.NewService(application.Dependencies{
		Messages: notificationMessageStoreFake{message: message, rules: []domain.AudienceRule{{OrganizationID: 10, Type: domain.AudienceTypeOrganization}, {OrganizationID: 20, Type: domain.AudienceTypeRole, RoleID: 3}}},
		Inbox:    notificationInboxStoreFake{items: map[uint]application.InboxMessage{7: {Message: message}, 9: {Message: message}, 99: {Message: message}}},
		Organizations: notificationOrganizationFake{
			memberships: map[uint][]application.OrganizationMembership{7: {{OrganizationID: 10}}, 9: {{OrganizationID: 20}}, 99: {{OrganizationID: 30}}},
			members:     map[uint][]uint{10: {7}, 20: {7, 9}},
			roleUsers:   map[uint][]uint{3: {7, 9, 99}},
		},
		Identity: notificationIdentityFake{users: map[uint]application.IdentityUser{7: {ID: 7, DisplayName: "Alice", Enabled: true}, 9: {ID: 9, DisplayName: "Carol", Enabled: true}, 99: {ID: 99, DisplayName: "Outsider", Enabled: true}}},
		Clock:    application.ClockFunc(func() time.Time { return now }),
	})

	projections, err := service.ProjectNotificationRecipients(context.Background(), application.NotificationProjectionRequest{Event: domain.MessageEvent{EventID: "event-overlap", EventName: domain.EventNameMessagePublished, EventVersion: 1, MessageCopyID: 42, OrganizationID: 10, OccurredAt: now, AggregateVersion: 1}})
	if err != nil || len(projections) != 2 || projections[0].UserID != 7 || projections[1].UserID != 9 {
		t.Fatalf("overlapping projections = %#v, %v", projections, err)
	}
}
func TestNotificationProjectionAllowsOnlyAnnouncementPublishedWithinRetentionWindow(t *testing.T) {
	now := time.Date(2026, 8, 24, 1, 2, 3, 0, time.UTC)
	message := domain.Message{ID: 41, LogicalID: "logical-announcement", OrganizationID: 10, SenderID: 7, Kind: domain.MessageKindAnnouncement, Status: domain.MessageStatusPublished, Title: "Announcement", BodyHTML: "<p>Body</p>", PublishAt: projectionTimePtr(now.Add(-time.Hour)), AggregateVersion: 1}
	service := application.NewService(application.Dependencies{
		Messages:      notificationMessageStoreFake{message: message, rules: []domain.AudienceRule{{OrganizationID: 10, Type: domain.AudienceTypeOrganization}}},
		Inbox:         notificationInboxStoreFake{items: map[uint]application.InboxMessage{8: {Message: message}}},
		Organizations: notificationOrganizationFake{memberships: map[uint][]application.OrganizationMembership{8: {{OrganizationID: 10}}}, members: map[uint][]uint{10: {8}}},
		Identity:      notificationIdentityFake{users: map[uint]application.IdentityUser{8: {ID: 8, DisplayName: "Bob", Enabled: true}}},
		Clock:         application.ClockFunc(func() time.Time { return now }),
	})
	for _, ignoredEvent := range []domain.EventName{domain.EventNameMessageEdited, domain.EventNameMessageRevoked, domain.EventNameMessageExpired} {
		ignored, err := service.ProjectNotificationRecipients(context.Background(), application.NotificationProjectionRequest{Event: domain.MessageEvent{EventID: "event-" + string(ignoredEvent), EventName: ignoredEvent, EventVersion: 1, MessageCopyID: 41, OrganizationID: 10, OccurredAt: now, AggregateVersion: 1}})
		if err != nil || len(ignored) != 0 {
			t.Fatalf("%s projection = %#v, %v; want empty", ignoredEvent, ignored, err)
		}
	}

	// Verify an announcement that has slid out of a user's 100-item retention window is excluded from projection.
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(messaginggorm.Models()...); err != nil {
		t.Fatalf("migrate Messaging models: %v", err)
	}
	repository := messaginggorm.NewRepository(db)
	baseTime := now.Add(-4 * time.Hour)
	var first domain.Message
	for i := 1; i <= 101; i++ {
		publishedAt := baseTime.Add(time.Duration(i) * time.Minute)
		persisted, err := repository.PersistMessage(context.Background(), application.MessagePersistence{
			Message:   domain.Message{LogicalID: fmt.Sprintf("logical-proj-%03d", i), OrganizationID: 10, SenderID: 7, Kind: domain.MessageKindAnnouncement, Status: domain.MessageStatusPublished, Title: fmt.Sprintf("Notice %03d", i), BodyHTML: "<p>Body</p>", PublishAt: &publishedAt, AggregateVersion: 1},
			Audiences: []domain.AudienceRule{{OrganizationID: 10, Type: domain.AudienceTypeOrganization}},
			Event:     &domain.MessageEvent{EventID: fmt.Sprintf("event-proj-%03d", i), EventName: domain.EventNameMessagePublished, EventVersion: 1, OrganizationID: 10, OccurredAt: publishedAt, AggregateVersion: 1},
		})
		if err != nil {
			t.Fatalf("persist announcement %d: %v", i, err)
		}
		if i == 1 {
			first = persisted
		}
	}
	realService := application.NewService(application.Dependencies{
		Messages:      repository,
		Inbox:         repository,
		Organizations: notificationOrganizationFake{memberships: map[uint][]application.OrganizationMembership{8: {{OrganizationID: 10, JoinedAt: baseTime.Add(-time.Hour)}}}, members: map[uint][]uint{10: {8}}},
		Identity:      notificationIdentityFake{users: map[uint]application.IdentityUser{8: {ID: 8, DisplayName: "Bob", Enabled: true}}},
		Clock:         application.ClockFunc(func() time.Time { return now }),
	})
	slidOut, err := realService.ProjectNotificationRecipients(context.Background(), application.NotificationProjectionRequest{Event: domain.MessageEvent{EventID: "event-proj-001", EventName: domain.EventNameMessagePublished, EventVersion: 1, MessageCopyID: first.ID, OrganizationID: 10, OccurredAt: now, AggregateVersion: 1}})
	if err != nil || len(slidOut) != 0 {
		t.Fatalf("slid-out announcement projection = %#v, %v; want empty", slidOut, err)
	}
}

func projectionTimePtr(value time.Time) *time.Time { return &value }
