package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"ticket-booking-go/internal/modules/checkin/domain"
	"ticket-booking-go/internal/modules/checkin/usecase"
	"ticket-booking-go/internal/platform/httpserver/middleware"
	"ticket-booking-go/internal/platform/httpserver/response"
)

type CheckInHandler struct {
	usecase usecase.CheckInUsecase
}

func NewCheckInHandler(u usecase.CheckInUsecase) *CheckInHandler {
	return &CheckInHandler{usecase: u}
}

type ScanTicketRequest struct {
	TicketCode string `json:"ticket_code"`
}

// ScanTicket handles POST /api/v1/checkin/scan (200 OK, GATE_STAFF / ADMIN)
func (h *CheckInHandler) ScanTicket(w http.ResponseWriter, r *http.Request) {
	staffID, ok := middleware.GetUserIDFromContext(r.Context())
	if !ok || staffID == uuid.Nil {
		response.Error(w, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	var req ScanTicketRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.Error(w, http.StatusBadRequest, "Invalid request payload", err.Error())
		return
	}

	res, err := h.usecase.ScanTicket(r.Context(), usecase.ScanTicketCommand{
		TicketCode: req.TicketCode,
		StaffID:    staffID,
	})
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrTicketNotFound):
			response.Error(w, http.StatusNotFound, err.Error(), nil)
		case errors.Is(err, domain.ErrTicketAlreadyUsed):
			response.Error(w, http.StatusConflict, err.Error(), nil)
		case errors.Is(err, domain.ErrTicketRevoked):
			response.Error(w, http.StatusUnprocessableEntity, err.Error(), nil)
		case errors.Is(err, usecase.ErrValidation):
			response.Error(w, http.StatusBadRequest, err.Error(), nil)
		default:
			response.Error(w, http.StatusInternalServerError, "Failed to check in ticket", err.Error())
		}
		return
	}

	response.Success(w, http.StatusOK, res.Message, res.Ticket)
}
