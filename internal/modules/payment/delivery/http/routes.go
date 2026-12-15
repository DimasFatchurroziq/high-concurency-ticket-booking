package http

import (
	"github.com/go-chi/chi/v5"
)

// RegisterRoutes sets up routes for the Payment module.
func RegisterRoutes(r chi.Router, handler *PaymentHandler) {
	r.Route("/api/v1/webhooks/payments", func(r chi.Router) {
		r.Post("/", handler.HandleWebhook)
	})
}
