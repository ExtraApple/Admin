package application

import (
	"cmp"
	"context"
	"errors"
	"io"
	"slices"
	"time"
	"admin/internal/messaging/domain"
)

var (
	ErrMessagingDependency           = errors.New("messaging dependency is unavailable")
	ErrInboxRequestInvalid           = errors.New("inbox request is invalid")
	ErrRevokeNotAllowed              = errors.New("message revoke is not allowed")
	ErrPermissionDenied              = errors.New("messaging permission is denied")
	ErrOrganizationNotManaged        = errors.New("message organization is outside the management scope")
	ErrCategoryInUse                 = errors.New("message category is referenced")
	ErrCategoryUnavailable           = errors.New("message category is unavailable")
	ErrAudienceInvalid               = errors.New("announcement audience is invalid")
	ErrMessageImmutable              = errors.New("message kind is immutable")
	ErrNotificationProjectionInvalid = errors.New("notification projection request is invalid")
)

type Clock interface {
	Now() time.Time
}

type ClockFunc func() time.Time

func (clock ClockFunc) Now() time.Time { return clock() }

type Dependencies struct {
	// wiring: required —— 缺失时公告查询、创建、编辑与撤销返回 messaging_dependency_unavailable
	Messages MessageStore
	// wiring: required —— 缺失时分类管理与公告创建返回 messaging_dependency_unavailable
	Categories CategoryStore
	// wiring: required —— 缺失时收件箱查询与标记已读返回 messaging_dependency_unavailable
	Inbox InboxStore
	// wiring: required —— 缺失时 Outbox 管理与死信重放返回 messaging_dependency_unavailable
	Outboxes OutboxStore
	// wiring: required —— 缺失时 Consumer 死信查询与丢弃返回 messaging_dependency_unavailable
	ConsumerDeadLetters ConsumerDeadLetterStore
	// wiring: required —— 缺失时死信重放返回 messaging_dependency_unavailable；Broker 未配置时组合根赋 nil，仅该路径不可用
	ConsumerDeadLetterReplay *ConsumerDeadLetterReplayService
	// wiring: required —— 缺失时通知投影返回 messaging_dependency_unavailable
	Identity IdentityReader
	// wiring: required —— 缺失时受众解析失败，收件箱、公告与撤销返回 messaging_dependency_unavailable
	Organizations OrganizationAudienceReader
	// wiring: required —— 缺失时权限与数据范围校验失败，分类、公告与撤销返回 messaging_dependency_unavailable
	Authorization AuthorizationReader
	// wiring: required —— 缺失时消息图片上传、绑定与读取返回 messaging_dependency_unavailable
	Files MessageImageFiles
	// wiring: optional —— 缺失时 constructor 兜底 directTransactionRunner{}，事务退化为直通执行
	Transactions TransactionRunner
	// wiring: optional —— 缺失时 constructor 兜底 domain.DefaultContentLimits()（标题 100 / 正文 20000）
	ContentLimits domain.ContentLimits
	// wiring: optional —— 缺失时 constructor 兜底 ClockFunc(time.Now)
	Clock Clock
}

type Service struct {
	messages                 MessageStore
	categories               CategoryStore
	inbox                    InboxStore
	outboxes                 OutboxStore
	consumerDeadLetters      ConsumerDeadLetterStore
	consumerDeadLetterReplay *ConsumerDeadLetterReplayService
	identity                 IdentityReader
	organizations            OrganizationAudienceReader
	authorization            AuthorizationReader
	files                    MessageImageFiles
	transactions             TransactionRunner
	contentLimits            domain.ContentLimits
	clock                    Clock
}

func NewService(dependencies Dependencies) *Service {
	if dependencies.Clock == nil {
		dependencies.Clock = ClockFunc(time.Now)
	}
	if dependencies.Transactions == nil {
		dependencies.Transactions = directTransactionRunner{}
	}
	if dependencies.ContentLimits == (domain.ContentLimits{}) {
		dependencies.ContentLimits = domain.DefaultContentLimits()
	}
	return &Service{
		messages: dependencies.Messages, categories: dependencies.Categories, inbox: dependencies.Inbox,
		outboxes: dependencies.Outboxes,
		consumerDeadLetters: dependencies.ConsumerDeadLetters, consumerDeadLetterReplay: dependencies.ConsumerDeadLetterReplay,
		identity: dependencies.Identity, organizations: dependencies.Organizations, authorization: dependencies.Authorization,
		files: dependencies.Files, transactions: dependencies.Transactions,
		contentLimits: dependencies.ContentLimits, clock: dependencies.Clock,
	}
}

func (service *Service) currentRoleIDs(ctx context.Context, userID uint, requested []uint) ([]uint, error) {
	if reader, ok := service.organizations.(UserRoleIDsReader); ok {
		return reader.RoleIDs(ctx, userID)
	}
	return append([]uint(nil), requested...), nil
}

type InboxQueryRequest struct {
	UserID     uint
	RoleIDs    []uint
	CategoryID uint
	Read       *bool
	Keyword    string
	Offset     int
	Limit      int
}

type InboxResult struct {
	Items []InboxMessage
	Total int64
}

func (service *Service) ListInbox(ctx context.Context, request InboxQueryRequest) (InboxResult, error) {
	if service == nil || service.inbox == nil || service.organizations == nil {
		return InboxResult{}, ErrMessagingDependency
	}
	if request.UserID == 0 || request.Offset < 0 || request.Limit < 0 {
		return InboxResult{}, ErrInboxRequestInvalid
	}
	memberships, err := service.organizations.Memberships(ctx, request.UserID)
	if err != nil {
		return InboxResult{}, err
	}
	roleIDs, err := service.currentRoleIDs(ctx, request.UserID, request.RoleIDs)
	if err != nil {
		return InboxResult{}, err
	}
	now := service.clock.Now().UTC()
	items, total, err := service.inbox.ListInbox(ctx, InboxQuery{UserID: request.UserID, Memberships: memberships, RoleIDs: roleIDs, CategoryID: request.CategoryID, Read: request.Read, Keyword: request.Keyword, Now: now, Offset: request.Offset, Limit: request.Limit})
	if err != nil {
		return InboxResult{}, err
	}
	if err := service.enrichInboxMessages(ctx, items, now); err != nil {
		return InboxResult{}, err
	}
	return InboxResult{Items: items, Total: total}, nil
}

func (service *Service) GetInboxMessage(ctx context.Context, request InboxIdentityRequest) (InboxMessage, error) {
	if service == nil || service.inbox == nil || service.organizations == nil {
		return InboxMessage{}, ErrMessagingDependency
	}
	if request.UserID == 0 || request.MessageID == 0 {
		return InboxMessage{}, ErrInboxRequestInvalid
	}
	memberships, err := service.organizations.Memberships(ctx, request.UserID)
	if err != nil {
		return InboxMessage{}, err
	}
	roleIDs, err := service.currentRoleIDs(ctx, request.UserID, request.RoleIDs)
	if err != nil {
		return InboxMessage{}, err
	}
	now := service.clock.Now().UTC()
	item, visible, err := service.inbox.FindInboxMessage(ctx, InboxIdentity{UserID: request.UserID, MessageID: request.MessageID, Memberships: memberships, RoleIDs: roleIDs, Now: now})
	if err != nil {
		return InboxMessage{}, err
	}
	if !visible {
		return InboxMessage{}, ErrNotFound
	}
	items := []InboxMessage{item}
	if err := service.enrichInboxMessages(ctx, items, now); err != nil {
		return InboxMessage{}, err
	}
	return items[0], nil
}

type UserCategoryListRequest struct {
	UserID  uint
	RoleIDs []uint
}

func (service *Service) ListUserCategories(ctx context.Context, request UserCategoryListRequest) ([]UserMessageCategory, error) {
	if service == nil || service.categories == nil || service.inbox == nil || service.organizations == nil {
		return nil, ErrMessagingDependency
	}
	if request.UserID == 0 {
		return nil, ErrInboxRequestInvalid
	}
	memberships, err := service.organizations.Memberships(ctx, request.UserID)
	if err != nil {
		return nil, err
	}
	membershipOrgIDs := make([]uint, 0, len(memberships))
	orgSeen := make(map[uint]struct{}, len(memberships))
	for _, membership := range memberships {
		if membership.OrganizationID == 0 {
			continue
		}
		if _, ok := orgSeen[membership.OrganizationID]; ok {
			continue
		}
		orgSeen[membership.OrganizationID] = struct{}{}
		membershipOrgIDs = append(membershipOrgIDs, membership.OrganizationID)
	}
	if len(membershipOrgIDs) == 0 {
		return []UserMessageCategory{}, nil
	}
	roleIDs, err := service.currentRoleIDs(ctx, request.UserID, request.RoleIDs)
	if err != nil {
		return nil, err
	}
	enabledCategories, _, err := service.categories.ListCategories(ctx, CategoryListQuery{OrganizationIDs: membershipOrgIDs, EnabledOnly: true})
	if err != nil {
		return nil, err
	}
	windowCategoryIDs, err := service.inbox.ListInboxCategoryIDs(ctx, InboxQuery{UserID: request.UserID, Memberships: memberships, RoleIDs: roleIDs, Now: service.clock.Now().UTC()})
	if err != nil {
		return nil, err
	}
	byID := make(map[uint]domain.MessageCategory, len(enabledCategories)+len(windowCategoryIDs))
	for _, category := range enabledCategories {
		byID[category.ID] = category
	}
	missingIDs := make([]uint, 0, len(windowCategoryIDs))
	for _, categoryID := range windowCategoryIDs {
		if categoryID == 0 {
			continue
		}
		if _, exists := byID[categoryID]; !exists {
			missingIDs = append(missingIDs, categoryID)
		}
	}
	if len(missingIDs) > 0 {
		extraCategories, err := service.categories.ListCategoriesByIDs(ctx, missingIDs)
		if err != nil {
			return nil, err
		}
		for _, category := range extraCategories {
			byID[category.ID] = category
		}
	}
	merged := make([]domain.MessageCategory, 0, len(byID))
	orgIDs := make([]uint, 0, len(byID))
	orgIDSeen := make(map[uint]struct{}, len(byID))
	for _, category := range byID {
		merged = append(merged, category)
		if category.OrganizationID != 0 {
			if _, ok := orgIDSeen[category.OrganizationID]; !ok {
				orgIDSeen[category.OrganizationID] = struct{}{}
				orgIDs = append(orgIDs, category.OrganizationID)
			}
		}
	}
	slices.SortFunc(merged, func(a, b domain.MessageCategory) int {
		if a.OrganizationID != b.OrganizationID {
			return cmp.Compare(a.OrganizationID, b.OrganizationID)
		}
		if a.Sort != b.Sort {
			return cmp.Compare(a.Sort, b.Sort)
		}
		return cmp.Compare(a.ID, b.ID)
	})
	var orgNames map[uint]string
	if len(orgIDs) > 0 {
		if reader, ok := service.organizations.(OrganizationNamesReader); ok {
			orgNames, err = reader.OrganizationNames(ctx, orgIDs)
			if err != nil {
				return nil, err
			}
		}
	}
	result := make([]UserMessageCategory, len(merged))
	for index, category := range merged {
		result[index] = UserMessageCategory{Category: category, OrganizationName: orgNames[category.OrganizationID]}
	}
	return result, nil
}

func (service *Service) enrichInboxMessages(ctx context.Context, items []InboxMessage, now time.Time) error {
	if len(items) == 0 {
		return nil
	}
	categoryIDs := make([]uint, 0, len(items))
	categorySeen := make(map[uint]struct{}, len(items))
	organizationIDs := make([]uint, 0, len(items))
	organizationSeen := make(map[uint]struct{}, len(items))
	publishedLogicalIDs := make([]string, 0, len(items))
	logicalSeen := make(map[string]struct{}, len(items))
	for index := range items {
		message := items[index].Message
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
		if isEffectivelyPublished(message, now) {
			if message.LogicalID != "" {
				if _, ok := logicalSeen[message.LogicalID]; !ok {
					logicalSeen[message.LogicalID] = struct{}{}
					publishedLogicalIDs = append(publishedLogicalIDs, message.LogicalID)
				}
			}
		} else {
			items[index].ImageIDs = nil
		}
	}
	var categoryNames map[uint]string
	if len(categoryIDs) > 0 && service.categories != nil {
		categories, err := service.categories.ListCategoriesByIDs(ctx, categoryIDs)
		if err != nil {
			return err
		}
		categoryNames = make(map[uint]string, len(categories))
		for _, category := range categories {
			categoryNames[category.ID] = category.Name
		}
	}
	var organizationNames map[uint]string
	if len(organizationIDs) > 0 {
		if reader, ok := service.organizations.(OrganizationNamesReader); ok {
			names, err := reader.OrganizationNames(ctx, organizationIDs)
			if err != nil {
				return err
			}
			organizationNames = names
		}
	}
	var boundImageIDs map[string][]uint
	if len(publishedLogicalIDs) > 0 {
		if reader, ok := service.files.(MessageImageIDsReader); ok {
			images, err := reader.ListBoundMessageImageIDs(ctx, publishedLogicalIDs)
			if err != nil {
				return err
			}
			boundImageIDs = images
		}
	}
	for index := range items {
		message := items[index].Message
		if categoryNames != nil {
			items[index].CategoryName = categoryNames[message.CategoryID]
		}
		if organizationNames != nil {
			items[index].OrganizationName = organizationNames[message.OrganizationID]
		}
		if isEffectivelyPublished(message, now) {
			if boundImageIDs != nil {
				if ids := boundImageIDs[message.LogicalID]; len(ids) > 0 {
					items[index].ImageIDs = append([]uint(nil), ids...)
				} else {
					items[index].ImageIDs = nil
				}
			}
		} else {
			items[index].ImageIDs = nil
		}
	}
	return nil
}

func isEffectivelyPublished(message domain.Message, now time.Time) bool {
	return message.Status == domain.MessageStatusPublished && (message.ExpiresAt == nil || message.ExpiresAt.After(now))
}

type InboxIdentityRequest struct {
	UserID    uint
	MessageID uint
	RoleIDs   []uint
}

type UnreadInboxRequest struct {
	UserID  uint
	RoleIDs []uint
}

func (service *Service) MarkInboxRead(ctx context.Context, request InboxIdentityRequest) error {
	if service == nil || service.inbox == nil || service.organizations == nil {
		return ErrMessagingDependency
	}
	if request.UserID == 0 || request.MessageID == 0 {
		return ErrInboxRequestInvalid
	}
	memberships, err := service.organizations.Memberships(ctx, request.UserID)
	if err != nil {
		return err
	}
	roleIDs, err := service.currentRoleIDs(ctx, request.UserID, request.RoleIDs)
	if err != nil {
		return err
	}
	changed, err := service.inbox.MarkInboxRead(ctx, InboxIdentity{UserID: request.UserID, MessageID: request.MessageID, Memberships: memberships, RoleIDs: roleIDs, Now: service.clock.Now().UTC()}, service.clock.Now().UTC())
	if err != nil {
		return err
	}
	if !changed {
		return ErrNotFound
	}
	return nil
}

func (service *Service) CountUnreadInbox(ctx context.Context, request UnreadInboxRequest) (UnreadInboxCount, error) {
	if service == nil || service.inbox == nil || service.organizations == nil {
		return UnreadInboxCount{}, ErrMessagingDependency
	}
	if request.UserID == 0 {
		return UnreadInboxCount{}, ErrInboxRequestInvalid
	}
	memberships, err := service.organizations.Memberships(ctx, request.UserID)
	if err != nil {
		return UnreadInboxCount{}, err
	}
	roleIDs, err := service.currentRoleIDs(ctx, request.UserID, request.RoleIDs)
	if err != nil {
		return UnreadInboxCount{}, err
	}
	return service.inbox.CountUnreadInbox(ctx, InboxQuery{UserID: request.UserID, Memberships: memberships, RoleIDs: roleIDs, Now: service.clock.Now().UTC()})
}

type MessageImageUploadRequest struct {
	UserID                uint
	FileName, ContentType string
	Size                  int64
	Reader                io.Reader
}

func (service *Service) UploadMessageImage(ctx context.Context, request MessageImageUploadRequest) (TemporaryMessageImage, error) {
	if service == nil || service.files == nil || request.UserID == 0 || request.Reader == nil || request.Size < 0 || request.FileName == "" || request.ContentType == "" {
		return TemporaryMessageImage{}, ErrInboxRequestInvalid
	}
	return service.files.UploadMessageImage(ctx, MessageImageUpload{UploaderID: request.UserID, FileName: request.FileName, ContentType: request.ContentType, Size: request.Size, Reader: request.Reader})
}

type MessageImageReadRequest struct {
	UserID    uint
	MessageID uint
	ImageID   uint
	RoleIDs   []uint
}

func (service *Service) OpenVisibleMessageImage(ctx context.Context, request MessageImageReadRequest) (MessageImageContent, error) {
	if service == nil || service.inbox == nil || service.organizations == nil || service.files == nil {
		return MessageImageContent{}, ErrMessagingDependency
	}
	if request.UserID == 0 || request.MessageID == 0 || request.ImageID == 0 {
		return MessageImageContent{}, ErrInboxRequestInvalid
	}
	memberships, err := service.organizations.Memberships(ctx, request.UserID)
	if err != nil {
		return MessageImageContent{}, err
	}
	roleIDs, err := service.currentRoleIDs(ctx, request.UserID, request.RoleIDs)
	if err != nil {
		return MessageImageContent{}, err
	}
	now := service.clock.Now().UTC()
	inbox, visible, err := service.inbox.FindInboxMessage(ctx, InboxIdentity{UserID: request.UserID, MessageID: request.MessageID, Memberships: memberships, RoleIDs: roleIDs, Now: now})
	if err != nil {
		return MessageImageContent{}, err
	}
	if !visible || inbox.Message.Kind != domain.MessageKindAnnouncement || inbox.Message.Status != domain.MessageStatusPublished || (inbox.Message.ExpiresAt != nil && !inbox.Message.ExpiresAt.After(now)) {
		return MessageImageContent{}, ErrNotFound
	}
	return service.files.OpenMessageImage(ctx, VisibleMessageImage{ID: request.ImageID, MessageLogicalID: inbox.Message.LogicalID})
}
