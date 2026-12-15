package worker

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	"ticket-booking-go/internal/platform/broker"
	"ticket-booking-go/internal/platform/database"
	"ticket-booking-go/internal/platform/database/sqlc"
)

type OutboxMessage struct {
	ID            uuid.UUID
	AggregateType string
	AggregateID   string
	EventType     string
	Payload       []byte
}

type OutboxStore interface {
	ProcessPendingBatch(
		ctx context.Context,
		limit int32,
		fn func(ctx context.Context, events []OutboxMessage) ([]uuid.UUID, error),
	) error
}

type PostgresOutboxStore struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
}

func NewPostgresOutboxStore(pool *pgxpool.Pool, queries *sqlc.Queries) *PostgresOutboxStore {
	return &PostgresOutboxStore{
		pool:    pool,
		queries: queries,
	}
}

func (s *PostgresOutboxStore) ProcessPendingBatch(
	ctx context.Context,
	limit int32,
	fn func(ctx context.Context, events []OutboxMessage) ([]uuid.UUID, error),
) error {
	return database.ExecTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		rows, err := qtx.GetUnprocessedOutboxEvents(ctx, limit)
		if err != nil {
			return fmt.Errorf("failed to fetch unprocessed outbox events: %w", err)
		}
		if len(rows) == 0 {
			return nil
		}

		events := make([]OutboxMessage, len(rows))
		for i, r := range rows {
			events[i] = OutboxMessage{
				ID:            r.ID,
				AggregateType: r.AggregateType,
				AggregateID:   r.AggregateID,
				EventType:     r.EventType,
				Payload:       r.Payload,
			}
		}

		processedIDs, fnErr := fn(ctx, events)
		for _, id := range processedIDs {
			if _, err := qtx.MarkOutboxEventProcessed(ctx, id); err != nil {
				return fmt.Errorf("failed to mark outbox event %s processed: %w", id, err)
			}
		}

		return fnErr
	})
}

type OutboxRelay struct {
	store        OutboxStore
	publisher    broker.Publisher
	logger       *zap.Logger
	pollInterval time.Duration
	batchSize    int32
}

func NewOutboxRelay(
	store OutboxStore,
	publisher broker.Publisher,
	logger *zap.Logger,
	pollInterval time.Duration,
	batchSize int32,
) *OutboxRelay {
	if pollInterval <= 0 {
		pollInterval = 1 * time.Second
	}
	if batchSize <= 0 {
		batchSize = 50
	}
	return &OutboxRelay{
		store:        store,
		publisher:    publisher,
		logger:       logger,
		pollInterval: pollInterval,
		batchSize:    batchSize,
	}
}

// Run starts the polling loop until ctx is canceled.
func (r *OutboxRelay) Run(ctx context.Context) {
	if r.logger != nil {
		r.logger.Info("OutboxRelay started",
			zap.Duration("poll_interval", r.pollInterval),
			zap.Int32("batch_size", r.batchSize),
		)
	}

	ticker := time.NewTicker(r.pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			if r.logger != nil {
				r.logger.Info("OutboxRelay shutting down gracefully")
			}
			return
		case <-ticker.C:
			if err := r.ProcessOnce(ctx); err != nil && ctx.Err() == nil {
				if r.logger != nil {
					r.logger.Error("OutboxRelay poll iteration failed", zap.Error(err))
				}
			}
		}
	}
}

// ProcessOnce polls one batch of unprocessed outbox events and publishes them to RabbitMQ.
func (r *OutboxRelay) ProcessOnce(ctx context.Context) error {
	return r.store.ProcessPendingBatch(ctx, r.batchSize, func(batchCtx context.Context, events []OutboxMessage) ([]uuid.UUID, error) {
		var processedIDs []uuid.UUID
		for _, ev := range events {
			if err := r.publisher.Publish(batchCtx, ev.EventType, ev.Payload); err != nil {
				return processedIDs, fmt.Errorf("failed to publish outbox event %s (%s): %w", ev.ID, ev.EventType, err)
			}
			processedIDs = append(processedIDs, ev.ID)
			if r.logger != nil {
				r.logger.Info("Outbox event published",
					zap.String("event_id", ev.ID.String()),
					zap.String("event_type", ev.EventType),
					zap.String("aggregate_id", ev.AggregateID),
				)
			}
		}
		return processedIDs, nil
	})
}
