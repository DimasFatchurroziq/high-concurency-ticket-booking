package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"

	"ticket-booking-go/internal/modules/payment/domain"
	"ticket-booking-go/internal/platform/paymentgw"
)

var ErrValidation = errors.New("validation error")

type PaymentWebhookCommand struct {
	BookingCode   string  `json:"booking_code" validate:"required"`
	TransactionID string  `json:"transaction_id"`
	PaymentMethod string  `json:"payment_method"`
	Amount        float64 `json:"amount" validate:"gte=0"`
	Status        string  `json:"status" validate:"required"`
	Signature     string  `json:"-"`
	RawPayload    []byte  `json:"-"`
}

type PaymentWebhookResult struct {
	BookingCode   string               `json:"booking_code"`
	BookingStatus domain.BookingStatus `json:"booking_status"`
	PaymentStatus domain.PaymentStatus `json:"payment_status"`
	Duplicate     bool                 `json:"duplicate"`
	NeedRefund    bool                 `json:"need_refund"`
	OutboxEventID *uuid.UUID           `json:"outbox_event_id,omitempty"`
	RefundID      *uuid.UUID           `json:"refund_id,omitempty"`
}

type PaymentUsecase interface {
	HandleWebhook(ctx context.Context, cmd PaymentWebhookCommand) (*PaymentWebhookResult, error)
}

type paymentUsecase struct {
	repo      domain.PaymentRepository
	paymentGW paymentgw.PaymentGatewayClient
	validator *validator.Validate
	nowFunc   func() time.Time
}

func NewPaymentUsecase(
	repo domain.PaymentRepository,
	paymentGW paymentgw.PaymentGatewayClient,
) PaymentUsecase {
	return &paymentUsecase{
		repo:      repo,
		paymentGW: paymentGW,
		validator: validator.New(),
		nowFunc:   func() time.Time { return time.Now().UTC() },
	}
}

func (u *paymentUsecase) HandleWebhook(ctx context.Context, cmd PaymentWebhookCommand) (*PaymentWebhookResult, error) {
	if strings.TrimSpace(cmd.Signature) == "" {
		return nil, domain.ErrInvalidSignature
	}

	if err := u.validator.Struct(cmd); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrValidation, err)
	}

	normalizedStatus := strings.ToUpper(strings.TrimSpace(cmd.Status))
	if normalizedStatus != "SUCCESS" && normalizedStatus != "FAILED" {
		return nil, domain.ErrUnsupportedPaymentStatus
	}

	if !u.paymentGW.VerifySignature(cmd.Signature, cmd.BookingCode, cmd.Amount, cmd.Status) {
		return nil, domain.ErrInvalidSignature
	}

	var result *PaymentWebhookResult

	err := u.repo.ExecWebhookTx(ctx, cmd.BookingCode, func(
		txCtx context.Context,
		txStore domain.PaymentTxStore,
		booking *domain.BookingSnapshot,
		payment *domain.PaymentSnapshot,
	) error {
		// Scenario 1: Duplicate webhook (Idempotent) -> return immediately without reprocessing.
		if booking.Status == domain.BookingStatusPaid ||
			booking.Status == domain.BookingStatusNeedRefund ||
			payment.Status == domain.PaymentStatusSuccess {
			result = &PaymentWebhookResult{
				BookingCode:   booking.BookingCode,
				BookingStatus: booking.Status,
				PaymentStatus: payment.Status,
				Duplicate:     true,
				NeedRefund:    booking.Status == domain.BookingStatusNeedRefund,
			}
			return nil
		}

		if normalizedStatus == "FAILED" {
			updatedPayment, err := txStore.UpdatePaymentOnWebhook(txCtx, domain.UpdatePaymentWebhookParams{
				PaymentID:     payment.ID,
				Status:        domain.PaymentStatusFailed,
				PaymentMethod: cmd.PaymentMethod,
				TransactionID: cmd.TransactionID,
				RawPayload:    cmd.RawPayload,
			})
			if err != nil {
				return err
			}

			result = &PaymentWebhookResult{
				BookingCode:   booking.BookingCode,
				BookingStatus: booking.Status,
				PaymentStatus: updatedPayment.Status,
			}
			return nil
		}

		if math.Abs(cmd.Amount-booking.TotalAmount) > 0.01 {
			return domain.ErrAmountMismatch
		}

		now := u.nowFunc()

		// Scenario 3: Late payment (booking already EXPIRED/CANCELLED or past expires_at).
		if booking.Status == domain.BookingStatusExpired ||
			booking.Status == domain.BookingStatusCancelled ||
			(!booking.ExpiresAt.IsZero() && now.After(booking.ExpiresAt)) {

			updatedBooking, err := txStore.UpdateBookingStatus(txCtx, booking.ID, domain.BookingStatusNeedRefund)
			if err != nil {
				return err
			}

			updatedPayment, err := txStore.UpdatePaymentOnWebhook(txCtx, domain.UpdatePaymentWebhookParams{
				PaymentID:     payment.ID,
				Status:        domain.PaymentStatusSuccess,
				PaymentMethod: cmd.PaymentMethod,
				TransactionID: cmd.TransactionID,
				RawPayload:    cmd.RawPayload,
				PaidAt:        &now,
			})
			if err != nil {
				return err
			}

			refundReq, err := txStore.CreateRefundRequest(
				txCtx,
				booking.ID,
				payment.ID,
				booking.TotalAmount,
				"Late payment received after booking expiration",
			)
			if err != nil {
				return err
			}

			result = &PaymentWebhookResult{
				BookingCode:   updatedBooking.BookingCode,
				BookingStatus: updatedBooking.Status,
				PaymentStatus: updatedPayment.Status,
				NeedRefund:    true,
				RefundID:      &refundReq.ID,
			}
			return nil
		}

		// Scenario 2: Normal payment (PENDING & not expired).
		updatedBooking, err := txStore.UpdateBookingStatus(txCtx, booking.ID, domain.BookingStatusPaid)
		if err != nil {
			return err
		}

		updatedPayment, err := txStore.UpdatePaymentOnWebhook(txCtx, domain.UpdatePaymentWebhookParams{
			PaymentID:     payment.ID,
			Status:        domain.PaymentStatusSuccess,
			PaymentMethod: cmd.PaymentMethod,
			TransactionID: cmd.TransactionID,
			RawPayload:    cmd.RawPayload,
			PaidAt:        &now,
		})
		if err != nil {
			return err
		}

		if err := txStore.DecrementTicketCategoryAvailableQuantity(txCtx, booking.TicketCategoryID, booking.Quantity); err != nil {
			return err
		}

		orderPaidEvent := domain.OrderPaidEvent{
			BookingID:        updatedBooking.ID,
			BookingCode:      updatedBooking.BookingCode,
			UserID:           updatedBooking.UserID,
			TicketCategoryID: updatedBooking.TicketCategoryID,
			Quantity:         updatedBooking.Quantity,
			TotalAmount:      updatedBooking.TotalAmount,
			PaidAt:           now,
		}

		payloadBytes, err := json.Marshal(orderPaidEvent)
		if err != nil {
			return fmt.Errorf("failed to marshal OrderPaid event: %w", err)
		}

		outbox, err := txStore.CreateOutboxEvent(
			txCtx,
			domain.AggregateTypeBooking,
			updatedBooking.ID.String(),
			domain.EventTypeOrderPaid,
			payloadBytes,
		)
		if err != nil {
			return err
		}

		result = &PaymentWebhookResult{
			BookingCode:   updatedBooking.BookingCode,
			BookingStatus: updatedBooking.Status,
			PaymentStatus: updatedPayment.Status,
			OutboxEventID: &outbox.ID,
		}
		return nil
	})

	if err != nil {
		return nil, err
	}

	return result, nil
}
