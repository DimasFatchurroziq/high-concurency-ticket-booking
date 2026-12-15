package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	iamDomain "ticket-booking-go/internal/modules/iam/domain"
	"ticket-booking-go/internal/platform/httpserver/middleware"
)

// RegisterRoutes sets up routes for the Check-In module.
func RegisterRoutes(
	r chi.Router,
	handler *CheckInHandler,
	authMiddleware func(http.Handler) http.Handler,
) {
	r.Route("/api/v1/checkin", func(r chi.Router) {
		r.Use(authMiddleware)
		r.Use(middleware.RequireRoles(iamDomain.RoleGateStaff, iamDomain.RoleAdmin))

		r.Post("/scan", handler.ScanTicket)
	})
}
