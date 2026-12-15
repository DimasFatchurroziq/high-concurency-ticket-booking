package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	iamDomain "ticket-booking-go/internal/modules/iam/domain"
	"ticket-booking-go/internal/platform/httpserver/middleware"
)

// RegisterRoutes sets up routes for the Venue module.
func RegisterRoutes(
	r chi.Router,
	handler *VenueHandler,
	authMiddleware func(http.Handler) http.Handler,
) {
	r.Route("/api/v1/venues", func(r chi.Router) {
		// Public
		r.Get("/", handler.ListVenues)
		r.Get("/{id}", func(w http.ResponseWriter, req *http.Request) {
			id := chi.URLParam(req, "id")
			handler.GetVenueByID(w, req, id)
		})

		// Protected (ADMIN only)
		r.Group(func(r chi.Router) {
			r.Use(authMiddleware)
			r.Use(middleware.RequireRoles(iamDomain.RoleAdmin))
			r.Post("/", handler.CreateVenue)
		})
	})
}
