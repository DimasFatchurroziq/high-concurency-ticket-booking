package http

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"ticket-booking-go/internal/modules/booking/domain"
	"ticket-booking-go/internal/modules/booking/usecase"
	"ticket-booking-go/internal/platform/httpserver/middleware"
	"ticket-booking-go/internal/platform/httpserver/response"
)

type BookingHandler struct {
	usecase usecase.BookingUsecase
}

func NewBookingHandler(u usecase.BookingUsecase) *BookingHandler {
	return &BookingHandler{usecase: u}
}

type CreateBookingRequest struct {
	TicketCategoryID uuid.UUID `json:"ticket_category_id"`
	Quantity         int32     `json:"quantity"`
}

// CreateBooking handles POST /api/v1/bookings (201 Created, Authenticated, requires X-Idempotency-Key)
func (h *BookingHandler) CreateBooking(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.GetUserIDFromContext(r.Context())
	if !ok || userID == uuid.Nil {
		response.Error(w, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	idempotencyKey := strings.TrimSpace(r.Header.Get(middleware.IdempotencyKeyHeader))
	if idempotencyKey == "" {
		response.Error(w, http.StatusBadRequest, "Missing X-Idempotency-Key header", nil)
		return
	}

	var req CreateBookingRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.Error(w, http.StatusBadRequest, "Invalid request payload", err.Error())
		return
	}

	cmd := usecase.CreateBookingCommand{
		UserID:           userID,
		TicketCategoryID: req.TicketCategoryID,
		Quantity:         req.Quantity,
		IdempotencyKey:   idempotencyKey,
	}

	result, err := h.usecase.CreateBooking(r.Context(), cmd)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrSoldOut):
			response.Error(w, http.StatusUnprocessableEntity, "Ticket sold out or requested quantity exceeds available stock", nil)
		case errors.Is(err, domain.ErrCategoryNotPublished):
			response.Error(w, http.StatusUnprocessableEntity, "Ticket category is not ready for booking", nil)
		case errors.Is(err, domain.ErrDuplicateIdempotency):
			response.Error(w, http.StatusConflict, "Duplicate request: idempotency key already used", nil)
		case errors.Is(err, domain.ErrInvalidQuantity):
			response.Error(w, http.StatusBadRequest, "Invalid quantity requested", nil)
		default:
			response.Error(w, http.StatusInternalServerError, "Failed to create booking", err.Error())
		}
		return
	}

	response.Success(w, http.StatusCreated, "Booking created successfully", result)
}

// GetBooking handles GET /api/v1/bookings/{code} (200 OK, Owner or ADMIN)
func (h *BookingHandler) GetBooking(w http.ResponseWriter, r *http.Request, code string) {
	userID, ok := middleware.GetUserIDFromContext(r.Context())
	if !ok || userID == uuid.Nil {
		response.Error(w, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	role, _ := middleware.GetUserRoleFromContext(r.Context())

	detail, err := h.usecase.GetBookingByCode(r.Context(), code, userID, string(role))
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrBookingNotFound):
			response.Error(w, http.StatusNotFound, "Booking not found", nil)
		case errors.Is(err, domain.ErrUnauthorizedBooking):
			response.Error(w, http.StatusForbidden, "Forbidden: you do not have permission to view this booking", nil)
		default:
			response.Error(w, http.StatusInternalServerError, "Failed to retrieve booking", err.Error())
		}
		return
	}

	response.Success(w, http.StatusOK, "Booking retrieved successfully", detail)
}
