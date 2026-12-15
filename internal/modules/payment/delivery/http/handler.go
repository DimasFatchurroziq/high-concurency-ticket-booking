package http

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"ticket-booking-go/internal/modules/payment/domain"
	"ticket-booking-go/internal/modules/payment/usecase"
	"ticket-booking-go/internal/platform/httpserver/response"
)

const SignatureHeader = "X-Signature"

type PaymentHandler struct {
	usecase usecase.PaymentUsecase
}

func NewPaymentHandler(u usecase.PaymentUsecase) *PaymentHandler {
	return &PaymentHandler{usecase: u}
}

// HandleWebhook handles POST /api/v1/webhooks/payments (200 OK, HMAC-SHA256 verified)
func (h *PaymentHandler) HandleWebhook(w http.ResponseWriter, r *http.Request) {
	rawBody, err := io.ReadAll(r.Body)
	if err != nil {
		response.Error(w, http.StatusBadRequest, "Failed to read request body", err.Error())
		return
	}

	var cmd usecase.PaymentWebhookCommand
	if err := json.Unmarshal(rawBody, &cmd); err != nil {
		response.Error(w, http.StatusBadRequest, "Invalid webhook payload", err.Error())
		return
	}

	cmd.Signature = r.Header.Get(SignatureHeader)
	cmd.RawPayload = rawBody

	result, err := h.usecase.HandleWebhook(r.Context(), cmd)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrInvalidSignature):
			response.Error(w, http.StatusUnauthorized, "Invalid or missing X-Signature header", nil)
		case errors.Is(err, domain.ErrBookingNotFound), errors.Is(err, domain.ErrPaymentNotFound):
			response.Error(w, http.StatusNotFound, err.Error(), nil)
		case errors.Is(err, domain.ErrAmountMismatch),
			errors.Is(err, domain.ErrUnsupportedPaymentStatus),
			errors.Is(err, usecase.ErrValidation):
			response.Error(w, http.StatusBadRequest, err.Error(), nil)
		case errors.Is(err, domain.ErrInsufficientCategoryStock):
			response.Error(w, http.StatusUnprocessableEntity, err.Error(), nil)
		default:
			response.Error(w, http.StatusInternalServerError, "Failed to process payment webhook", err.Error())
		}
		return
	}

	message := "Payment webhook processed successfully"
	if result.Duplicate {
		message = "Webhook already processed (idempotent)"
	} else if result.NeedRefund {
		message = "Late payment recorded for refund"
	}

	response.Success(w, http.StatusOK, message, result)
}
