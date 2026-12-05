package application

import (
	"context"
	"time"
)

const defaultRuntimeLoopInterval = time.Second

// DefaultRetryDelays normalizes the five-stage Messaging RabbitMQ retry schedule.
func DefaultRetryDelays(seconds []int) []time.Duration {
	if len(seconds) != 5 {
		seconds = []int{1, 2, 4, 8, 16}
	}
	delays := make([]time.Duration, len(seconds))
	for index, second := range seconds {
		delays[index] = time.Duration(second) * time.Second
	}
	return delays
}

// DefaultDLQRetention normalizes the Messaging Consumer DLQ queue retention in days.
func DefaultDLQRetention(days int) time.Duration {
	if days < 1 {
		days = 7
	}
	return time.Duration(days) * 24 * time.Hour
}

// RunOutboxLoop continuously drains pending Outbox records while reporting
// RabbitMQ publish health transitions through BrokerState.
func RunOutboxLoop(ctx context.Context, worker *OutboxWorker, logger RuntimeLogger, broker *BrokerState) {
	if logger == nil {
		logger = discardRuntimeLogger{}
	}
	for {
		if _, err := worker.RunOnce(ctx, 100); err != nil && ctx.Err() == nil {
			broker.MarkUnavailable("rabbitmq_publish_failed")
			logger.Warn("messaging_outbox_run_deferred", runtimeField("stage", "run"), runtimeField("failure_code", "rabbitmq_publish_failed"))
		} else if err == nil {
			broker.MarkHealthy()
		}
		if !waitRuntimeInterval(ctx, defaultRuntimeLoopInterval) {
			return
		}
	}
}

// RunConsumerLoop keeps a competing consumer active and reflects broker
// availability transitions through BrokerState.
func RunConsumerLoop(ctx context.Context, run func(context.Context) error, logger RuntimeLogger, broker *BrokerState) {
	if logger == nil {
		logger = discardRuntimeLogger{}
	}
	for {
		if err := run(ctx); err != nil && ctx.Err() == nil {
			broker.MarkUnavailable("consumer_unavailable")
			logger.Warn("messaging_consumer_run_deferred", runtimeField("stage", "run"), runtimeField("failure_code", "consumer_unavailable"))
		} else if err == nil {
			broker.MarkHealthy()
		}
		if !waitRuntimeInterval(ctx, defaultRuntimeLoopInterval) {
			return
		}
	}
}

// RunDeadLetterConsumerLoop keeps a DLQ recorder attempt consumer running with
// bounded retry backoff and controlled warning logs.
func RunDeadLetterConsumerLoop(ctx context.Context, run func(context.Context) error, logger RuntimeLogger) {
	if logger == nil {
		logger = discardRuntimeLogger{}
	}
	for {
		if err := run(ctx); err != nil && ctx.Err() == nil {
			logger.Warn("messaging_dlq_recorder_run_deferred", runtimeField("stage", "run"), runtimeField("failure_code", "consumer_dlq_recorder_unavailable"))
		}
		if !waitRuntimeInterval(ctx, defaultRuntimeLoopInterval) {
			return
		}
	}
}

// RunRefreshSubscriberLoop keeps the Redis refresh pub/sub bridge active with
// controlled warning logs on temporary disconnects.
func RunRefreshSubscriberLoop(ctx context.Context, run func(context.Context) error, logger RuntimeLogger) {
	if logger == nil {
		logger = discardRuntimeLogger{}
	}
	for {
		if err := run(ctx); err != nil && ctx.Err() == nil {
			logger.Warn("messaging_refresh_subscription_deferred", runtimeField("stage", "run"), runtimeField("failure_code", "refresh_subscription_unavailable"))
		}
		if !waitRuntimeInterval(ctx, defaultRuntimeLoopInterval) {
			return
		}
	}
}

func waitRuntimeInterval(ctx context.Context, interval time.Duration) bool {
	timer := time.NewTimer(interval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
