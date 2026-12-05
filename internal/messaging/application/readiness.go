package application

import (
	"context"
	"sync"

	"admin/internal/messaging/domain"
)

// BrokerState tracks the runtime availability of the Messaging RabbitMQ broker
// for controlled readiness reporting without exposing infrastructure details.
type BrokerState struct {
	mu            sync.RWMutex
	healthy       bool
	lastErrorCode string
}

func NewBrokerState() *BrokerState {
	return &BrokerState{}
}

func (state *BrokerState) Healthy() bool {
	if state == nil {
		return false
	}
	state.mu.RLock()
	defer state.mu.RUnlock()
	return state.healthy
}

func (state *BrokerState) LastErrorCode() string {
	if state == nil {
		return ""
	}
	state.mu.RLock()
	defer state.mu.RUnlock()
	return state.lastErrorCode
}

func (state *BrokerState) MarkHealthy() {
	if state == nil {
		return
	}
	state.mu.Lock()
	state.healthy = true
	state.lastErrorCode = ""
	state.mu.Unlock()
}

func (state *BrokerState) MarkUnavailable(code string) {
	if state == nil {
		return
	}
	state.mu.Lock()
	state.healthy = false
	state.lastErrorCode = code
	state.mu.Unlock()
}

type BrokerReadiness interface {
	Healthy() bool
	LastErrorCode() string
}

type OutboxPendingCounter interface {
	ListOutboxes(context.Context, OutboxListQuery) ([]domain.MessageOutbox, int64, error)
}

type ReadinessSnapshot struct {
	Status         string
	RabbitMQStatus string
	OutboxPending  int64
	LastErrorCode  string
}

type ReadinessService struct {
	configured bool
	broker     BrokerReadiness
	outboxes   OutboxPendingCounter
}

func NewReadinessService(configured bool, broker BrokerReadiness, outboxes OutboxPendingCounter) *ReadinessService {
	return &ReadinessService{configured: configured, broker: broker, outboxes: outboxes}
}

func (readiness *ReadinessService) Snapshot(ctx context.Context) ReadinessSnapshot {
	snapshot := ReadinessSnapshot{Status: "ready", RabbitMQStatus: "disabled"}
	if readiness == nil || !readiness.configured {
		return snapshot
	}
	snapshot.Status = "degraded"
	snapshot.RabbitMQStatus = "degraded"
	if readiness.broker != nil && readiness.broker.Healthy() {
		snapshot.Status = "ready"
		snapshot.RabbitMQStatus = "ready"
	}
	if readiness.broker != nil {
		snapshot.LastErrorCode = readiness.broker.LastErrorCode()
	}
	if readiness.outboxes != nil {
		_, pending, err := readiness.outboxes.ListOutboxes(ctx, OutboxListQuery{
			Statuses: []domain.OutboxStatus{domain.OutboxStatusPending, domain.OutboxStatusPublishing},
		})
		if err == nil {
			snapshot.OutboxPending = pending
		}
	}
	return snapshot
}
