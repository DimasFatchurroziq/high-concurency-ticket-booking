package worker

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"ticket-booking-go/internal/platform/database"
	"ticket-booking-go/internal/platform/database/sqlc"
)

type ExpiredBookingItem struct {
	BookingID        uuid.UUID
	BookingCode      string
	TicketCategoryID uuid.UUID
	Quantity         int32
}

type ExpiredBookingStore interface {
	ExpirePendingBatch(ctx context.Context, limit int32) ([]ExpiredBookingItem, error)
}

type StockRestorer interface {
	RestoreStock(ctx context.Context, categoryID uuid.UUID, quantity int32) error
}

type PostgresExpiredBookingStore struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
}

func NewPostgresExpiredBookingStore(pool *pgxpool.Pool, queries *sqlc.Queries) *PostgresExpiredBookingStore {
	return &PostgresExpiredBookingStore{
		pool:    pool,
		queries: queries,
	}
}

// ExpirePendingBatch locks expired PENDING bookings using FOR UPDATE SKIP LOCKED,
// transitions them to EXPIRED, expires pending payments, and commits atomically.
func (s *PostgresExpiredBookingStore) ExpirePendingBatch(ctx context.Context, limit int32) ([]ExpiredBookingItem, error) {
	var expired []ExpiredBookingItem

	err := database.ExecTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		rows, err := qtx.GetExpiredPendingBookingsForUpdate(ctx, limit)
		if err != nil {
			return fmt.Errorf("failed to query expired pending bookings: %w", err)
		}
		if len(rows) == 0 {
			return nil
		}

		expired = make([]ExpiredBookingItem, 0, len(rows))
		for _, b := range rows {
			if _, err := qtx.UpdateBookingStatus(ctx, sqlc.UpdateBookingStatusParams{
				ID:     b.ID,
				Status: sqlc.BookingStatusEXPIRED,
			}); err != nil {
				return fmt.Errorf("failed to expire booking %s: %w", b.BookingCode, err)
			}

			if err := qtx.ExpirePendingPaymentByBookingID(ctx, b.ID); err != nil {
				return fmt.Errorf("failed to expire pending payment for booking %s: %w", b.BookingCode, err)
			}

			expired = append(expired, ExpiredBookingItem{
				BookingID:        b.ID,
				BookingCode:      b.BookingCode,
				TicketCategoryID: b.TicketCategoryID,
				Quantity:         b.Quantity,
			})
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	return expired, nil
}

type RedisStockRestorer struct {
	client *redis.Client
}

func NewRedisStockRestorer(client *redis.Client) *RedisStockRestorer {
	return &RedisStockRestorer{client: client}
}

func (r *RedisStockRestorer) RestoreStock(ctx context.Context, categoryID uuid.UUID, quantity int32) error {
	stockKey := fmt.Sprintf("stock:category:%s", categoryID.String())
	return r.client.IncrBy(ctx, stockKey, int64(quantity)).Err()
}

type ExpirationSweeper struct {
	store         ExpiredBookingStore
	restorer      StockRestorer
	logger        *zap.Logger
	sweepInterval time.Duration
	batchSize     int32
}

func NewExpirationSweeper(
	store ExpiredBookingStore,
	restorer StockRestorer,
	logger *zap.Logger,
	sweepInterval time.Duration,
	batchSize int32,
) *ExpirationSweeper {
	if sweepInterval <= 0 {
		sweepInterval = 15 * time.Second
	}
	if batchSize <= 0 {
		batchSize = 50
	}
	return &ExpirationSweeper{
		store:         store,
		restorer:      restorer,
		logger:        logger,
		sweepInterval: sweepInterval,
		batchSize:     batchSize,
	}
}

// Run periodically sweeps expired PENDING bookings until ctx is canceled.
func (s *ExpirationSweeper) Run(ctx context.Context) {
	if s.logger != nil {
		s.logger.Info("ExpirationSweeper started",
			zap.Duration("sweep_interval", s.sweepInterval),
			zap.Int32("batch_size", s.batchSize),
		)
	}

	ticker := time.NewTicker(s.sweepInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			if s.logger != nil {
				s.logger.Info("ExpirationSweeper shutting down gracefully")
			}
			return
		case <-ticker.C:
			if _, err := s.SweepOnce(ctx); err != nil && ctx.Err() == nil {
				if s.logger != nil {
					s.logger.Error("ExpirationSweeper iteration failed", zap.Error(err))
				}
			}
		}
	}
}

// SweepOnce expires one batch of PENDING bookings and restores their stock in Redis via INCRBY.
func (s *ExpirationSweeper) SweepOnce(ctx context.Context) (int, error) {
	expiredItems, err := s.store.ExpirePendingBatch(ctx, s.batchSize)
	if err != nil {
		return 0, err
	}
	if len(expiredItems) == 0 {
		return 0, nil
	}

	restoredCount := 0
	for _, item := range expiredItems {
		if err := s.restorer.RestoreStock(ctx, item.TicketCategoryID, item.Quantity); err != nil {
			if s.logger != nil {
				s.logger.Error("Failed to restore Redis stock for expired booking",
					zap.String("booking_code", item.BookingCode),
					zap.String("category_id", item.TicketCategoryID.String()),
					zap.Int32("quantity", item.Quantity),
					zap.Error(err),
				)
			}
			continue
		}

		restoredCount++
		if s.logger != nil {
			s.logger.Info("Expired booking and restored Redis stock",
				zap.String("booking_code", item.BookingCode),
				zap.String("category_id", item.TicketCategoryID.String()),
				zap.Int32("quantity", item.Quantity),
			)
		}
	}

	return restoredCount, nil
}
