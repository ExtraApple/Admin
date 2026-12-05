package application

import "context"

// RuntimeLogField is a provider-neutral, allowlisted runtime-log dimension.
// It intentionally has no error field: raw infrastructure errors must not
// cross the Messaging runtime logging contract.
type RuntimeLogField struct {
	Key   string
	Value any
}

type RuntimeLogger interface {
	Info(string, ...RuntimeLogField)
	Warn(string, ...RuntimeLogField)
}

func runtimeField(key string, value any) RuntimeLogField {
	return RuntimeLogField{Key: key, Value: value}
}

type discardRuntimeLogger struct{}

func (discardRuntimeLogger) Info(string, ...RuntimeLogField) {}
func (discardRuntimeLogger) Warn(string, ...RuntimeLogField) {}

// NewAllowlistedRuntimeLogger enforces the controlled Messaging runtime-log
// field allowlist before delegating to a provider-specific sink.
func NewAllowlistedRuntimeLogger(sink RuntimeLogger) RuntimeLogger {
	if sink == nil {
		return discardRuntimeLogger{}
	}
	return allowlistedRuntimeLogger{sink: sink}
}

type allowlistedRuntimeLogger struct {
	sink RuntimeLogger
}

func (logger allowlistedRuntimeLogger) Info(message string, fields ...RuntimeLogField) {
	logger.sink.Info(message, filterAllowedRuntimeLogFields(fields)...)
}

func (logger allowlistedRuntimeLogger) Warn(message string, fields ...RuntimeLogField) {
	logger.sink.Warn(message, filterAllowedRuntimeLogFields(fields)...)
}

func filterAllowedRuntimeLogFields(fields []RuntimeLogField) []RuntimeLogField {
	filtered := make([]RuntimeLogField, 0, len(fields))
	for _, field := range fields {
		if RuntimeLogKeyAllowed(field.Key) {
			filtered = append(filtered, field)
		}
	}
	return filtered
}

// RuntimeLogKeyAllowed reports whether a runtime log field belongs to the
// controlled Messaging operational logging allowlist.
func RuntimeLogKeyAllowed(key string) bool {
	switch key {
	case "consumer", "event_id", "failure_code", "stage", "retry_attempt", "worker_id", "outbox_id", "dead_lettered", "state", "audience_observed_count", "projection_id", "replay_cycle", "result", "pending_count", "oldest_pending_age", "run_id", "task", "status", "processed", "succeeded", "skipped", "failed", "duration_ms", "timed_out", "file_id", "cleanup_job_id", "message_copy_id", "batch_size", "run_at":
		return true
	default:
		return false
	}
}

// NewLoggingMetrics emits best-effort operational DLQ pending observations
// through the controlled Messaging RuntimeLogger.
func NewLoggingMetrics(logger RuntimeLogger) MessagingMetrics {
	if logger == nil {
		logger = discardRuntimeLogger{}
	}
	return loggingMetrics{logger: logger}
}

type loggingMetrics struct {
	logger RuntimeLogger
}

func (metrics loggingMetrics) RecordConsumerDLQPending(_ context.Context, observation ConsumerDLQPendingObservation) {
	metrics.logger.Warn(
		"messaging_consumer_dlq_pending",
		runtimeField("consumer", observation.ConsumerName),
		runtimeField("failure_code", observation.FailureCode),
		runtimeField("pending_count", observation.PendingCount),
		runtimeField("oldest_pending_age", observation.OldestPendingAge),
	)
}
