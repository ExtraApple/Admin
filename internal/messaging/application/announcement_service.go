package application

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/google/uuid"

	"admin/internal/messaging/domain"
)

const PermissionAnnouncementManage = "admin.messages.announcement.manage"

type DynamicAudienceTarget struct {
	OrganizationID uint
	Type           domain.AudienceType
	RoleID         uint
}

type AnnouncementPublishMode string

const (
	AnnouncementPublishModeDraft     AnnouncementPublishMode = "draft"
	AnnouncementPublishModeImmediate AnnouncementPublishMode = "immediate"
	AnnouncementPublishModeScheduled AnnouncementPublishMode = "scheduled"
)

type ManagedMessageListRequest struct {
	ActorID        uint
	OrganizationID uint
	LogicalID      string
	Statuses       []domain.MessageStatus
	CategoryID     uint
	Keyword        string
	Offset         int
	Limit          int
}

type CreateAnnouncementRequest struct {
	ActorID      uint
	CategoryCode string
	Title        string
	Markdown     string
	Targets      []DynamicAudienceTarget
	AllUsers     bool
	PublishMode  AnnouncementPublishMode
	PublishAt    *time.Time
	ExpiresAt    *time.Time
	ImageIDs     []uint
}

func (service *Service) CreateAnnouncement(ctx context.Context, request CreateAnnouncementRequest) ([]domain.Message, error) {
	if service == nil || service.messages == nil || service.categories == nil || service.authorization == nil || service.organizations == nil || service.transactions == nil {
		return nil, ErrMessagingDependency
	}
	if len(request.ImageIDs) > 0 && service.files == nil {
		return nil, ErrMessagingDependency
	}
	if err := service.requirePermission(ctx, request.ActorID, PermissionAnnouncementManage); err != nil {
		return nil, err
	}
	audiencesByOrganization, err := service.resolveAudiences(ctx, request.ActorID, request.Targets, request.AllUsers)
	if err != nil {
		return nil, err
	}
	compiled, err := domain.CompileMessageContent(request.Title, request.Markdown, service.contentLimits)
	if err != nil {
		return nil, err
	}
	mode := request.PublishMode
	if mode == "" {
		mode = AnnouncementPublishModeDraft
	}
	now := service.clock.Now().UTC()
	publishAt := copyUTC(request.PublishAt)
	expiresAt := copyUTC(request.ExpiresAt)
	var status domain.MessageStatus
	switch mode {
	case AnnouncementPublishModeDraft:
		status = domain.MessageStatusDraft
		if expiresAt != nil && publishAt != nil && !expiresAt.After(*publishAt) {
			return nil, domain.ErrMessageDatesInvalid
		}
	case AnnouncementPublishModeImmediate:
		status = domain.MessageStatusPublished
		publishedNow := now
		publishAt = &publishedNow
		if expiresAt != nil && !expiresAt.After(now) {
			return nil, domain.ErrMessageDatesInvalid
		}
	case AnnouncementPublishModeScheduled:
		status = domain.MessageStatusScheduled
		if publishAt == nil || !publishAt.After(now) {
			return nil, domain.ErrMessageDatesInvalid
		}
		if expiresAt != nil && !expiresAt.After(*publishAt) {
			return nil, domain.ErrMessageDatesInvalid
		}
	default:
		return nil, ErrInboxRequestInvalid
	}
	logicalID := uuid.NewString()
	copies := make([]domain.Message, 0, len(audiencesByOrganization))
	err = service.transactions.Run(ctx, func(tx context.Context) error {
		for _, organizationID := range sortedAudienceOrgIDs(audiencesByOrganization) {
			category, err := service.categories.FindCategoryByCode(tx, organizationID, request.CategoryCode)
			if err != nil {
				if errors.Is(err, ErrNotFound) {
					return ErrCategoryUnavailable
				}
				return err
			}
			if !category.Enabled {
				return ErrCategoryUnavailable
			}
			message := domain.Message{
				LogicalID:        logicalID,
				OrganizationID:   organizationID,
				SenderID:         request.ActorID,
				CategoryID:       category.ID,
				Kind:             domain.MessageKindAnnouncement,
				Status:           status,
				Title:            compiled.Title,
				BodyHTML:         compiled.HTML,
				PublishAt:        publishAt,
				ExpiresAt:        expiresAt,
				AggregateVersion: 1,
			}
			var event *domain.MessageEvent
			if status == domain.MessageStatusPublished {
				publishedEvent := domain.MessageEvent{
					EventID:          newMessageEventID(),
					EventName:        domain.EventNameMessagePublished,
					EventVersion:     1,
					OrganizationID:   organizationID,
					OccurredAt:       now,
					AggregateVersion: 1,
				}
				event = &publishedEvent
			}
			copy, err := service.messages.PersistMessage(tx, MessagePersistence{Message: message, Audiences: audiencesByOrganization[organizationID], Event: event})
			if err != nil {
				return err
			}
			copies = append(copies, copy)
		}
		if len(request.ImageIDs) > 0 {
			if err := service.files.BindMessageImages(tx, MessageImageBinding{ActorID: request.ActorID, MessageLogicalID: logicalID, ImageIDs: append([]uint(nil), request.ImageIDs...)}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return copies, nil
}

type AnnouncementScan struct{ AfterID, UpperID uint }

type AnnouncementItemResult struct {
	MessageCopyID       uint
	Status, FailureCode string
}

type AnnouncementMaintenanceResult struct {
	Processed, Succeeded, Skipped, Failed int
	Items                                 []AnnouncementItemResult
}

func (service *Service) PublishDueAnnouncements(ctx context.Context, now time.Time, limit int, scan *AnnouncementScan) (AnnouncementMaintenanceResult, error) {
	return service.advanceDueAnnouncements(ctx, now, limit, scan, false)
}

func (service *Service) ExpireDueAnnouncements(ctx context.Context, now time.Time, limit int, scan *AnnouncementScan) (AnnouncementMaintenanceResult, error) {
	return service.advanceDueAnnouncements(ctx, now, limit, scan, true)
}

func (service *Service) advanceDueAnnouncements(ctx context.Context, now time.Time, limit int, scan *AnnouncementScan, expiring bool) (AnnouncementMaintenanceResult, error) {
	result := AnnouncementMaintenanceResult{}
	if service == nil || service.messages == nil || service.transactions == nil {
		return result, ErrMessagingDependency
	}
	store, ok := service.messages.(AnnouncementCleanupStore)
	if !ok {
		return result, ErrMessagingDependency
	}
	if scan == nil || limit < 1 || limit > 1000 || now.IsZero() {
		return result, ErrStateConflict
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if scan.UpperID == 0 {
		upper, err := store.CleanupUpperID(ctx)
		if err != nil {
			return result, err
		}
		scan.UpperID = upper
	}
	candidates, err := store.FindDueAnnouncements(ctx, DueAnnouncementQuery{Now: now, AfterID: scan.AfterID, UpperID: scan.UpperID, Limit: limit, Expiring: expiring})
	if err != nil {
		return result, err
	}
	to, eventName := domain.MessageStatusPublished, domain.EventNameMessagePublished
	if expiring {
		to, eventName = domain.MessageStatusExpired, domain.EventNameMessageExpired
	}
	for _, candidate := range candidates {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		eventID := uuid.NewString()
		err := service.transactions.Run(ctx, func(tx context.Context) error {
			message, err := service.messages.FindMessage(tx, candidate.ID)
			if err != nil {
				return err
			}
			if !announcementDue(message, now, expiring) {
				return ErrStateConflict
			}
			if _, err := domain.TransitionMessage(message.Kind, message.Status, to); err != nil {
				return err
			}
			message.Status = to
			message.AggregateVersion++
			event := domain.MessageEvent{EventID: eventID, EventName: eventName, EventVersion: 1, MessageCopyID: message.ID, OrganizationID: message.OrganizationID, OccurredAt: now.UTC(), AggregateVersion: message.AggregateVersion}
			_, err = service.messages.ChangeMessage(tx, MessageChange{Message: message, Event: event})
			return err
		})
		item := AnnouncementItemResult{MessageCopyID: candidate.ID, Status: "succeeded"}
		switch {
		case errors.Is(err, ErrStateConflict), errors.Is(err, ErrNotFound):
			item.Status = "skipped"
			item.FailureCode = "announcement_state_conflict"
			result.Skipped++
		case err != nil:
			item.Status = "failed"
			item.FailureCode = "announcement_persistence_failed"
			result.Failed++
		default:
			result.Succeeded++
		}
		result.Processed++
		result.Items = append(result.Items, item)
		scan.AfterID = candidate.ID
	}
	if len(candidates) < limit || scan.AfterID >= scan.UpperID {
		*scan = AnnouncementScan{}
	}
	return result, ctx.Err()
}

func announcementDue(message domain.Message, now time.Time, expiring bool) bool {
	if message.Kind != domain.MessageKindAnnouncement {
		return false
	}
	publishDue := message.PublishAt != nil && !message.PublishAt.After(now)
	expired := message.ExpiresAt != nil && !message.ExpiresAt.After(now)
	if expiring {
		return expired && (message.Status == domain.MessageStatusPublished || (message.Status == domain.MessageStatusScheduled && publishDue))
	}
	return message.Status == domain.MessageStatusScheduled && publishDue && !expired
}

func copyUTC(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := value.UTC()
	return &copy
}

type EditAnnouncementRequest struct {
	ActorID      uint
	MessageID    uint
	CategoryCode string
	Title        string
	Markdown     string
	Targets      []DynamicAudienceTarget
	AllUsers     bool
	ImageIDs     []uint
	PublishAt    *time.Time
	ExpiresAt    *time.Time
}

func (service *Service) EditAnnouncement(ctx context.Context, request EditAnnouncementRequest) (domain.Message, error) {
	if service == nil || service.messages == nil || service.categories == nil || service.authorization == nil || service.organizations == nil || service.transactions == nil {
		return domain.Message{}, ErrMessagingDependency
	}
	if len(request.ImageIDs) > 0 && service.files == nil {
		return domain.Message{}, ErrMessagingDependency
	}
	if err := service.requirePermission(ctx, request.ActorID, PermissionAnnouncementManage); err != nil {
		return domain.Message{}, err
	}
	if request.MessageID == 0 {
		return domain.Message{}, ErrNotFound
	}
	message, err := service.messages.FindMessage(ctx, request.MessageID)
	if err != nil {
		return domain.Message{}, err
	}
	if message.Kind != domain.MessageKindAnnouncement {
		return domain.Message{}, ErrNotFound
	}
	if err := service.requireManagedOrg(ctx, request.ActorID, message.OrganizationID, PermissionAnnouncementManage); err != nil {
		return domain.Message{}, err
	}
	now := service.clock.Now().UTC()
	switch message.Status {
	case domain.MessageStatusDraft, domain.MessageStatusScheduled:
	case domain.MessageStatusPublished:
		if message.ExpiresAt != nil && !message.ExpiresAt.After(now) {
			return domain.Message{}, ErrMessageImmutable
		}
	default:
		return domain.Message{}, ErrMessageImmutable
	}
	compiled, err := domain.CompileMessageContent(request.Title, request.Markdown, service.contentLimits)
	if err != nil {
		return domain.Message{}, err
	}
	replacementAudiences, err := service.resolveSingleAudiences(ctx, request.ActorID, message.OrganizationID, request.Targets, request.AllUsers)
	if err != nil {
		return domain.Message{}, err
	}
	categoryID := message.CategoryID
	if request.CategoryCode != "" {
		category, err := service.categories.FindCategoryByCode(ctx, message.OrganizationID, request.CategoryCode)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return domain.Message{}, ErrCategoryUnavailable
			}
			return domain.Message{}, err
		}
		if !category.Enabled {
			return domain.Message{}, ErrCategoryUnavailable
		}
		categoryID = category.ID
	}
	expiresAt := copyUTC(request.ExpiresAt)
	switch message.Status {
	case domain.MessageStatusDraft:
		message.PublishAt = copyUTC(request.PublishAt)
		if expiresAt != nil {
			if !expiresAt.After(now) || (message.PublishAt != nil && !expiresAt.After(*message.PublishAt)) {
				return domain.Message{}, domain.ErrMessageDatesInvalid
			}
		}
	case domain.MessageStatusScheduled:
		publishAt := copyUTC(request.PublishAt)
		if publishAt == nil || !publishAt.After(now) {
			return domain.Message{}, domain.ErrMessageDatesInvalid
		}
		message.PublishAt = publishAt
		if expiresAt != nil && (!expiresAt.After(now) || !expiresAt.After(*publishAt)) {
			return domain.Message{}, domain.ErrMessageDatesInvalid
		}
	case domain.MessageStatusPublished:
		if expiresAt != nil {
			if !expiresAt.After(now) || (message.PublishAt != nil && !expiresAt.After(*message.PublishAt)) {
				return domain.Message{}, domain.ErrMessageDatesInvalid
			}
		}
	}
	message.Title = compiled.Title
	message.BodyHTML = compiled.HTML
	message.CategoryID = categoryID
	message.ExpiresAt = expiresAt
	message.AggregateVersion++
	event := domain.MessageEvent{}
	if message.Status == domain.MessageStatusPublished {
		event = domain.MessageEvent{EventID: uuid.NewString(), EventName: domain.EventNameMessageEdited, EventVersion: 1, MessageCopyID: message.ID, OrganizationID: message.OrganizationID, OccurredAt: now, AggregateVersion: message.AggregateVersion}
	}
	var changed domain.Message
	err = service.transactions.Run(ctx, func(tx context.Context) error {
		updated, err := service.messages.ChangeMessage(tx, MessageChange{Message: message, ReplaceAudiences: &replacementAudiences, Event: event})
		if err != nil {
			return err
		}
		if len(request.ImageIDs) > 0 {
			if err := service.files.BindMessageImages(tx, MessageImageBinding{ActorID: request.ActorID, MessageLogicalID: updated.LogicalID, ImageIDs: append([]uint(nil), request.ImageIDs...)}); err != nil {
				return err
			}
		}
		changed = updated
		return nil
	})
	if err != nil {
		return domain.Message{}, err
	}
	return changed, nil
}

func (service *Service) resolveSingleAudiences(ctx context.Context, actorID, organizationID uint, targets []DynamicAudienceTarget, allUsers bool) ([]domain.AudienceRule, error) {
	if allUsers {
		scope, err := service.authorization.OrganizationScope(ctx, actorID, PermissionAnnouncementManage)
		if err != nil {
			return nil, err
		}
		if len(targets) != 0 || !scope.All {
			return nil, ErrOrganizationNotManaged
		}
		return []domain.AudienceRule{{OrganizationID: organizationID, Type: domain.AudienceTypeAll}}, nil
	}
	audiencesByOrganization, err := service.resolveAudiences(ctx, actorID, targets, false)
	if err != nil {
		return nil, err
	}
	replacementAudiences, ok := audiencesByOrganization[organizationID]
	if !ok || len(audiencesByOrganization) != 1 {
		return nil, ErrOrganizationNotManaged
	}
	return replacementAudiences, nil
}

func (service *Service) resolveAudiences(ctx context.Context, actorID uint, targets []DynamicAudienceTarget, allUsers bool) (map[uint][]domain.AudienceRule, error) {
	scope, err := service.authorization.OrganizationScope(ctx, actorID, PermissionAnnouncementManage)
	if err != nil {
		return nil, err
	}
	if allUsers {
		if len(targets) != 0 || !scope.All {
			return nil, ErrOrganizationNotManaged
		}
		allOrganizations, ok := service.organizations.(AllOrganizationAudienceReader)
		if !ok {
			return nil, ErrMessagingDependency
		}
		organizationIDs, err := allOrganizations.AllOrganizationIDs(ctx)
		if err != nil {
			return nil, err
		}
		if len(organizationIDs) == 0 {
			return nil, ErrAudienceInvalid
		}
		result := make(map[uint][]domain.AudienceRule, len(organizationIDs))
		for _, organizationID := range uniqueOrganizationIDs(organizationIDs) {
			if organizationID == 0 {
				continue
			}
			result[organizationID] = []domain.AudienceRule{{OrganizationID: organizationID, Type: domain.AudienceTypeAll}}
		}
		if len(result) == 0 {
			return nil, ErrAudienceInvalid
		}
		return result, nil
	}
	if len(targets) == 0 {
		return nil, ErrAudienceInvalid
	}
	managed, err := service.managedOrganizationIDs(ctx, actorID, PermissionAnnouncementManage)
	if err != nil {
		return nil, err
	}
	managedSet := make(map[uint]struct{}, len(managed))
	for _, organizationID := range managed {
		managedSet[organizationID] = struct{}{}
	}
	result := make(map[uint][]domain.AudienceRule, len(targets))
	seen := make(map[uint]map[audienceRuleKey]struct{}, len(targets))
	for _, target := range targets {
		if target.Type == domain.AudienceTypeAll {
			return nil, ErrAudienceInvalid
		}
		rule := domain.AudienceRule{OrganizationID: target.OrganizationID, Type: target.Type, RoleID: target.RoleID}
		if err := domain.ValidateAudienceRule(rule); err != nil {
			return nil, ErrAudienceInvalid
		}
		if _, ok := managedSet[rule.OrganizationID]; !ok {
			return nil, ErrOrganizationNotManaged
		}
		key := audienceRuleKey{typ: rule.Type, roleID: rule.RoleID}
		if seen[rule.OrganizationID] == nil {
			seen[rule.OrganizationID] = make(map[audienceRuleKey]struct{})
		}
		if _, duplicate := seen[rule.OrganizationID][key]; duplicate {
			continue
		}
		seen[rule.OrganizationID][key] = struct{}{}
		result[rule.OrganizationID] = append(result[rule.OrganizationID], rule)
	}
	return result, nil
}

type audienceRuleKey struct {
	typ    domain.AudienceType
	roleID uint
}

func sortedAudienceOrgIDs(audiences map[uint][]domain.AudienceRule) []uint {
	organizationIDs := make([]uint, 0, len(audiences))
	for organizationID := range audiences {
		organizationIDs = append(organizationIDs, organizationID)
	}
	sort.Slice(organizationIDs, func(left, right int) bool { return organizationIDs[left] < organizationIDs[right] })
	return organizationIDs
}

func uniqueOrganizationIDs(ids []uint) []uint {
	seen := make(map[uint]struct{}, len(ids))
	result := make([]uint, 0, len(ids))
	for _, id := range ids {
		if _, duplicate := seen[id]; id == 0 || duplicate {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result
}
