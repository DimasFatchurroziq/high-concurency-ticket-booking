package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// RegisterRoutes sets up routes for the Booking module.
func RegisterRoutes(
	r chi.Router,
	handler *BookingHandler,
	authMiddleware func(http.Handler) http.Handler,
	idempotencyMiddleware func(http.Handler) http.Handler,
) {
	r.Route("/api/v1/bookings", func(r chi.Router) {
		r.Use(authMiddleware)

		// POST /api/v1/bookings requires Idempotency Guard
		r.With(idempotencyMiddleware).Post("/", handler.CreateBooking)

		// GET /api/v1/bookings/{code}
		r.Get("/{code}", func(w http.ResponseWriter, req *http.Request) {
			code := chi.URLParam(req, "code")
			handler.GetBooking(w, req, code)
		})
	})
}
