package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"ticket-booking-go/internal/modules/event/domain"
	"ticket-booking-go/internal/modules/event/usecase"
	"ticket-booking-go/internal/platform/httpserver/response"
)

type EventHandler struct {
	usecase usecase.EventUsecase
}

func NewEventHandler(u usecase.EventUsecase) *EventHandler {
	return &EventHandler{usecase: u}
}

// CreateEvent handles POST /api/v1/events (201 Created, ADMIN only)
func (h *EventHandler) CreateEvent(w http.ResponseWriter, r *http.Request) {
	var cmd usecase.CreateEventCommand
	if err := json.NewDecoder(r.Body).Decode(&cmd); err != nil {
		response.Error(w, http.StatusBadRequest, "Invalid request payload", err.Error())
		return
	}

	event, categories, err := h.usecase.CreateEvent(r.Context(), cmd)
	if err != nil {
		response.Error(w, http.StatusBadRequest, "Failed to create event", err.Error())
		return
	}

	response.Success(w, http.StatusCreated, "Event created successfully", map[string]interface{}{
		"event":      event,
		"categories": categories,
	})
}

// PublishEvent handles POST /api/v1/events/{id}/publish (200 OK, ADMIN only)
func (h *EventHandler) PublishEvent(w http.ResponseWriter, r *http.Request, idStr string) {
	id, err := uuid.Parse(idStr)
	if err != nil {
		response.Error(w, http.StatusBadRequest, "Invalid event ID format", nil)
		return
	}

	event, err := h.usecase.PublishEvent(r.Context(), id)
	if err != nil {
		if errors.Is(err, domain.ErrEventNotFound) {
			response.Error(w, http.StatusNotFound, "Event not found", nil)
			return
		}
		response.Error(w, http.StatusInternalServerError, "Failed to publish event", err.Error())
		return
	}

	response.Success(w, http.StatusOK, "Event published successfully", event)
}

// ListPublishedEvents handles GET /api/v1/events (200 OK, Public)
func (h *EventHandler) ListPublishedEvents(w http.ResponseWriter, r *http.Request) {
	events, err := h.usecase.ListPublishedEvents(r.Context())
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "Failed to fetch events", err.Error())
		return
	}

	response.Success(w, http.StatusOK, "Published events retrieved successfully", events)
}

// GetEventDetail handles GET /api/v1/events/{id} (200 OK, Public)
func (h *EventHandler) GetEventDetail(w http.ResponseWriter, r *http.Request, idStr string) {
	id, err := uuid.Parse(idStr)
	if err != nil {
		response.Error(w, http.StatusBadRequest, "Invalid event ID format", nil)
		return
	}

	detail, err := h.usecase.GetEventDetail(r.Context(), id)
	if err != nil {
		if errors.Is(err, domain.ErrEventNotFound) {
			response.Error(w, http.StatusNotFound, "Event not found", nil)
			return
		}
		response.Error(w, http.StatusInternalServerError, "Failed to get event detail", err.Error())
		return
	}

	response.Success(w, http.StatusOK, "Event detail retrieved successfully", detail)
}
