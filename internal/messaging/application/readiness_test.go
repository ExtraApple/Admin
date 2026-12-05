package application_test

import (
	"context"
	"errors"
	"testing"

	"admin/internal/messaging/application"
	"admin/internal/messaging/domain"
)

type readinessOutboxStoreFake struct {
	pending int64
	err     error
}

func (store readinessOutboxStoreFake) ListOutboxes(context.Context, application.OutboxListQuery) ([]domain.MessageOutbox, int64, error) {
	return nil, store.pending, store.err
}

func TestReadinessServiceReportsBrokerHealthAndOutboxPending(t *testing.T) {
	broker := application.NewBrokerState()
	broker.MarkUnavailable("rabbitmq_unavailable")
	readiness := application.NewReadinessService(true, broker, readinessOutboxStoreFake{pending: 3})

	degraded := readiness.Snapshot(context.Background())
	if degraded.Status != "degraded" || degraded.RabbitMQStatus != "degraded" || degraded.OutboxPending != 3 || degraded.LastErrorCode != "rabbitmq_unavailable" {
		t.Fatalf("degraded snapshot = %#v", degraded)
	}

	broker.MarkHealthy()
	ready := readiness.Snapshot(context.Background())
	if ready.Status != "ready" || ready.RabbitMQStatus != "ready" || ready.OutboxPending != 3 || ready.LastErrorCode != "" {
		t.Fatalf("ready snapshot = %#v", ready)
	}
}

func TestReadinessServiceTreatsDisabledBrokerAsReadyWithoutQueryLeak(t *testing.T) {
	readiness := application.NewReadinessService(false, nil, readinessOutboxStoreFake{err: errors.New("database credentials")})
	snapshot := readiness.Snapshot(context.Background())
	if snapshot.Status != "ready" || snapshot.RabbitMQStatus != "disabled" || snapshot.OutboxPending != 0 || snapshot.LastErrorCode != "" {
		t.Fatalf("disabled snapshot = %#v", snapshot)
	}
}
