package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// RegisterRoutes sets up routes for IAM module in Chi router.
func RegisterRoutes(
	r chi.Router,
	handler *IAMHandler,
	authMiddleware func(http.Handler) http.Handler,
) {
	r.Route("/api/v1", func(r chi.Router) {
		// Public Auth routes
		r.Route("/auth", func(r chi.Router) {
			r.Post("/register", handler.Register)
			r.Post("/login", handler.Login)
		})

		// Protected User routes
		r.Route("/users", func(r chi.Router) {
			r.Use(authMiddleware)
			r.Get("/me", handler.GetMe)
		})
	})
}
