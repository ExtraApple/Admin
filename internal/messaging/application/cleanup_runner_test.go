package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"admin/internal/messaging/application"
)

type cleanupStoreSpy struct {
	audienceCutoff   time.Time
	audienceLimit    int
	audienceRemoved  int64
	audienceErr      error
	deadLetterCutoff time.Time
	deadLetterLimit  int
	deadLetterCount  int64
	deadLetterErr    error
}

func (spy *cleanupStoreSpy) CleanupAudienceDeliveries(_ context.Context, cutoff time.Time, limit int) (int64, error) {
	spy.audienceCutoff = cutoff
	spy.audienceLimit = limit
	return spy.audienceRemoved, spy.audienceErr
}

func (spy *cleanupStoreSpy) CleanupFinalConsumerDeadLetters(_ context.Context, cutoff time.Time, limit int) (int64, error) {
	spy.deadLetterCutoff = cutoff
	spy.deadLetterLimit = limit
	return spy.deadLetterCount, spy.deadLetterErr
}

func TestCleanupRunnerRunsLegacyLimitsAndSkipsPublishWhenBrokerUnconfigured(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	store := &cleanupStoreSpy{audienceRemoved: 12, deadLetterCount: 5}
	sink := &runtimeLogSinkSpy{}
	imageCalls := 0
	runner := application.NewCleanupRunner(application.CleanupRunnerConfig{
		Store:            store,
		Logger:           application.NewAllowlistedRuntimeLogger(sink),
		WorkerID:         "worker-cleanup-test",
		BatchSize:        20,
		BrokerConfigured: false,
		Clock:            application.ClockFunc(func() time.Time { return now }),
		ImageCleanup: func(_ context.Context, runAt time.Time, batch int) application.CleanupTaskReport {
			imageCalls++
			if !runAt.Equal(now) || batch != 20 {
				t.Fatalf("image task args runAt=%v batch=%d", runAt, batch)
			}
			return application.CleanupTaskReport{
				Processed: 2,
				Succeeded: 1,
				Failed:    1,
				Items: []application.CleanupFailureItem{{
					FileID:       88,
					CleanupJobID: 99,
					RetryAttempt: 24,
					Stage:        "dead",
					FailureCode:  "message_image_cleanup_retry_exhausted",
				}},
			}
		},
	})

	runner.RunRound(context.Background())

	if store.audienceLimit != 500 || !store.audienceCutoff.Equal(now) {
		t.Fatalf("audience cleanup cutoff=%v limit=%d", store.audienceCutoff, store.audienceLimit)
	}
	if store.deadLetterLimit != 500 || !store.deadLetterCutoff.Equal(now.Add(-30*24*time.Hour)) {
		t.Fatalf("dead letter cleanup cutoff=%v limit=%d", store.deadLetterCutoff, store.deadLetterLimit)
	}
	if imageCalls != 1 {
		t.Fatalf("imageCleanup calls = %d, want 1", imageCalls)
	}

	var sawStart, sawSkip, sawItemFailed, sawDeadLettered, sawFinish bool
	var runID string
	for _, entry := range sink.entries {
		switch entry.message {
		case "messaging_cleanup_started":
			sawStart = true
			runID, _ = entry.fields["run_id"].(string)
		case "messaging_cleanup_task_skipped":
			if entry.fields["task"] == "publish_due_announcements" && entry.fields["failure_code"] == "rabbitmq_not_configured" {
				sawSkip = true
			}
		case "messaging_cleanup_item_failed":
			if entry.fields["file_id"] == uint(88) && entry.fields["cleanup_job_id"] == uint(99) && entry.fields["retry_attempt"] == uint(24) {
				sawItemFailed = true
			}
		case "messaging_cleanup_dead_lettered":
			if entry.fields["stage"] == "dead" && entry.fields["failure_code"] == "message_image_cleanup_retry_exhausted" {
				sawDeadLettered = true
			}
		case "messaging_cleanup_finished":
			sawFinish = true
			if entry.fields["run_id"] != runID || entry.fields["status"] != "failed" {
				t.Fatalf("unexpected finish log: %#v", entry)
			}
		}
	}
	if !sawStart || !sawSkip || !sawItemFailed || !sawDeadLettered || !sawFinish {
		t.Fatalf("missing expected cleanup events: start=%v skip=%v itemFailed=%v dead=%v finish=%v", sawStart, sawSkip, sawItemFailed, sawDeadLettered, sawFinish)
	}
}

func TestCleanupRunnerSkipsRemainingTasksAfterParentCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sink := &runtimeLogSinkSpy{}
	runner := application.NewCleanupRunner(application.CleanupRunnerConfig{
		Store:            &cleanupStoreSpy{},
		Logger:           sink,
		WorkerID:         "worker-cancel",
		BatchSize:        1,
		BrokerConfigured: true,
		ImageCleanup: func(context.Context, time.Time, int) application.CleanupTaskReport {
			cancel()
			return application.CleanupTaskReport{Status: "failed"}
		},
	})

	runner.RunRound(ctx)

	var started, skipped []string
	for _, entry := range sink.entries {
		task, _ := entry.fields["task"].(string)
		switch entry.message {
		case "messaging_cleanup_task_started":
			started = append(started, task)
		case "messaging_cleanup_task_skipped":
			skipped = append(skipped, task)
		}
	}
	if len(started) != 3 || started[0] != "cleanup_audience_deliveries" || started[1] != "cleanup_consumer_dead_letters" || started[2] != "cleanup_message_images" {
		t.Fatalf("started = %v", started)
	}
	if len(skipped) != 2 || skipped[0] != "publish_due_announcements" || skipped[1] != "expire_due_announcements" {
		t.Fatalf("skipped = %v", skipped)
	}
}

func TestCleanupRunnerRecordsZeroProcessedOnStoreFailure(t *testing.T) {
	sink := &runtimeLogSinkSpy{}
	runner := application.NewCleanupRunner(application.CleanupRunnerConfig{
		Store:            &cleanupStoreSpy{audienceRemoved: 9, audienceErr: errors.New("db down"), deadLetterCount: 4, deadLetterErr: errors.New("db down")},
		Logger:           sink,
		WorkerID:         "worker-err",
		BatchSize:        10,
		BrokerConfigured: false,
	})
	runner.RunRound(context.Background())

	for _, entry := range sink.entries {
		if entry.message == "messaging_cleanup_task_finished" && (entry.fields["task"] == "cleanup_audience_deliveries" || entry.fields["task"] == "cleanup_consumer_dead_letters") {
			if entry.fields["status"] != "failed" || entry.fields["processed"] != 0 {
				t.Fatalf("legacy failure must report zero processed: %#v", entry)
			}
		}
	}
}

func TestDefaultRetryAndRetentionPolicies(t *testing.T) {
	delays := application.DefaultRetryDelays(nil)
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}
	if len(delays) != len(want) {
		t.Fatalf("delays = %v", delays)
	}
	for i := range want {
		if delays[i] != want[i] {
			t.Fatalf("delays[%d] = %v, want %v", i, delays[i], want[i])
		}
	}
	if got := application.DefaultDLQRetention(0); got != 7*24*time.Hour {
		t.Fatalf("DefaultDLQRetention(0) = %v, want 168h", got)
	}
	if got := application.DefaultDLQRetention(14); got != 14*24*time.Hour {
		t.Fatalf("DefaultDLQRetention(14) = %v, want 336h", got)
	}
}
