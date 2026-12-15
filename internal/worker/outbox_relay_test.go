package worker_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/zap/zaptest"

	"ticket-booking-go/internal/worker"
)

type mockOutboxStore struct {
	events    []worker.OutboxMessage
	processed map[uuid.UUID]bool
}

func (s *mockOutboxStore) ProcessPendingBatch(
	ctx context.Context,
	limit int32,
	fn func(ctx context.Context, events []worker.OutboxMessage) ([]uuid.UUID, error),
) error {
	var pending []worker.OutboxMessage
	for _, ev := range s.events {
		if !s.processed[ev.ID] {
			pending = append(pending, ev)
			if int32(len(pending)) >= limit {
				break
			}
		}
	}
	if len(pending) == 0 {
		return nil
	}

	processedIDs, err := fn(ctx, pending)
	for _, id := range processedIDs {
		s.processed[id] = true
	}
	return err
}

type publishedMsg struct {
	routingKey string
	body       []byte
}

type mockPublisher struct {
	published []publishedMsg
	failAtIdx int
}

func (p *mockPublisher) Publish(ctx context.Context, routingKey string, body []byte) error {
	if p.failAtIdx > 0 && len(p.published)+1 == p.failAtIdx {
		return errors.New("rabbitmq channel unavailable")
	}
	p.published = append(p.published, publishedMsg{routingKey: routingKey, body: body})
	return nil
}

func TestOutboxRelay_ProcessOnce_Success(t *testing.T) {
	ev1 := worker.OutboxMessage{
		ID:            uuid.New(),
		AggregateType: "booking",
		AggregateID:   uuid.NewString(),
		EventType:     "OrderPaid",
		Payload:       []byte(`{"booking_code":"BK-1"}`),
	}
	ev2 := worker.OutboxMessage{
		ID:            uuid.New(),
		AggregateType: "booking",
		AggregateID:   uuid.NewString(),
		EventType:     "OrderPaid",
		Payload:       []byte(`{"booking_code":"BK-2"}`),
	}

	store := &mockOutboxStore{
		events:    []worker.OutboxMessage{ev1, ev2},
		processed: make(map[uuid.UUID]bool),
	}
	pub := &mockPublisher{}
	relay := worker.NewOutboxRelay(store, pub, zaptest.NewLogger(t), 0, 10)

	if err := relay.ProcessOnce(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(pub.published) != 2 {
		t.Fatalf("expected 2 published messages, got %d", len(pub.published))
	}
	if !store.processed[ev1.ID] || !store.processed[ev2.ID] {
		t.Error("expected both outbox events to be marked processed")
	}
}

func TestOutboxRelay_ProcessOnce_PartialFailurePreservesUnpublished(t *testing.T) {
	ev1 := worker.OutboxMessage{ID: uuid.New(), EventType: "OrderPaid", Payload: []byte(`{}`)}
	ev2 := worker.OutboxMessage{ID: uuid.New(), EventType: "OrderPaid", Payload: []byte(`{}`)}

	store := &mockOutboxStore{
		events:    []worker.OutboxMessage{ev1, ev2},
		processed: make(map[uuid.UUID]bool),
	}
	pub := &mockPublisher{failAtIdx: 2}
	relay := worker.NewOutboxRelay(store, pub, zaptest.NewLogger(t), 0, 10)

	err := relay.ProcessOnce(context.Background())
	if err == nil {
		t.Fatal("expected error on second publish, got nil")
	}

	if !store.processed[ev1.ID] {
		t.Error("expected first published event to be marked processed")
	}
	if store.processed[ev2.ID] {
		t.Error("expected failed second event to remain unprocessed for retry")
	}
}
