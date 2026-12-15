package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"ticket-booking-go/internal/modules/payment/domain"
	"ticket-booking-go/internal/platform/database"
	"ticket-booking-go/internal/platform/database/sqlc"
)

type PaymentRepository struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
}

func NewPaymentRepository(pool *pgxpool.Pool, queries *sqlc.Queries) *PaymentRepository {
	return &PaymentRepository{
		pool:    pool,
		queries: queries,
	}
}

func ToDomainBookingSnapshot(b sqlc.Booking) *domain.BookingSnapshot {
	amount, _ := b.TotalAmount.Float64Value()
	return &domain.BookingSnapshot{
		ID:               b.ID,
		BookingCode:      b.BookingCode,
		IdempotencyKey:   b.IdempotencyKey,
		UserID:           b.UserID,
		TicketCategoryID: b.TicketCategoryID,
		Quantity:         b.Quantity,
		TotalAmount:      amount.Float64,
		Status:           domain.BookingStatus(b.Status),
		ExpiresAt:        b.ExpiresAt.Time,
		CreatedAt:        b.CreatedAt.Time,
		UpdatedAt:        b.UpdatedAt.Time,
	}
}

func ToDomainPaymentSnapshot(p sqlc.Payment) *domain.PaymentSnapshot {
	amount, _ := p.Amount.Float64Value()

	var txnID, payMethod, payURL *string
	if p.TransactionID.Valid {
		txnID = &p.TransactionID.String
	}
	if p.PaymentMethod.Valid {
		payMethod = &p.PaymentMethod.String
	}
	if p.PaymentUrl.Valid {
		payURL = &p.PaymentUrl.String
	}

	var paidAt *time.Time
	if p.PaidAt.Valid {
		t := p.PaidAt.Time
		paidAt = &t
	}

	return &domain.PaymentSnapshot{
		ID:             p.ID,
		BookingID:      p.BookingID,
		PaymentGateway: p.PaymentGateway,
		TransactionID:  txnID,
		PaymentMethod:  payMethod,
		PaymentURL:     payURL,
		Amount:         amount.Float64,
		Status:         domain.PaymentStatus(p.Status),
		RawPayload:     p.RawPayload,
		PaidAt:         paidAt,
		CreatedAt:      p.CreatedAt.Time,
		UpdatedAt:      p.UpdatedAt.Time,
	}
}

func ToDomainOutboxEvent(o sqlc.OutboxEvent) *domain.OutboxEvent {
	var processedAt *time.Time
	if o.ProcessedAt.Valid {
		t := o.ProcessedAt.Time
		processedAt = &t
	}

	return &domain.OutboxEvent{
		ID:            o.ID,
		AggregateType: o.AggregateType,
		AggregateID:   o.AggregateID,
		EventType:     o.EventType,
		Payload:       o.Payload,
		ProcessedAt:   processedAt,
		CreatedAt:     o.CreatedAt.Time,
	}
}

func ToDomainRefundRequest(r sqlc.RefundRequest) *domain.RefundRequest {
	amount, _ := r.Amount.Float64Value()

	var paymentID *uuid.UUID
	if r.PaymentID.Valid {
		id := uuid.UUID(r.PaymentID.Bytes)
		paymentID = &id
	}

	return &domain.RefundRequest{
		ID:        r.ID,
		BookingID: r.BookingID,
		PaymentID: paymentID,
		Amount:    amount.Float64,
		Reason:    r.Reason,
		Status:    domain.RefundStatus(r.Status),
		CreatedAt: r.CreatedAt.Time,
	}
}

func (r *PaymentRepository) ExecWebhookTx(
	ctx context.Context,
	bookingCode string,
	fn func(ctx context.Context, txStore domain.PaymentTxStore, booking *domain.BookingSnapshot, payment *domain.PaymentSnapshot) error,
) error {
	return database.ExecTx(ctx, r.pool, func(tx pgx.Tx) error {
		qtx := r.queries.WithTx(tx)

		b, err := qtx.GetBookingByCodeForUpdate(ctx, bookingCode)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.ErrBookingNotFound
			}
			return fmt.Errorf("failed to lock booking: %w", err)
		}

		p, err := qtx.GetPaymentByBookingIDForUpdate(ctx, b.ID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.ErrPaymentNotFound
			}
			return fmt.Errorf("failed to lock payment: %w", err)
		}

		store := &sqlcPaymentTxStore{qtx: qtx}
		return fn(ctx, store, ToDomainBookingSnapshot(b), ToDomainPaymentSnapshot(p))
	})
}

type sqlcPaymentTxStore struct {
	qtx *sqlc.Queries
}

func (s *sqlcPaymentTxStore) UpdateBookingStatus(
	ctx context.Context,
	bookingID uuid.UUID,
	status domain.BookingStatus,
) (*domain.BookingSnapshot, error) {
	b, err := s.qtx.UpdateBookingStatus(ctx, sqlc.UpdateBookingStatusParams{
		ID:     bookingID,
		Status: sqlc.BookingStatus(status),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to update booking status: %w", err)
	}
	return ToDomainBookingSnapshot(b), nil
}

func (s *sqlcPaymentTxStore) UpdatePaymentOnWebhook(
	ctx context.Context,
	params domain.UpdatePaymentWebhookParams,
) (*domain.PaymentSnapshot, error) {
	var paidAt pgtype.Timestamptz
	if params.PaidAt != nil {
		paidAt = pgtype.Timestamptz{Time: *params.PaidAt, Valid: true}
	}

	p, err := s.qtx.UpdatePaymentOnWebhook(ctx, sqlc.UpdatePaymentOnWebhookParams{
		ID:            params.PaymentID,
		Status:        sqlc.PaymentStatus(params.Status),
		RawPayload:    params.RawPayload,
		PaidAt:        paidAt,
		PaymentMethod: params.PaymentMethod,
		TransactionID: params.TransactionID,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to update payment: %w", err)
	}
	return ToDomainPaymentSnapshot(p), nil
}

func (s *sqlcPaymentTxStore) DecrementTicketCategoryAvailableQuantity(
	ctx context.Context,
	categoryID uuid.UUID,
	qty int32,
) error {
	_, err := s.qtx.DecrementTicketCategoryAvailableQuantity(ctx, sqlc.DecrementTicketCategoryAvailableQuantityParams{
		ID:                categoryID,
		AvailableQuantity: qty,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrInsufficientCategoryStock
		}
		return fmt.Errorf("failed to decrement ticket category available quantity: %w", err)
	}
	return nil
}

func (s *sqlcPaymentTxStore) CreateOutboxEvent(
	ctx context.Context,
	aggregateType, aggregateID, eventType string,
	payload []byte,
) (*domain.OutboxEvent, error) {
	o, err := s.qtx.CreateOutboxEvent(ctx, sqlc.CreateOutboxEventParams{
		AggregateType: aggregateType,
		AggregateID:   aggregateID,
		EventType:     eventType,
		Payload:       payload,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to insert outbox event: %w", err)
	}
	return ToDomainOutboxEvent(o), nil
}

func (s *sqlcPaymentTxStore) CreateRefundRequest(
	ctx context.Context,
	bookingID uuid.UUID,
	paymentID uuid.UUID,
	amount float64,
	reason string,
) (*domain.RefundRequest, error) {
	var amtNumeric pgtype.Numeric
	if err := amtNumeric.Scan(fmt.Sprintf("%.2f", amount)); err != nil {
		return nil, fmt.Errorf("failed to encode refund amount: %w", err)
	}

	r, err := s.qtx.CreateRefundRequest(ctx, sqlc.CreateRefundRequestParams{
		BookingID: bookingID,
		PaymentID: pgtype.UUID{Bytes: paymentID, Valid: true},
		Amount:    amtNumeric,
		Reason:    reason,
		Status:    sqlc.RefundStatusPENDING,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create refund request: %w", err)
	}
	return ToDomainRefundRequest(r), nil
}
