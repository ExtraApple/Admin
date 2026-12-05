package app

import (
	"context"
	"errors"
	"strconv"
	"time"

	authgorm "admin/internal/authorization/adapters/gorm"
	authapplication "admin/internal/authorization/application"
	authdomain "admin/internal/authorization/domain"
	filesapplication "admin/internal/files/application"
	identityapplication "admin/internal/identity/application"
	messaginggorm "admin/internal/messaging/adapters/gorm"
	messagingrabbitmq "admin/internal/messaging/adapters/rabbitmq"
	messagingredis "admin/internal/messaging/adapters/redis"
	messagingapplication "admin/internal/messaging/application"
	messagingdomain "admin/internal/messaging/domain"
	"admin/internal/organization"
	platformconfig "admin/internal/platform/config"
	platformdatabase "admin/internal/platform/database"
	platformrabbitmq "admin/internal/platform/rabbitmq"
	"admin/internal/uploadsecurity"

	"github.com/google/uuid"
	amqp "github.com/rabbitmq/amqp091-go"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

const messagingConsumerName = "websocket"

type messagingComposition struct {
	service   *messagingapplication.Service
	tickets   *messagingapplication.WebSocketTicketService
	gateway   *messagingapplication.WebSocketGateway
	refresh   *messagingapplication.RefreshHub
	readiness *messagingapplication.ReadinessService
	jobs      []BackgroundJob
	close     func() error
}

func newMessagingComposition(resources Resources, config platformconfig.Config, identity identityCore, authorization *authapplication.Service, files filesComposition) messagingComposition {
	repository := messaginggorm.NewRepository(resources.DB)
	configured := messagingBrokerConfigured(config.RabbitMQ)
	brokerState := messagingapplication.NewBrokerState()
	organizations := organization.NewGORMRepository(resources.DB)
	scope := organization.NewScopeReader(organizations, organization.NewHierarchy(organizations))
	roles := authgorm.NewRepository(resources.DB)
	identityReader := messagingIdentityReader{users: identity.repository}
	organizationReader := messagingOrganizationReader{scope: scope, roles: roles}
	var retryDelays []time.Duration
	var factory *messagingrabbitmq.ResilientChannelFactory
	workerID := "messaging-" + uuid.NewString()
	runtimeLogger := newMessagingRuntimeLogger(resources.Logger)
	var replayService *messagingapplication.ConsumerDeadLetterReplayService
	if configured {
		retryDelays = messagingapplication.DefaultRetryDelays(config.RabbitMQ.RetryDelaysSeconds)
		factory = messagingrabbitmq.NewResilientChannelFactory(func(ctx context.Context) (*amqp.Connection, error) {
			return platformrabbitmq.OpenContext(ctx, config.RabbitMQ)
		}, messagingrabbitmq.Topology{Consumer: messagingConsumerName, RetryDelays: retryDelays, DLQRetention: messagingapplication.DefaultDLQRetention(config.RabbitMQ.DLQRetentionDays)})
		replayService = messagingapplication.NewConsumerDeadLetterReplayService(messagingapplication.ConsumerDeadLetterReplayConfig{Store: repository, Publisher: messagingrabbitmq.NewConsumerReplayPublisher(factory), WorkerID: workerID, Logger: runtimeLogger})
	}
	service := messagingapplication.NewService(messagingapplication.Dependencies{
		Messages: repository, Categories: repository, Inbox: repository,
		Outboxes: repository, ConsumerDeadLetters: repository, ConsumerDeadLetterReplay: replayService,
		Identity: identityReader, Organizations: organizationReader,
		Authorization: messagingAuthorizationReader{service: authorization}, Files: messagingFilesReader{service: files.service},
		Transactions: platformdatabase.NewTransactionRunner(resources.DB),
		ContentLimits: messagingdomain.ContentLimits{
			MaxTitleRunes: config.Messaging.MaxTitleRunes,
			MaxBodyRunes:  config.Messaging.MaxBodyRunes,
		},
	})
	hub := messagingapplication.NewRefreshHub()
	readiness := messagingapplication.NewReadinessService(configured, brokerState, repository)

	ticketService := messagingapplication.NewWebSocketTicketService(messagingredis.NewWebSocketTicketStore(resources.Redis))
	gateway := messagingapplication.NewWebSocketGateway(messagingapplication.WebSocketGatewayConfig{
		Tickets:  ticketService,
		Hub:      hub,
		Recovery: messagingredis.NewRefreshReplayStore(resources.Redis),
		Users:    messagingWebSocketUserGuard{users: identity.repository},
	})
	rotation := filesapplication.RotationConfig{
		Enabled:    config.FileRotation.Enabled,
		Days:       config.FileRotation.Days,
		HotBucket:  config.FileRotation.HotBucket,
		ColdBucket: config.FileRotation.ColdBucket,
		BatchSize:  config.FileRotation.BatchSize,
	}
	cleanupRunner := messagingapplication.NewCleanupRunner(messagingapplication.CleanupRunnerConfig{
		Store:            repository,
		Service:          service,
		ImageCleanup:     newMessagingImageCleanupTask(files.service, rotation),
		Logger:           runtimeLogger,
		WorkerID:         workerID,
		BatchSize:        config.Messaging.CleanupBatchSize,
		BrokerConfigured: configured,
	})
	refreshSubscriber := messagingredis.NewRefreshSubscriber(resources.Redis)
	composition := messagingComposition{
		service: service, tickets: ticketService, gateway: gateway, refresh: hub, readiness: readiness,
		jobs: []BackgroundJob{
			{Name: "messaging-refresh-subscriber", Run: func(ctx context.Context) {
				messagingapplication.RunRefreshSubscriberLoop(ctx, func(loopCtx context.Context) error {
					return refreshSubscriber.Run(loopCtx, hub)
				}, runtimeLogger)
			}},
			{Name: "messaging-cleanup", Run: cleanupRunner.Run},
		},
	}
	if !configured {
		return composition
	}
	outbox := messagingapplication.NewOutboxWorker(messagingapplication.OutboxWorkerConfig{
		Store:          repository,
		Publisher:      messagingrabbitmq.NewPublisher(factory),
		WorkerID:       workerID,
		Lease:          time.Duration(config.RabbitMQ.WorkerLeaseSeconds) * time.Second,
		ConfirmTimeout: time.Duration(config.RabbitMQ.ConfirmTimeoutSeconds) * time.Second,
		RetryDelays:    retryDelays,
		Logger:         runtimeLogger,
	})
	recorder := messagingapplication.NewConsumerDeadLetterRecorder(messagingapplication.ConsumerDeadLetterRecorderConfig{Store: repository, Metrics: messagingapplication.NewLoggingMetrics(runtimeLogger), Logger: runtimeLogger})
	failureRouter := messagingrabbitmq.NewRecordingFailureRouter(messagingrabbitmq.NewConsumerFailurePublisher(messagingConsumerName, factory))
	consumer := messagingapplication.NewEventConsumer(messagingapplication.EventConsumerConfig{
		ConsumerName:         messagingConsumerName,
		WorkerID:             workerID,
		Lease:                time.Duration(config.RabbitMQ.WorkerLeaseSeconds) * time.Second,
		BatchSize:            messagingapplication.DefaultConsumerBatchSize,
		MaxAudienceUsers:     config.Messaging.MaxAudienceUsers,
		Messages:             repository,
		Organizations:        organizationReader,
		Identity:             identityReader,
		Store:                repository,
		Stream:               messagingredis.NewRefreshStreamPublisher(resources.Redis),
		SnapshotTransactions: platformdatabase.NewTransactionRunner(resources.DB),
		Logger:               runtimeLogger,
	})
	competing := messagingrabbitmq.NewCompetingConsumer(messagingrabbitmq.CompetingConsumerConfig{Queue: messagingrabbitmq.ConsumerQueueName(messagingConsumerName), ConsumerName: messagingConsumerName, Channels: factory, Processor: consumer, Failures: failureRouter, Logger: runtimeLogger})
	composition.jobs = append(composition.jobs,
		BackgroundJob{Name: "messaging-outbox", Run: func(ctx context.Context) {
			messagingapplication.RunOutboxLoop(ctx, outbox, runtimeLogger, brokerState)
		}},
		BackgroundJob{Name: "messaging-consumer", Run: func(ctx context.Context) {
			messagingapplication.RunConsumerLoop(ctx, competing.Run, runtimeLogger, brokerState)
		}},
	)
	for attempt := 1; attempt <= len(retryDelays); attempt++ {
		recorderConsumer := messagingrabbitmq.NewConsumerDeadLetterConsumer(messagingrabbitmq.ConsumerDeadLetterConsumerConfig{
			Queue:         messagingrabbitmq.ConsumerDeadLetterAttemptQueueName(messagingConsumerName, attempt),
			ConsumerName:  messagingConsumerName,
			OriginalQueue: messagingrabbitmq.ConsumerQueueName(messagingConsumerName),
			Channels:      factory,
			Recorder:      recorder,
			Logger:        runtimeLogger,
		})
		currentRecorderConsumer := recorderConsumer
		composition.jobs = append(composition.jobs, BackgroundJob{Name: "messaging-dlq-recorder-" + strconv.Itoa(attempt), Run: func(ctx context.Context) {
			messagingapplication.RunDeadLetterConsumerLoop(ctx, currentRecorderConsumer.Run, runtimeLogger)
		}})
	}

	composition.close = factory.Close
	return composition
}

func messagingBrokerConfigured(config platformconfig.RabbitMQConfig) bool {
	return config.Host != "" && config.Port > 0
}

func newMessagingImageCleanupTask(filesService *filesapplication.Service, rotation filesapplication.RotationConfig) messagingapplication.CleanupTaskFunc {
	scan := &filesapplication.MessageImageCleanupScan{}
	return func(ctx context.Context, now time.Time, batchSize int) messagingapplication.CleanupTaskReport {
		if filesService == nil {
			return messagingapplication.CleanupTaskReport{Status: "failed"}
		}
		result, err := filesService.CleanupMessageImages(ctx, now, batchSize, scan, rotation)
		report := messagingapplication.CleanupTaskReport{
			Processed: result.Processed,
			Succeeded: result.Succeeded,
			Skipped:   result.Skipped,
			Failed:    result.Failed,
		}
		for _, item := range result.Items {
			if item.FailureCode != "" {
				report.Items = append(report.Items, messagingapplication.CleanupFailureItem{
					FileID:       item.FileID,
					CleanupJobID: item.CleanupJobID,
					RetryAttempt: item.RetryAttempt,
					Stage:        item.Stage,
					FailureCode:  item.FailureCode,
				})
			}
		}
		if err != nil {
			report.Status = "failed"
		}
		return report
	}
}

func newMessagingRuntimeLogger(logger *zap.Logger) messagingapplication.RuntimeLogger {
	return messagingapplication.NewAllowlistedRuntimeLogger(messagingZapSink{logger: logger})
}

type messagingZapSink struct{ logger *zap.Logger }

func (sink messagingZapSink) Info(message string, fields ...messagingapplication.RuntimeLogField) {
	sink.log(zap.InfoLevel, message, fields...)
}

func (sink messagingZapSink) Warn(message string, fields ...messagingapplication.RuntimeLogField) {
	sink.log(zap.WarnLevel, message, fields...)
}

func (sink messagingZapSink) log(level zapcore.Level, message string, fields ...messagingapplication.RuntimeLogField) {
	if sink.logger == nil {
		return
	}
	encoded := make([]zap.Field, 0, len(fields))
	for _, field := range fields {
		switch value := field.Value.(type) {
		case string:
			encoded = append(encoded, zap.String(field.Key, value))
		case bool:
			encoded = append(encoded, zap.Bool(field.Key, value))
		case int:
			encoded = append(encoded, zap.Int(field.Key, value))
		case int64:
			encoded = append(encoded, zap.Int64(field.Key, value))
		case uint:
			encoded = append(encoded, zap.Uint(field.Key, value))
		case uint64:
			encoded = append(encoded, zap.Uint64(field.Key, value))
		case time.Duration:
			encoded = append(encoded, zap.Duration(field.Key, value))
		}
	}
	sink.logger.Check(level, message).Write(encoded...)
}

type messagingWebSocketUserGuard struct {
	users identityapplication.UserRepository
}

func (guard messagingWebSocketUserGuard) IsActive(ctx context.Context, userID uint) (bool, error) {
	user, err := guard.users.FindByID(ctx, userID)
	if err != nil {
		if errors.Is(err, identityapplication.ErrUserNotFound) {
			return false, nil
		}
		return false, err
	}
	return user.Enabled(), nil
}

type messagingUserReader interface {
	identityapplication.UserRepository
	identityapplication.UserDisplayNameReader
}

type messagingIdentityReader struct {
	users messagingUserReader
}

func (reader messagingIdentityReader) LookupUser(ctx context.Context, userID uint) (messagingapplication.IdentityUser, error) {
	user, err := reader.users.FindByID(ctx, userID)
	if err != nil {
		return messagingapplication.IdentityUser{}, err
	}
	displayName := user.Nickname
	if displayName == "" {
		displayName = user.Username
	}
	return messagingapplication.IdentityUser{ID: user.ID, DisplayName: displayName, Enabled: user.Status == 1}, nil
}

func (reader messagingIdentityReader) LookupVerifiedEmail(ctx context.Context, userID uint) (messagingapplication.VerifiedEmail, bool, error) {
	user, err := reader.users.FindByID(ctx, userID)
	if err != nil {
		return messagingapplication.VerifiedEmail{}, false, err
	}
	if user.Email == "" || user.EmailVerifiedAt == nil {
		return messagingapplication.VerifiedEmail{}, false, nil
	}
	return messagingapplication.VerifiedEmail{Address: user.Email}, true, nil
}

func (reader messagingIdentityReader) LookupUserDisplayNames(ctx context.Context, userIDs []uint) (map[uint]string, error) {
	return reader.users.LookupDisplayNamesByIDs(ctx, userIDs)
}

type messagingRoleReader interface {
	UserIDsByRole(context.Context, uint) ([]uint, error)
	RoleIDsByUser(context.Context, uint) ([]uint, error)
	authapplication.RoleCatalogReader
}

type messagingOrganizationReader struct {
	scope organization.ScopeReader
	roles messagingRoleReader
}

func (reader messagingOrganizationReader) Memberships(ctx context.Context, userID uint) ([]messagingapplication.OrganizationMembership, error) {
	memberships, err := reader.scope.Memberships(ctx, userID)
	if err != nil {
		return nil, err
	}
	result := make([]messagingapplication.OrganizationMembership, len(memberships))
	for index, membership := range memberships {
		result[index] = messagingapplication.OrganizationMembership{OrganizationID: membership.OrganizationID, JoinedAt: membership.JoinedAt}
	}
	return result, nil
}

func (reader messagingOrganizationReader) DescendantOrganizationIDs(ctx context.Context, organizationIDs []uint) ([]uint, error) {
	return reader.scope.DescendantOrganizationIDs(ctx, organizationIDs)
}
func (reader messagingOrganizationReader) AllOrganizationIDs(ctx context.Context) ([]uint, error) {
	return reader.scope.AllOrganizationIDs(ctx)
}

func (reader messagingOrganizationReader) MemberUserIDs(ctx context.Context, organizationID uint) ([]uint, error) {
	return reader.scope.MemberUserIDs(ctx, organizationID)
}

func (reader messagingOrganizationReader) RoleUserIDs(ctx context.Context, roleID uint) ([]uint, error) {
	return reader.roles.UserIDsByRole(ctx, roleID)
}

func (reader messagingOrganizationReader) RoleIDs(ctx context.Context, userID uint) ([]uint, error) {
	return reader.roles.RoleIDsByUser(ctx, userID)
}

func (reader messagingOrganizationReader) OrganizationNames(ctx context.Context, ids []uint) (map[uint]string, error) {
	return reader.scope.OrganizationNames(ctx, ids)
}

func (reader messagingOrganizationReader) ManagedOrganizationSummaries(ctx context.Context, ids []uint) ([]messagingapplication.OrganizationOption, error) {
	summaries, err := reader.scope.OrganizationSummaries(ctx, ids)
	if err != nil {
		return nil, err
	}
	options := make([]messagingapplication.OrganizationOption, len(summaries))
	for index, summary := range summaries {
		options[index] = messagingapplication.OrganizationOption{
			ID:       summary.ID,
			ParentID: summary.ParentID,
			Name:     summary.Name,
			Code:     summary.Code,
			Sort:     summary.Sort,
			Status:   summary.Status,
		}
	}
	return options, nil
}

func (reader messagingOrganizationReader) ListSelectableRoles(ctx context.Context) ([]messagingapplication.RoleOption, error) {
	roles, err := reader.roles.ListEnabledRoles(ctx)
	if err != nil {
		return nil, err
	}
	options := make([]messagingapplication.RoleOption, len(roles))
	for index, role := range roles {
		options[index] = messagingapplication.RoleOption{
			ID:   role.ID,
			Code: role.Code,
			Name: role.Name,
			Sort: role.Sort,
		}
	}
	return options, nil
}

func (reader messagingOrganizationReader) RoleNames(ctx context.Context, roleIDs []uint) (map[uint]string, error) {
	roles, err := reader.roles.ListRolesByIDs(ctx, roleIDs)
	if err != nil {
		return nil, err
	}
	names := make(map[uint]string, len(roles))
	for _, role := range roles {
		names[role.ID] = role.Name
	}
	return names, nil
}

type messagingAuthorizationReader struct{ service *authapplication.Service }

func (reader messagingAuthorizationReader) HasPermission(ctx context.Context, userID uint, permissionCode string) (bool, error) {
	permissions, err := reader.service.Permissions(ctx, userID)
	if err != nil {
		return false, err
	}
	for _, code := range permissions {
		if code == permissionCode {
			return true, nil
		}
	}
	return false, nil
}

func (reader messagingAuthorizationReader) OrganizationScope(ctx context.Context, userID uint) (messagingapplication.MessageOrganizationScope, error) {
	scope, err := reader.service.ResolveOrganizationScope(ctx, authdomain.Principal{UserID: userID})
	if err != nil {
		return messagingapplication.MessageOrganizationScope{}, err
	}
	return messagingapplication.MessageOrganizationScope{All: scope.All, OrganizationIDs: scope.OrganizationIDs}, nil
}

type messagingFilesReader struct{ service *filesapplication.Service }

func (reader messagingFilesReader) UploadMessageImage(ctx context.Context, input messagingapplication.MessageImageUpload) (messagingapplication.TemporaryMessageImage, error) {
	image, err := reader.service.UploadMessageImage(ctx, filesapplication.MessageImageUploadInput{UploaderID: input.UploaderID, FileName: input.FileName, ContentType: input.ContentType, Size: input.Size, Reader: input.Reader})
	return messagingapplication.TemporaryMessageImage{ID: image.ID, ExpiresAt: image.ExpiresAt}, err
}

func (reader messagingFilesReader) BindMessageImages(ctx context.Context, input messagingapplication.MessageImageBinding) error {
	return reader.service.BindMessageImages(ctx, filesapplication.MessageImageBindRequest{ActorID: input.ActorID, MessageLogicalID: input.MessageLogicalID, ImageIDs: input.ImageIDs})
}

func (reader messagingFilesReader) OpenMessageImage(ctx context.Context, input messagingapplication.VisibleMessageImage) (messagingapplication.MessageImageContent, error) {
	image, err := reader.service.OpenMessageImage(ctx, filesapplication.MessageImageOpenRequest{ID: input.ID, MessageLogicalID: input.MessageLogicalID})
	if err != nil {
		return messagingapplication.MessageImageContent{}, translateMessagingImageError(err)
	}
	return messagingapplication.MessageImageContent{Reader: image.Reader, ContentType: image.ContentType, Size: image.Size}, nil
}

func (reader messagingFilesReader) ListBoundMessageImageIDs(ctx context.Context, logicalMessageIDs []string) (map[string][]uint, error) {
	ids, err := reader.service.ListBoundMessageImageIDs(ctx, logicalMessageIDs)
	if err != nil {
		return nil, translateMessagingImageError(err)
	}
	return ids, nil
}

func translateMessagingImageError(err error) error {
	code, ok := uploadsecurity.CodeOf(err)
	if !ok {
		return messagingapplication.ErrMessagingDependency
	}
	switch code {
	case uploadsecurity.CodeFileNotFound, uploadsecurity.CodeFileAccessInvalid, uploadsecurity.CodeStorageObjectNotFound:
		return messagingapplication.ErrNotFound
	default:
		return messagingapplication.ErrMessagingDependency
	}
}

var _ messagingapplication.IdentityReader = messagingIdentityReader{}
var _ messagingapplication.OrganizationAudienceReader = messagingOrganizationReader{}
var _ messagingapplication.AuthorizationReader = messagingAuthorizationReader{}
var _ messagingapplication.MessageImageFiles = messagingFilesReader{}
var _ messagingapplication.OrganizationNamesReader = messagingOrganizationReader{}
var _ messagingapplication.MessageImageIDsReader = messagingFilesReader{}
var _ messagingapplication.IdentityNamesReader = messagingIdentityReader{}
var _ messagingapplication.OrganizationCatalogReader = messagingOrganizationReader{}
var _ messagingapplication.AudienceRoleReader = messagingOrganizationReader{}
