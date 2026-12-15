package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"ticket-booking-go/internal/modules/iam/domain"
	"ticket-booking-go/internal/platform/httpserver/response"
	"ticket-booking-go/internal/platform/security"
)

type contextKey string

const (
	claimsContextKey contextKey = "jwt_claims"
)

// IsAuthenticated verifies Bearer JWT token and injects claims into request context.
func IsAuthenticated(jwtManager *security.JWTManager) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" {
				response.Error(w, http.StatusUnauthorized, "Missing authorization header", nil)
				return
			}

			parts := strings.SplitN(authHeader, " ", 2)
			if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
				response.Error(w, http.StatusUnauthorized, "Invalid authorization format", nil)
				return
			}

			claims, err := jwtManager.Verify(parts[1])
			if err != nil {
				response.Error(w, http.StatusUnauthorized, "Invalid or expired token", nil)
				return
			}

			ctx := context.WithValue(r.Context(), claimsContextKey, claims)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequireRoles enforces RBAC based on the user's role extracted from JWT claims in context.
// Immediately returns 403 Forbidden if the role does not match.
func RequireRoles(allowedRoles ...domain.UserRole) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, ok := GetClaimsFromContext(r.Context())
			if !ok || claims == nil {
				response.Error(w, http.StatusUnauthorized, "Unauthorized", nil)
				return
			}

			hasRole := false
			for _, role := range allowedRoles {
				if claims.Role == role {
					hasRole = true
					break
				}
			}

			if !hasRole {
				response.Error(w, http.StatusForbidden, "Forbidden: insufficient permissions", nil)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

func GetClaimsFromContext(ctx context.Context) (*security.JWTClaims, bool) {
	claims, ok := ctx.Value(claimsContextKey).(*security.JWTClaims)
	return claims, ok
}

func GetUserIDFromContext(ctx context.Context) (uuid.UUID, bool) {
	claims, ok := GetClaimsFromContext(ctx)
	if !ok || claims == nil {
		return uuid.Nil, false
	}
	return claims.UserID, true
}

func GetUserRoleFromContext(ctx context.Context) (domain.UserRole, bool) {
	claims, ok := GetClaimsFromContext(ctx)
	if !ok || claims == nil {
		return "", false
	}
	return claims.Role, true
}
