package repository

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"ticket-booking-go/internal/modules/booking/domain"
	"ticket-booking-go/internal/platform/cache/lua"
	"ticket-booking-go/internal/platform/database"
	"ticket-booking-go/internal/platform/database/sqlc"
)

type BookingRepository struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
	redis   *redis.Client
}

func NewBookingRepository(pool *pgxpool.Pool, queries *sqlc.Queries, redisClient *redis.Client) *BookingRepository {
	return &BookingRepository{
		pool:    pool,
		queries: queries,
		redis:   redisClient,
	}
}

func ToDomainBooking(b sqlc.Booking) *domain.Booking {
	amount, _ := b.TotalAmount.Float64Value()
	return &domain.Booking{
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

func ToDomainPayment(p sqlc.Payment) *domain.Payment {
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

	return &domain.Payment{
		ID:             p.ID,
		BookingID:      p.BookingID,
		PaymentGateway: p.PaymentGateway,
		TransactionID:  txnID,
		PaymentMethod:  payMethod,
		PaymentUrl:     payURL,
		Amount:         amount.Float64,
		Status:         domain.PaymentStatus(p.Status),
		PaidAt:         paidAt,
		CreatedAt:      p.CreatedAt.Time,
		UpdatedAt:      p.UpdatedAt.Time,
	}
}

func (r *BookingRepository) DecrementStockLua(ctx context.Context, categoryID uuid.UUID, quantity int32) (int64, error) {
	stockKey := fmt.Sprintf("stock:category:%s", categoryID.String())
	res, err := r.redis.Eval(ctx, lua.StockDecrementScript, []string{stockKey}, quantity).Result()
	if err != nil {
		return 0, fmt.Errorf("failed to execute stock decrement lua script: %w", err)
	}

	resInt, ok := res.(int64)
	if !ok {
		return 0, fmt.Errorf("unexpected lua result type: %T", res)
	}

	return resInt, nil
}

func (r *BookingRepository) RollbackStock(ctx context.Context, categoryID uuid.UUID, quantity int32) error {
	stockKey := fmt.Sprintf("stock:category:%s", categoryID.String())
	return r.redis.IncrBy(ctx, stockKey, int64(quantity)).Err()
}

func (r *BookingRepository) GetStock(ctx context.Context, categoryID uuid.UUID) (int64, error) {
	stockKey := fmt.Sprintf("stock:category:%s", categoryID.String())
	val, err := r.redis.Get(ctx, stockKey).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return -1, nil
		}
		return 0, err
	}
	return strconv.ParseInt(val, 10, 64)
}

func (r *BookingRepository) CreateBookingWithPayment(
	ctx context.Context,
	booking *domain.Booking,
	payment *domain.Payment,
) (*domain.Booking, *domain.Payment, error) {
	var createdBooking *domain.Booking
	var createdPayment *domain.Payment

	err := database.ExecTx(ctx, r.pool, func(tx pgx.Tx) error {
		qtx := r.queries.WithTx(tx)

		var totalAmtNumeric pgtype.Numeric
		_ = totalAmtNumeric.Scan(fmt.Sprintf("%.2f", booking.TotalAmount))

		b, err := qtx.CreateBooking(ctx, sqlc.CreateBookingParams{
			BookingCode:      booking.BookingCode,
			IdempotencyKey:   booking.IdempotencyKey,
			UserID:           booking.UserID,
			TicketCategoryID: booking.TicketCategoryID,
			Quantity:         booking.Quantity,
			TotalAmount:      totalAmtNumeric,
			Status:           sqlc.BookingStatus(booking.Status),
			ExpiresAt:        pgtype.Timestamptz{Time: booking.ExpiresAt, Valid: true},
		})
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return domain.ErrDuplicateIdempotency
			}
			return fmt.Errorf("failed to insert booking: %w", err)
		}
		createdBooking = ToDomainBooking(b)

		var payAmtNumeric pgtype.Numeric
		_ = payAmtNumeric.Scan(fmt.Sprintf("%.2f", payment.Amount))

		var txnIDText, payMethodText, payURLText pgtype.Text
		if payment.TransactionID != nil {
			txnIDText = pgtype.Text{String: *payment.TransactionID, Valid: true}
		}
		if payment.PaymentMethod != nil {
			payMethodText = pgtype.Text{String: *payment.PaymentMethod, Valid: true}
		}
		if payment.PaymentUrl != nil {
			payURLText = pgtype.Text{String: *payment.PaymentUrl, Valid: true}
		}

		p, err := qtx.CreatePayment(ctx, sqlc.CreatePaymentParams{
			BookingID:      createdBooking.ID,
			PaymentGateway: payment.PaymentGateway,
			TransactionID:  txnIDText,
			PaymentMethod:  payMethodText,
			PaymentUrl:     payURLText,
			Amount:         payAmtNumeric,
			Status:         sqlc.PaymentStatus(payment.Status),
		})
		if err != nil {
			return fmt.Errorf("failed to insert payment: %w", err)
		}
		createdPayment = ToDomainPayment(p)

		return nil
	})

	if err != nil {
		return nil, nil, err
	}

	return createdBooking, createdPayment, nil
}

func (r *BookingRepository) FindByCode(ctx context.Context, code string) (*domain.Booking, *domain.Payment, error) {
	b, err := r.queries.GetBookingByCode(ctx, code)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, domain.ErrBookingNotFound
		}
		return nil, nil, fmt.Errorf("failed to get booking by code: %w", err)
	}

	domBooking := ToDomainBooking(b)

	p, err := r.queries.GetPaymentByBookingID(ctx, domBooking.ID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, fmt.Errorf("failed to get payment by booking ID: %w", err)
	}

	var domPayment *domain.Payment
	if err == nil {
		domPayment = ToDomainPayment(p)
	}

	return domBooking, domPayment, nil
}

func (r *BookingRepository) FindByIdempotencyKey(ctx context.Context, key string) (*domain.Booking, error) {
	b, err := r.queries.GetBookingByIdempotencyKey(ctx, key)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrBookingNotFound
		}
		return nil, fmt.Errorf("failed to get booking by idempotency key: %w", err)
	}

	return ToDomainBooking(b), nil
}
