package application

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

const (
	defaultCleanupBatchSize            = 100
	defaultCleanupInterval             = time.Hour
	defaultCleanupRoundTimeout         = 15 * time.Minute
	defaultCleanupLegacyTaskTimeout    = 30 * time.Second
	defaultCleanupTaskTimeout          = 5 * time.Minute
	defaultCleanupLegacyLimit          = 500
	defaultFinalDeadLetterRetentionAge = 30 * 24 * time.Hour
)

// CleanupFailureItem carries only bounded, safe dimensions for a failed item
// during periodic maintenance.
type CleanupFailureItem struct {
	FileID        uint
	CleanupJobID  uint
	MessageCopyID uint
	RetryAttempt  uint
	Stage         string
	FailureCode   string
}

// CleanupTaskReport is the provider-neutral summary returned by a periodic
// cleanup task, including caller-injected non-Messaging tasks.
type CleanupTaskReport struct {
	Processed int
	Succeeded int
	Skipped   int
	Failed    int
	Status    string
	TimedOut  bool
	Items     []CleanupFailureItem
}

// CleanupTaskFunc executes an injected cleanup task (such as Files-owned
// message-image cleanup) without coupling Messaging to foreign domain types.
type CleanupTaskFunc func(ctx context.Context, now time.Time, batchSize int) CleanupTaskReport

// CleanupMaintenanceStore exposes Messaging-owned retention cleanup queries.
type CleanupMaintenanceStore interface {
	CleanupAudienceDeliveries(ctx context.Context, cutoff time.Time, limit int) (int64, error)
	CleanupFinalConsumerDeadLetters(ctx context.Context, cutoff time.Time, limit int) (int64, error)
}

type CleanupRunnerConfig struct {
	Store            CleanupMaintenanceStore
	Service          *Service
	ImageCleanup     CleanupTaskFunc
	Logger           RuntimeLogger
	WorkerID         string
	BatchSize        int
	BrokerConfigured bool
	Clock            Clock
	Interval         time.Duration
}

// CleanupRunner owns the single-process periodic maintenance round for
// Messaging and coordinates injected external cleanup tasks under one bounded
// UTC schedule.
type CleanupRunner struct {
	store            CleanupMaintenanceStore
	service          *Service
	imageCleanup     CleanupTaskFunc
	logger           RuntimeLogger
	workerID         string
	batchSize        int
	brokerConfigured bool
	clock            Clock
	interval         time.Duration
	publishScan      *AnnouncementScan
	expireScan       *AnnouncementScan
}

func NewCleanupRunner(config CleanupRunnerConfig) *CleanupRunner {
	batchSize := config.BatchSize
	if batchSize < 1 {
		batchSize = defaultCleanupBatchSize
	}
	logger := config.Logger
	if logger == nil {
		logger = discardRuntimeLogger{}
	}
	clock := config.Clock
	if clock == nil {
		clock = ClockFunc(time.Now)
	}
	interval := config.Interval
	if interval <= 0 {
		interval = defaultCleanupInterval
	}
	return &CleanupRunner{
		store:            config.Store,
		service:          config.Service,
		imageCleanup:     config.ImageCleanup,
		logger:           logger,
		workerID:         config.WorkerID,
		batchSize:        batchSize,
		brokerConfigured: config.BrokerConfigured,
		clock:            clock,
		interval:         interval,
		publishScan:      &AnnouncementScan{},
		expireScan:       &AnnouncementScan{},
	}
}

func (runner *CleanupRunner) Run(ctx context.Context) {
	if runner == nil {
		return
	}
	runner.RunRound(ctx)
	for waitRuntimeInterval(ctx, runner.interval) {
		runner.RunRound(ctx)
	}
}

func (runner *CleanupRunner) RunRound(ctx context.Context) {
	if runner == nil {
		return
	}
	now := runner.clock.Now().UTC()
	runID := uuid.NewString()
	started := time.Now()
	roundResult := CleanupTaskReport{}
	roundStatus := "succeeded"
	roundTimedOut := false
	runner.logger.Info(
		"messaging_cleanup_started",
		runtimeField("run_id", runID),
		runtimeField("worker_id", runner.workerID),
		runtimeField("run_at", now.Format(time.RFC3339Nano)),
		runtimeField("batch_size", runner.batchSize),
	)
	parent, cancel := context.WithTimeout(ctx, defaultCleanupRoundTimeout)
	defer cancel()

	runTask := func(task string, timeout time.Duration, execute func(context.Context) CleanupTaskReport) {
		if parent.Err() != nil {
			runner.logger.Info(
				"messaging_cleanup_task_skipped",
				append(
					cleanupTaskFields(runID, runner.workerID, task, CleanupTaskReport{Status: "skipped"}),
					runtimeField("duration_ms", int64(0)),
				)...,
			)
			return
		}
		runner.logger.Info(
			"messaging_cleanup_task_started",
			runtimeField("run_id", runID),
			runtimeField("worker_id", runner.workerID),
			runtimeField("task", task),
		)
		taskStarted := time.Now()
		child, stop := context.WithTimeout(parent, timeout)
		result := execute(child)
		childErr := child.Err()
		stop()
		if errors.Is(childErr, context.DeadlineExceeded) {
			result.TimedOut = true
			result.Status = "timed_out"
			roundTimedOut = true
			roundStatus = "timed_out"
		} else {
			if result.Status == "" {
				if result.Failed > 0 {
					result.Status = "failed"
				} else {
					result.Status = "succeeded"
				}
			}
			if result.Status == "timed_out" {
				result.TimedOut = true
				roundTimedOut = true
				roundStatus = "timed_out"
			} else if result.Status == "failed" || result.Failed > 0 {
				if roundStatus == "succeeded" {
					roundStatus = "failed"
				}
			}
		}
		roundResult.Processed += result.Processed
		roundResult.Succeeded += result.Succeeded
		roundResult.Skipped += result.Skipped
		roundResult.Failed += result.Failed
		for _, item := range result.Items {
			fields := []RuntimeLogField{
				runtimeField("run_id", runID),
				runtimeField("worker_id", runner.workerID),
				runtimeField("task", task),
				runtimeField("stage", item.Stage),
				runtimeField("failure_code", item.FailureCode),
			}
			if item.FileID != 0 {
				fields = append(fields, runtimeField("file_id", item.FileID))
			}
			if item.CleanupJobID != 0 {
				fields = append(fields, runtimeField("cleanup_job_id", item.CleanupJobID))
			}
			if item.MessageCopyID != 0 {
				fields = append(fields, runtimeField("message_copy_id", item.MessageCopyID))
			}
			if item.RetryAttempt != 0 {
				fields = append(fields, runtimeField("retry_attempt", item.RetryAttempt))
			}
			runner.logger.Warn("messaging_cleanup_item_failed", fields...)
			if item.Stage == "dead" {
				runner.logger.Warn("messaging_cleanup_dead_lettered", fields...)
			}
		}
		runner.logger.Info(
			"messaging_cleanup_task_finished",
			append(
				cleanupTaskFields(runID, runner.workerID, task, result),
				runtimeField("duration_ms", time.Since(taskStarted).Milliseconds()),
			)...,
		)
	}

	legacyResult := func(taskCtx context.Context, cleanup func(context.Context) (int64, error)) CleanupTaskReport {
		processed, err := cleanup(taskCtx)
		result := CleanupTaskReport{Processed: int(processed), Succeeded: int(processed)}
		if err != nil {
			result.Processed = 0
			result.Succeeded = 0
			result.Status = "failed"
		}
		return result
	}

	runTask("cleanup_audience_deliveries", defaultCleanupLegacyTaskTimeout, func(taskCtx context.Context) CleanupTaskReport {
		if runner.store == nil {
			return CleanupTaskReport{Status: "failed"}
		}
		return legacyResult(taskCtx, func(cleanupCtx context.Context) (int64, error) {
			return runner.store.CleanupAudienceDeliveries(cleanupCtx, now, defaultCleanupLegacyLimit)
		})
	})

	runTask("cleanup_consumer_dead_letters", defaultCleanupLegacyTaskTimeout, func(taskCtx context.Context) CleanupTaskReport {
		if runner.store == nil {
			return CleanupTaskReport{Status: "failed"}
		}
		return legacyResult(taskCtx, func(cleanupCtx context.Context) (int64, error) {
			return runner.store.CleanupFinalConsumerDeadLetters(cleanupCtx, now.Add(-defaultFinalDeadLetterRetentionAge), defaultCleanupLegacyLimit)
		})
	})

	runTask("cleanup_message_images", defaultCleanupTaskTimeout, func(taskCtx context.Context) CleanupTaskReport {
		if runner.imageCleanup == nil {
			return CleanupTaskReport{Status: "failed"}
		}
		return runner.imageCleanup(taskCtx, now, runner.batchSize)
	})

	if runner.brokerConfigured {
		runTask("publish_due_announcements", defaultCleanupTaskTimeout, func(taskCtx context.Context) CleanupTaskReport {
			if runner.service == nil {
				return CleanupTaskReport{Status: "failed"}
			}
			result, err := runner.service.PublishDueAnnouncements(taskCtx, now, runner.batchSize, runner.publishScan)
			return announcementCleanupReport(result, err)
		})
	} else if parent.Err() != nil {
		runTask("publish_due_announcements", defaultCleanupTaskTimeout, func(context.Context) CleanupTaskReport {
			return CleanupTaskReport{}
		})
	} else {
		runner.logger.Info(
			"messaging_cleanup_task_skipped",
			append(
				cleanupTaskFields(runID, runner.workerID, "publish_due_announcements", CleanupTaskReport{Status: "skipped"}),
				runtimeField("duration_ms", int64(0)),
				runtimeField("failure_code", "rabbitmq_not_configured"),
			)...,
		)
	}

	runTask("expire_due_announcements", defaultCleanupTaskTimeout, func(taskCtx context.Context) CleanupTaskReport {
		if runner.service == nil {
			return CleanupTaskReport{Status: "failed"}
		}
		result, err := runner.service.ExpireDueAnnouncements(taskCtx, now, runner.batchSize, runner.expireScan)
		return announcementCleanupReport(result, err)
	})

	if parent.Err() != nil && errors.Is(parent.Err(), context.DeadlineExceeded) {
		roundTimedOut = true
		roundStatus = "timed_out"
	}
	runner.logger.Info(
		"messaging_cleanup_finished",
		append(
			cleanupTaskFields(runID, runner.workerID, "messaging-cleanup", CleanupTaskReport{
				Processed: roundResult.Processed,
				Succeeded: roundResult.Succeeded,
				Skipped:   roundResult.Skipped,
				Failed:    roundResult.Failed,
				Status:    roundStatus,
				TimedOut:  roundTimedOut,
			}),
			runtimeField("duration_ms", time.Since(started).Milliseconds()),
		)...,
	)
}

func announcementCleanupReport(result AnnouncementMaintenanceResult, err error) CleanupTaskReport {
	report := CleanupTaskReport{
		Processed: result.Processed,
		Succeeded: result.Succeeded,
		Skipped:   result.Skipped,
		Failed:    result.Failed,
	}
	for _, item := range result.Items {
		if item.Status == "failed" {
			report.Items = append(report.Items, CleanupFailureItem{
				MessageCopyID: item.MessageCopyID,
				Stage:         "transition",
				FailureCode:   item.FailureCode,
			})
		}
	}
	if err != nil {
		report.Status = "failed"
	}
	return report
}

func cleanupTaskFields(runID, workerID, task string, result CleanupTaskReport) []RuntimeLogField {
	return []RuntimeLogField{
		runtimeField("run_id", runID),
		runtimeField("worker_id", workerID),
		runtimeField("task", task),
		runtimeField("status", result.Status),
		runtimeField("processed", result.Processed),
		runtimeField("succeeded", result.Succeeded),
		runtimeField("skipped", result.Skipped),
		runtimeField("failed", result.Failed),
		runtimeField("timed_out", result.TimedOut),
	}
}
