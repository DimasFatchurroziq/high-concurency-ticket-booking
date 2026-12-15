package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"ticket-booking-go/internal/modules/venue/domain"
	"ticket-booking-go/internal/modules/venue/usecase"
	"ticket-booking-go/internal/platform/httpserver/response"
)

type VenueHandler struct {
	usecase usecase.VenueUsecase
}

func NewVenueHandler(u usecase.VenueUsecase) *VenueHandler {
	return &VenueHandler{usecase: u}
}

// CreateVenue handles POST /api/v1/venues (201 Created, ADMIN only)
func (h *VenueHandler) CreateVenue(w http.ResponseWriter, r *http.Request) {
	var cmd usecase.CreateVenueCommand
	if err := json.NewDecoder(r.Body).Decode(&cmd); err != nil {
		response.Error(w, http.StatusBadRequest, "Invalid request payload", err.Error())
		return
	}

	created, err := h.usecase.CreateVenue(r.Context(), cmd)
	if err != nil {
		response.Error(w, http.StatusBadRequest, "Failed to create venue", err.Error())
		return
	}

	response.Success(w, http.StatusCreated, "Venue created successfully", created)
}

// ListVenues handles GET /api/v1/venues (200 OK, Public)
func (h *VenueHandler) ListVenues(w http.ResponseWriter, r *http.Request) {
	venues, err := h.usecase.ListVenues(r.Context())
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "Failed to fetch venues", err.Error())
		return
	}

	response.Success(w, http.StatusOK, "Venues retrieved successfully", venues)
}

// GetVenueByID handles GET /api/v1/venues/{id}
func (h *VenueHandler) GetVenueByID(w http.ResponseWriter, r *http.Request, idStr string) {
	id, err := uuid.Parse(idStr)
	if err != nil {
		response.Error(w, http.StatusBadRequest, "Invalid venue ID format", nil)
		return
	}

	venue, err := h.usecase.GetVenueByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, domain.ErrVenueNotFound) {
			response.Error(w, http.StatusNotFound, "Venue not found", nil)
			return
		}
		response.Error(w, http.StatusInternalServerError, "Failed to get venue", err.Error())
		return
	}

	response.Success(w, http.StatusOK, "Venue retrieved successfully", venue)
}
