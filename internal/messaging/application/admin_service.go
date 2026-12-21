package application

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"admin/internal/messaging/domain"
)

const (
	PermissionOutboxReplay      = "admin.messages.outbox.replay"
	PermissionConsumerDLQManage = "admin.messages.dead-letter.manage"
)

type ManagedAudienceRule struct {
	OrganizationID uint
	Type           domain.AudienceType
	RoleID         uint
	RoleName       string
}

type ManagedAnnouncement struct {
	Message          domain.Message
	OrganizationName string
	CategoryName     string
	CategoryCode     string
	SenderName       string
	ImageIDs         []uint
	Audiences        []ManagedAudienceRule
}

type ManagedCategory struct {
	Category         domain.MessageCategory
	OrganizationName string
}

type AnnouncementOptions struct {
	AllOrganizations bool
	Organizations    []OrganizationOption
	Roles            []RoleOption
	Categories       []ManagedCategory
}

type CategoryOptions struct {
	AllOrganizations bool
	Organizations    []OrganizationOption
}

type AdminAnnouncementImageReadRequest struct {
	ActorID   uint
	MessageID uint
	ImageID   uint
}

type PublishAnnouncementRequest struct {
	ActorID   uint
	MessageID uint
	ImageIDs  []uint
	Immediate bool
}

func (service *Service) ListAnnouncements(ctx context.Context, request ManagedMessageListRequest) ([]ManagedAnnouncement, int64, error) {
	if service == nil || service.messages == nil {
		return nil, 0, ErrMessagingDependency
	}
	if err := service.requirePermission(ctx, request.ActorID, PermissionAnnouncementManage); err != nil {
		return nil, 0, err
	}
	if request.Offset < 0 || request.Limit < 0 {
		return nil, 0, ErrInboxRequestInvalid
	}
	organizationIDs, err := service.managedOrganizationIDs(ctx, request.ActorID, PermissionAnnouncementManage)
	if err != nil {
		return nil, 0, err
	}
	if request.OrganizationID != 0 {
		if !containsOrganizationID(organizationIDs, request.OrganizationID) {
			return nil, 0, ErrOrganizationNotManaged
		}
		organizationIDs = []uint{request.OrganizationID}
	}
	messages, total, err := service.messages.ListMessages(ctx, MessageListQuery{
		OrganizationIDs: organizationIDs,
		LogicalID:       strings.TrimSpace(request.LogicalID),
		Statuses:        append([]domain.MessageStatus(nil), request.Statuses...),
		CategoryID:      request.CategoryID,
		Keyword:         request.Keyword,
		Offset:          request.Offset,
		Limit:           request.Limit,
	})
	if err != nil {
		return nil, 0, err
	}
	enriched, err := service.EnrichAnnouncements(ctx, messages)
	if err != nil {
		return nil, 0, err
	}
	return enriched, total, nil
}

func (service *Service) GetAnnouncement(ctx context.Context, actorID, messageID uint) (ManagedAnnouncement, error) {
	if service == nil || service.messages == nil {
		return ManagedAnnouncement{}, ErrMessagingDependency
	}
	if err := service.requirePermission(ctx, actorID, PermissionAnnouncementManage); err != nil {
		return ManagedAnnouncement{}, err
	}
	if messageID == 0 {
		return ManagedAnnouncement{}, ErrNotFound
	}
	message, err := service.messages.FindMessage(ctx, messageID)
	if err != nil {
		return ManagedAnnouncement{}, err
	}
	if message.Kind != domain.MessageKindAnnouncement {
		return ManagedAnnouncement{}, ErrNotFound
	}
	if err := service.requireManagedOrg(ctx, actorID, message.OrganizationID, PermissionAnnouncementManage); err != nil {
		return ManagedAnnouncement{}, err
	}
	enriched, err := service.EnrichAnnouncements(ctx, []domain.Message{message})
	if err != nil {
		return ManagedAnnouncement{}, err
	}
	return enriched[0], nil
}

func (service *Service) PublishAnnouncement(ctx context.Context, request PublishAnnouncementRequest) (domain.Message, error) {
	if service == nil || service.messages == nil || service.transactions == nil {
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
	case domain.MessageStatusDraft:
		publishAt := copyUTC(message.PublishAt)
		if request.Immediate {
			publishedNow := now
			message.Status = domain.MessageStatusPublished
			message.PublishAt = &publishedNow
			if message.ExpiresAt != nil && !message.ExpiresAt.After(now) {
				return domain.Message{}, ErrMessageImmutable
			}
		} else if publishAt != nil && publishAt.After(now) {
			message.Status = domain.MessageStatusScheduled
			message.PublishAt = publishAt
			if message.ExpiresAt != nil && (!message.ExpiresAt.After(now) || !message.ExpiresAt.After(*publishAt)) {
				return domain.Message{}, ErrMessageImmutable
			}
		} else {
			publishedNow := now
			message.Status = domain.MessageStatusPublished
			message.PublishAt = &publishedNow
			if message.ExpiresAt != nil && !message.ExpiresAt.After(now) {
				return domain.Message{}, ErrMessageImmutable
			}
		}
	case domain.MessageStatusScheduled:
		if !request.Immediate {
			return domain.Message{}, ErrMessageImmutable
		}
		if message.ExpiresAt != nil && !message.ExpiresAt.After(now) {
			return domain.Message{}, ErrMessageImmutable
		}
		publishedNow := now
		message.Status = domain.MessageStatusPublished
		message.PublishAt = &publishedNow
	default:
		return domain.Message{}, ErrMessageImmutable
	}
	message.AggregateVersion++
	event := domain.MessageEvent{}
	if message.Status == domain.MessageStatusPublished {
		event = domain.MessageEvent{EventID: newMessageEventID(), EventName: domain.EventNameMessagePublished, EventVersion: 1, MessageCopyID: message.ID, OrganizationID: message.OrganizationID, OccurredAt: now, AggregateVersion: message.AggregateVersion}
	}
	var published domain.Message
	if err := service.transactions.Run(ctx, func(tx context.Context) error {
		changed, err := service.messages.ChangeMessage(tx, MessageChange{Message: message, Event: event})
		if err != nil {
			return err
		}
		if len(request.ImageIDs) > 0 {
			if err := service.files.BindMessageImages(tx, MessageImageBinding{ActorID: request.ActorID, MessageLogicalID: changed.LogicalID, ImageIDs: append([]uint(nil), request.ImageIDs...)}); err != nil {
				return err
			}
		}
		published = changed
		return nil
	}); err != nil {
		return domain.Message{}, err
	}
	return published, nil
}

func (service *Service) UnscheduleAnnouncement(ctx context.Context, actorID, messageID uint) (domain.Message, error) {
	if service == nil || service.messages == nil || service.transactions == nil {
		return domain.Message{}, ErrMessagingDependency
	}
	if err := service.requirePermission(ctx, actorID, PermissionAnnouncementManage); err != nil {
		return domain.Message{}, err
	}
	if messageID == 0 {
		return domain.Message{}, ErrNotFound
	}
	message, err := service.messages.FindMessage(ctx, messageID)
	if err != nil {
		return domain.Message{}, err
	}
	if message.Kind != domain.MessageKindAnnouncement {
		return domain.Message{}, ErrNotFound
	}
	if err := service.requireManagedOrg(ctx, actorID, message.OrganizationID, PermissionAnnouncementManage); err != nil {
		return domain.Message{}, err
	}
	if message.Status != domain.MessageStatusScheduled || !domain.CanTransitionMessage(message.Kind, message.Status, domain.MessageStatusDraft) {
		return domain.Message{}, ErrMessageImmutable
	}
	message.Status = domain.MessageStatusDraft
	message.AggregateVersion++
	var updated domain.Message
	if err := service.transactions.Run(ctx, func(tx context.Context) error {
		changed, err := service.messages.ChangeMessage(tx, MessageChange{Message: message})
		if err != nil {
			return err
		}
		updated = changed
		return nil
	}); err != nil {
		return domain.Message{}, err
	}
	return updated, nil
}

func (service *Service) DeleteDraftAnnouncement(ctx context.Context, actorID, messageID uint) error {
	if service == nil || service.messages == nil {
		return ErrMessagingDependency
	}
	if err := service.requirePermission(ctx, actorID, PermissionAnnouncementManage); err != nil {
		return err
	}
	if messageID == 0 {
		return ErrNotFound
	}
	message, err := service.messages.FindMessage(ctx, messageID)
	if err != nil {
		return err
	}
	if message.Kind != domain.MessageKindAnnouncement {
		return ErrNotFound
	}
	if err := service.requireManagedOrg(ctx, actorID, message.OrganizationID, PermissionAnnouncementManage); err != nil {
		return err
	}
	if message.Status != domain.MessageStatusDraft {
		return ErrMessageImmutable
	}
	deleted, err := service.messages.DeleteDraftMessage(ctx, message.ID, message.AggregateVersion)
	if err != nil {
		return err
	}
	if !deleted {
		return ErrStateConflict
	}
	return nil
}

func (service *Service) OpenAnnouncementImage(ctx context.Context, request AdminAnnouncementImageReadRequest) (MessageImageContent, error) {
	if service == nil || service.messages == nil || service.files == nil || service.authorization == nil || service.organizations == nil {
		return MessageImageContent{}, ErrMessagingDependency
	}
	if err := service.requirePermission(ctx, request.ActorID, PermissionAnnouncementManage); err != nil {
		return MessageImageContent{}, err
	}
	if request.MessageID == 0 || request.ImageID == 0 {
		return MessageImageContent{}, ErrInboxRequestInvalid
	}
	message, err := service.messages.FindMessage(ctx, request.MessageID)
	if err != nil {
		return MessageImageContent{}, err
	}
	if message.Kind != domain.MessageKindAnnouncement {
		return MessageImageContent{}, ErrNotFound
	}
	if err := service.requireManagedOrg(ctx, request.ActorID, message.OrganizationID, PermissionAnnouncementManage); err != nil {
		return MessageImageContent{}, err
	}
	return service.files.OpenMessageImage(ctx, VisibleMessageImage{ID: request.ImageID, MessageLogicalID: message.LogicalID})
}

func (service *Service) GetAnnouncementOptions(ctx context.Context, actorID uint) (AnnouncementOptions, error) {
	if service == nil || service.categories == nil || service.authorization == nil || service.organizations == nil {
		return AnnouncementOptions{}, ErrMessagingDependency
	}
	if err := service.requirePermission(ctx, actorID, PermissionAnnouncementManage); err != nil {
		return AnnouncementOptions{}, err
	}
	allOrganizations, organizationIDs, err := service.managedScope(ctx, actorID, PermissionAnnouncementManage)
	if err != nil {
		return AnnouncementOptions{}, err
	}
	organizations, err := service.managedOrgOptions(ctx, organizationIDs)
	if err != nil {
		return AnnouncementOptions{}, err
	}
	roles := []RoleOption{}
	if reader := service.audienceRoleReader(); reader != nil {
		loadedRoles, err := reader.ListSelectableRoles(ctx)
		if err != nil {
			return AnnouncementOptions{}, err
		}
		if loadedRoles != nil {
			roles = loadedRoles
		}
	}
	rawCategories, _, err := service.categories.ListCategories(ctx, CategoryListQuery{OrganizationIDs: organizationIDs, EnabledOnly: true})
	if err != nil {
		return AnnouncementOptions{}, err
	}
	orgNames := make(map[uint]string, len(organizations))
	for _, org := range organizations {
		orgNames[org.ID] = org.Name
	}
	categories := make([]ManagedCategory, len(rawCategories))
	for index, category := range rawCategories {
		categories[index] = ManagedCategory{Category: category, OrganizationName: orgNames[category.OrganizationID]}
	}
	return AnnouncementOptions{
		AllOrganizations: allOrganizations,
		Organizations:    organizations,
		Roles:            roles,
		Categories:       categories,
	}, nil
}

func (service *Service) GetCategoryOptions(ctx context.Context, actorID uint) (CategoryOptions, error) {
	if service == nil || service.authorization == nil || service.organizations == nil {
		return CategoryOptions{}, ErrMessagingDependency
	}
	if err := service.requirePermission(ctx, actorID, PermissionCategoryManage); err != nil {
		return CategoryOptions{}, err
	}
	allOrganizations, organizationIDs, err := service.managedScope(ctx, actorID, PermissionCategoryManage)
	if err != nil {
		return CategoryOptions{}, err
	}
	organizations, err := service.managedOrgOptions(ctx, organizationIDs)
	if err != nil {
		return CategoryOptions{}, err
	}
	return CategoryOptions{
		AllOrganizations: allOrganizations,
		Organizations:    organizations,
	}, nil
}

func (service *Service) EnrichAnnouncements(ctx context.Context, messages []domain.Message) ([]ManagedAnnouncement, error) {
	if len(messages) == 0 {
		return []ManagedAnnouncement{}, nil
	}
	messageIDs := make([]uint, 0, len(messages))
	categoryIDs := make([]uint, 0, len(messages))
	organizationIDs := make([]uint, 0, len(messages))
	senderIDs := make([]uint, 0, len(messages))
	logicalIDs := make([]string, 0, len(messages))
	categorySeen := make(map[uint]struct{}, len(messages))
	organizationSeen := make(map[uint]struct{}, len(messages))
	senderSeen := make(map[uint]struct{}, len(messages))
	logicalSeen := make(map[string]struct{}, len(messages))
	for _, message := range messages {
		if message.ID != 0 {
			messageIDs = append(messageIDs, message.ID)
		}
		if message.CategoryID != 0 {
			if _, ok := categorySeen[message.CategoryID]; !ok {
				categorySeen[message.CategoryID] = struct{}{}
				categoryIDs = append(categoryIDs, message.CategoryID)
			}
		}
		if message.OrganizationID != 0 {
			if _, ok := organizationSeen[message.OrganizationID]; !ok {
				organizationSeen[message.OrganizationID] = struct{}{}
				organizationIDs = append(organizationIDs, message.OrganizationID)
			}
		}
		if message.SenderID != 0 {
			if _, ok := senderSeen[message.SenderID]; !ok {
				senderSeen[message.SenderID] = struct{}{}
				senderIDs = append(senderIDs, message.SenderID)
			}
		}
		if message.LogicalID != "" {
			if _, ok := logicalSeen[message.LogicalID]; !ok {
				logicalSeen[message.LogicalID] = struct{}{}
				logicalIDs = append(logicalIDs, message.LogicalID)
			}
		}
	}
	categoriesByID := make(map[uint]domain.MessageCategory, len(categoryIDs))
	if len(categoryIDs) > 0 && service.categories != nil {
		categories, err := service.categories.ListCategoriesByIDs(ctx, categoryIDs)
		if err != nil {
			return nil, err
		}
		for _, category := range categories {
			categoriesByID[category.ID] = category
		}
	}
	var organizationNames map[uint]string
	if len(organizationIDs) > 0 {
		if reader, ok := service.organizations.(OrganizationNamesReader); ok {
			names, err := reader.OrganizationNames(ctx, organizationIDs)
			if err != nil {
				return nil, err
			}
			organizationNames = names
		}
	}
	var senderNames map[uint]string
	if len(senderIDs) > 0 {
		if reader, ok := service.identity.(IdentityNamesReader); ok {
			names, err := reader.LookupUserDisplayNames(ctx, senderIDs)
			if err != nil {
				return nil, err
			}
			senderNames = names
		}
	}
	var boundImageIDs map[string][]uint
	if len(logicalIDs) > 0 {
		if reader, ok := service.files.(MessageImageIDsReader); ok {
			images, err := reader.ListBoundMessageImageIDs(ctx, logicalIDs)
			if err != nil {
				return nil, err
			}
			boundImageIDs = images
		}
	}
	var audiencesByMessageID map[uint][]domain.AudienceRule
	roleIDs := make([]uint, 0)
	roleSeen := make(map[uint]struct{})
	if len(messageIDs) > 0 && service.messages != nil {
		loadedAudiences, err := service.messages.AudienceRulesByMsgIDs(ctx, messageIDs)
		if err != nil {
			return nil, err
		}
		audiencesByMessageID = loadedAudiences
		for _, rules := range loadedAudiences {
			for _, rule := range rules {
				if rule.Type == domain.AudienceTypeRole && rule.RoleID != 0 {
					if _, ok := roleSeen[rule.RoleID]; !ok {
						roleSeen[rule.RoleID] = struct{}{}
						roleIDs = append(roleIDs, rule.RoleID)
					}
				}
			}
		}
	}
	var roleNames map[uint]string
	if len(roleIDs) > 0 {
		if reader := service.audienceRoleReader(); reader != nil {
			names, err := reader.RoleNames(ctx, roleIDs)
			if err != nil {
				return nil, err
			}
			roleNames = names
		}
	}
	items := make([]ManagedAnnouncement, len(messages))
	for index, message := range messages {
		category := categoriesByID[message.CategoryID]
		var imageIDs []uint
		if boundImageIDs != nil {
			if ids := boundImageIDs[message.LogicalID]; len(ids) > 0 {
				imageIDs = append([]uint(nil), ids...)
			}
		}
		rawRules := audiencesByMessageID[message.ID]
		audiences := make([]ManagedAudienceRule, len(rawRules))
		for ruleIndex, rule := range rawRules {
			roleName := ""
			if rule.Type == domain.AudienceTypeRole && rule.RoleID != 0 && roleNames != nil {
				roleName = roleNames[rule.RoleID]
			}
			audiences[ruleIndex] = ManagedAudienceRule{
				OrganizationID: rule.OrganizationID,
				Type:           rule.Type,
				RoleID:         rule.RoleID,
				RoleName:       roleName,
			}
		}
		items[index] = ManagedAnnouncement{
			Message:          message,
			OrganizationName: organizationNames[message.OrganizationID],
			CategoryName:     category.Name,
			CategoryCode:     category.Code,
			SenderName:       senderNames[message.SenderID],
			ImageIDs:         imageIDs,
			Audiences:        audiences,
		}
	}
	return items, nil
}

func (service *Service) audienceRoleReader() AudienceRoleReader {
	if reader, ok := service.organizations.(AudienceRoleReader); ok {
		return reader
	}
	if reader, ok := service.authorization.(AudienceRoleReader); ok {
		return reader
	}
	return nil
}

func (service *Service) managedOrgOptions(ctx context.Context, organizationIDs []uint) ([]OrganizationOption, error) {
	unique := uniqueOrganizationIDs(organizationIDs)
	if len(unique) == 0 {
		return []OrganizationOption{}, nil
	}
	if reader, ok := service.organizations.(OrganizationCatalogReader); ok {
		options, err := reader.ManagedOrgSummaries(ctx, unique)
		if err != nil {
			return nil, err
		}
		if options == nil {
			return []OrganizationOption{}, nil
		}
		return options, nil
	}
	var names map[uint]string
	if reader, ok := service.organizations.(OrganizationNamesReader); ok {
		loaded, err := reader.OrganizationNames(ctx, unique)
		if err != nil {
			return nil, err
		}
		names = loaded
	}
	options := make([]OrganizationOption, len(unique))
	for index, id := range unique {
		options[index] = OrganizationOption{ID: id, Name: names[id], Status: 1}
	}
	return options, nil
}

func newMessageEventID() string {
	return uuid.NewString()
}

type AdminOutboxListRequest struct {
	ActorID  uint
	Statuses []domain.OutboxStatus
	Offset   int
	Limit    int
}

func (service *Service) ListOutboxes(ctx context.Context, request AdminOutboxListRequest) ([]domain.MessageOutbox, int64, error) {
	if service == nil || service.outboxes == nil {
		return nil, 0, ErrMessagingDependency
	}
	if err := service.requireSuperAdmin(ctx, request.ActorID, PermissionOutboxReplay); err != nil {
		return nil, 0, err
	}
	if request.Offset < 0 || request.Limit < 0 {
		return nil, 0, ErrInboxRequestInvalid
	}
	statuses := append([]domain.OutboxStatus(nil), request.Statuses...)
	if len(statuses) == 0 {
		statuses = []domain.OutboxStatus{domain.OutboxStatusDead}
	}
	return service.outboxes.ListOutboxes(ctx, OutboxListQuery{Statuses: statuses, Offset: request.Offset, Limit: request.Limit})
}

func (service *Service) ReplayOutbox(ctx context.Context, actorID, outboxID uint) error {
	if service == nil || service.outboxes == nil {
		return ErrMessagingDependency
	}
	if err := service.requireSuperAdmin(ctx, actorID, PermissionOutboxReplay); err != nil {
		return err
	}
	if outboxID == 0 {
		return ErrNotFound
	}
	changed, err := service.outboxes.ReplayOutbox(ctx, outboxID)
	if err != nil {
		return err
	}
	if !changed {
		return ErrNotFound
	}
	return nil
}

type AdminConsumerDeadLetterListRequest struct {
	ActorID      uint
	Statuses     []domain.ConsumerDLQStatus
	ConsumerName string
	Offset       int
	Limit        int
}

func (service *Service) ListDLQ(ctx context.Context, request AdminConsumerDeadLetterListRequest) ([]ConsumerDeadLetter, int64, error) {
	if service == nil || service.consumerDeadLetters == nil {
		return nil, 0, ErrMessagingDependency
	}
	if err := service.requireSuperAdmin(ctx, request.ActorID, PermissionConsumerDLQManage); err != nil {
		return nil, 0, err
	}
	if request.Offset < 0 || request.Limit < 0 {
		return nil, 0, ErrInboxRequestInvalid
	}
	return service.consumerDeadLetters.ListDLQ(ctx, ConsumerDeadLetterListQuery{Statuses: append([]domain.ConsumerDLQStatus(nil), request.Statuses...), ConsumerName: request.ConsumerName, Offset: request.Offset, Limit: request.Limit})
}

func (service *Service) ReplayDLQ(ctx context.Context, actorID, deadLetterID uint) (ConsumerDeadLetter, error) {
	if service == nil || service.consumerDeadLetterReplay == nil {
		return ConsumerDeadLetter{}, ErrMessagingDependency
	}
	if err := service.requireSuperAdmin(ctx, actorID, PermissionConsumerDLQManage); err != nil {
		return ConsumerDeadLetter{}, err
	}
	if deadLetterID == 0 {
		return ConsumerDeadLetter{}, ErrNotFound
	}
	deadLetter, replayed, err := service.consumerDeadLetterReplay.Replay(ctx, deadLetterID)
	if err != nil {
		return ConsumerDeadLetter{}, err
	}
	if !replayed {
		return ConsumerDeadLetter{}, ErrStateConflict
	}
	return deadLetter, nil
}

func (service *Service) DiscardDLQ(ctx context.Context, actorID, deadLetterID uint) error {
	if service == nil || service.consumerDeadLetters == nil {
		return ErrMessagingDependency
	}
	if err := service.requireSuperAdmin(ctx, actorID, PermissionConsumerDLQManage); err != nil {
		return err
	}
	if deadLetterID == 0 {
		return ErrNotFound
	}
	discarded, err := service.consumerDeadLetters.DiscardDLQ(ctx, deadLetterID, service.clock.Now().UTC())
	if err != nil {
		return err
	}
	if !discarded {
		return ErrNotFound
	}
	return nil
}

func (service *Service) requireSuperAdmin(ctx context.Context, actorID uint, permission string) error {
	if err := service.requirePermission(ctx, actorID, permission); err != nil {
		return err
	}
	if service.authorization == nil {
		return ErrPermissionDenied
	}
	scope, err := service.authorization.OrganizationScope(ctx, actorID, permission)
	if err != nil {
		return err
	}
	if !scope.All {
		return ErrPermissionDenied
	}
	return nil
}
