package usecase

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"

	"ticket-booking-go/internal/modules/booking/domain"
	"ticket-booking-go/internal/platform/paymentgw"
)

type CategoryPriceLookup interface {
	GetCategoryPrice(ctx context.Context, categoryID uuid.UUID) (float64, error)
}

type CreateBookingCommand struct {
	UserID           uuid.UUID `json:"user_id" validate:"required"`
	TicketCategoryID uuid.UUID `json:"ticket_category_id" validate:"required"`
	Quantity         int32     `json:"quantity" validate:"required,gt=0"`
	IdempotencyKey   string    `json:"idempotency_key" validate:"required"`
}

type CreateBookingResult struct {
	BookingCode string               `json:"booking_code"`
	PaymentURL  string               `json:"payment_url"`
	ExpiresAt   time.Time            `json:"expires_at"`
	TotalAmount float64              `json:"total_amount"`
	Status      domain.BookingStatus `json:"status"`
}

type BookingUsecase interface {
	CreateBooking(ctx context.Context, cmd CreateBookingCommand) (*CreateBookingResult, error)
	GetBookingByCode(ctx context.Context, code string, requestingUserID uuid.UUID, requestingUserRole string) (*domain.BookingDetail, error)
}

type bookingUsecase struct {
	bookingRepo    domain.BookingRepository
	categoryLookup CategoryPriceLookup
	paymentGW      paymentgw.PaymentGatewayClient
	validator      *validator.Validate
}

func NewBookingUsecase(
	bookingRepo domain.BookingRepository,
	categoryLookup CategoryPriceLookup,
	paymentGW paymentgw.PaymentGatewayClient,
) BookingUsecase {
	return &bookingUsecase{
		bookingRepo:    bookingRepo,
		categoryLookup: categoryLookup,
		paymentGW:      paymentGW,
		validator:      validator.New(),
	}
}

func (u *bookingUsecase) CreateBooking(ctx context.Context, cmd CreateBookingCommand) (*CreateBookingResult, error) {
	if err := u.validator.Struct(cmd); err != nil {
		return nil, fmt.Errorf("validation error: %w", err)
	}

	// 1. Get Category Price
	price, err := u.categoryLookup.GetCategoryPrice(ctx, cmd.TicketCategoryID)
	if err != nil {
		return nil, fmt.Errorf("invalid ticket category: %w", err)
	}

	// 2. Fast-Path: Atomic Stock Decrement via Redis Lua Script
	remainingStock, err := u.bookingRepo.DecrementStockLua(ctx, cmd.TicketCategoryID, cmd.Quantity)
	if err != nil {
		return nil, fmt.Errorf("failed to reserve stock: %w", err)
	}

	switch remainingStock {
	case -1:
		return nil, domain.ErrSoldOut
	case -2:
		return nil, domain.ErrCategoryNotPublished
	case -3:
		return nil, domain.ErrInvalidQuantity
	}

	// 3. Compensating Rollback Guard (Guardrail 4)
	// If subsequent steps fail (payment gateway or DB insert), rollback stock via INCRBY!
	stockReserved := true
	defer func() {
		if stockReserved {
			_ = u.bookingRepo.RollbackStock(ctx, cmd.TicketCategoryID, cmd.Quantity)
		}
	}()

	totalAmount := price * float64(cmd.Quantity)
	bookingCode := generateBookingCode()
	expiresAt := time.Now().Add(15 * time.Minute)

	// 4. Call Payment Gateway Client (Mock PG)
	pgResult, err := u.paymentGW.CreatePayment(ctx, paymentgw.CreatePaymentRequest{
		BookingCode: bookingCode,
		Amount:      totalAmount,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create payment: %w", err)
	}

	// 5. Insert Booking and Payment into PostgreSQL in a single Tx
	booking := &domain.Booking{
		BookingCode:      bookingCode,
		IdempotencyKey:   cmd.IdempotencyKey,
		UserID:           cmd.UserID,
		TicketCategoryID: cmd.TicketCategoryID,
		Quantity:         cmd.Quantity,
		TotalAmount:      totalAmount,
		Status:           domain.BookingStatusPending,
		ExpiresAt:        expiresAt,
	}

	payment := &domain.Payment{
		PaymentGateway: pgResult.Gateway,
		TransactionID:  &pgResult.TransactionID,
		PaymentUrl:     &pgResult.PaymentURL,
		Amount:         totalAmount,
		Status:         domain.PaymentStatusPending,
	}

	createdBooking, _, err := u.bookingRepo.CreateBookingWithPayment(ctx, booking, payment)
	if err != nil {
		return nil, err
	}

	// Success: Disarm compensating rollback so stock is permanently deducted in Redis!
	stockReserved = false

	return &CreateBookingResult{
		BookingCode: createdBooking.BookingCode,
		PaymentURL:  pgResult.PaymentURL,
		ExpiresAt:   createdBooking.ExpiresAt,
		TotalAmount: createdBooking.TotalAmount,
		Status:      createdBooking.Status,
	}, nil
}

func (u *bookingUsecase) GetBookingByCode(
	ctx context.Context,
	code string,
	requestingUserID uuid.UUID,
	requestingUserRole string,
) (*domain.BookingDetail, error) {
	booking, payment, err := u.bookingRepo.FindByCode(ctx, code)
	if err != nil {
		return nil, err
	}

	// Verify authorization: only Owner or ADMIN can view booking
	if requestingUserRole != "ADMIN" && booking.UserID != requestingUserID {
		return nil, domain.ErrUnauthorizedBooking
	}

	return &domain.BookingDetail{
		Booking: booking,
		Payment: payment,
	}, nil
}

func generateBookingCode() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return fmt.Sprintf("BK-%d-%s", time.Now().Unix(), strings.ToUpper(hex.EncodeToString(b)))
}
