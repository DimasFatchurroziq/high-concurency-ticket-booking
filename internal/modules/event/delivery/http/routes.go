package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	iamDomain "ticket-booking-go/internal/modules/iam/domain"
	"ticket-booking-go/internal/platform/httpserver/middleware"
)

// RegisterRoutes sets up routes for the Event module.
func RegisterRoutes(
	r chi.Router,
	handler *EventHandler,
	authMiddleware func(http.Handler) http.Handler,
) {
	r.Route("/api/v1/events", func(r chi.Router) {
		// Public routes
		r.Get("/", handler.ListPublishedEvents)
		r.Get("/{id}", func(w http.ResponseWriter, req *http.Request) {
			id := chi.URLParam(req, "id")
			handler.GetEventDetail(w, req, id)
		})

		// Protected routes (ADMIN only)
		r.Group(func(r chi.Router) {
			r.Use(authMiddleware)
			r.Use(middleware.RequireRoles(iamDomain.RoleAdmin))

			r.Post("/", handler.CreateEvent)
			r.Post("/{id}/publish", func(w http.ResponseWriter, req *http.Request) {
				id := chi.URLParam(req, "id")
				handler.PublishEvent(w, req, id)
			})
		})
	})
}
