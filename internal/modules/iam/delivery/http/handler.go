package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"ticket-booking-go/internal/modules/iam/domain"
	"ticket-booking-go/internal/modules/iam/usecase"
	"ticket-booking-go/internal/platform/httpserver/middleware"
	"ticket-booking-go/internal/platform/httpserver/response"
)

type IAMHandler struct {
	usecase usecase.IAMUsecase
}

func NewIAMHandler(u usecase.IAMUsecase) *IAMHandler {
	return &IAMHandler{usecase: u}
}

// Register handles POST /api/v1/auth/register (201 Created)
func (h *IAMHandler) Register(w http.ResponseWriter, r *http.Request) {
	var cmd usecase.RegisterCommand
	if err := json.NewDecoder(r.Body).Decode(&cmd); err != nil {
		response.Error(w, http.StatusBadRequest, "Invalid request payload", err.Error())
		return
	}

	result, err := h.usecase.Register(r.Context(), cmd)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrEmailAlreadyExists):
			response.Error(w, http.StatusConflict, err.Error(), nil)
		case errors.Is(err, domain.ErrInvalidRole):
			response.Error(w, http.StatusBadRequest, err.Error(), nil)
		default:
			response.Error(w, http.StatusBadRequest, "Failed to register user", err.Error())
		}
		return
	}

	response.Success(w, http.StatusCreated, "User registered successfully", result)
}

// Login handles POST /api/v1/auth/login (200 OK)
func (h *IAMHandler) Login(w http.ResponseWriter, r *http.Request) {
	var cmd usecase.LoginCommand
	if err := json.NewDecoder(r.Body).Decode(&cmd); err != nil {
		response.Error(w, http.StatusBadRequest, "Invalid request payload", err.Error())
		return
	}

	result, err := h.usecase.Login(r.Context(), cmd)
	if err != nil {
		if errors.Is(err, domain.ErrInvalidCredentials) {
			response.Error(w, http.StatusUnauthorized, err.Error(), nil)
			return
		}
		response.Error(w, http.StatusBadRequest, "Failed to login", err.Error())
		return
	}

	response.Success(w, http.StatusOK, "Login successful", result)
}

// GetMe handles GET /api/v1/users/me (200 OK)
func (h *IAMHandler) GetMe(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.GetUserIDFromContext(r.Context())
	if !ok || userID == uuid.Nil {
		response.Error(w, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	result, err := h.usecase.GetMe(r.Context(), userID)
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			response.Error(w, http.StatusNotFound, "User not found", nil)
			return
		}
		response.Error(w, http.StatusInternalServerError, "Internal server error", err.Error())
		return
	}

	response.Success(w, http.StatusOK, "User profile retrieved successfully", result.User)
}
