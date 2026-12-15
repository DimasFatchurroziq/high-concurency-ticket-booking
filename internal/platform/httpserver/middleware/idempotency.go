package middleware

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"ticket-booking-go/internal/platform/httpserver/response"
)

type idempotencyContextKey string

const (
	IdempotencyKeyHeader                        = "X-Idempotency-Key"
	IdempotencyKeyContext idempotencyContextKey = "idempotency_key"
)

type IdempotencyManager struct {
	client *redis.Client
	ttl    time.Duration
}

func NewIdempotencyManager(client *redis.Client, ttl time.Duration) *IdempotencyManager {
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	return &IdempotencyManager{
		client: client,
		ttl:    ttl,
	}
}

// Guard returns a middleware that checks the X-Idempotency-Key header using Redis SETNX.
// Rejects missing keys with 400 Bad Request and duplicate keys with 409 Conflict.
func (m *IdempotencyManager) Guard() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := strings.TrimSpace(r.Header.Get(IdempotencyKeyHeader))
			if key == "" {
				response.Error(w, http.StatusBadRequest, "Missing X-Idempotency-Key header", nil)
				return
			}

			redisKey := fmt.Sprintf("idempotency:%s", key)

			// Try to acquire lock / mark key in Redis atomically using SETNX
			acquired, err := m.client.SetNX(r.Context(), redisKey, "PROCESSING", m.ttl).Result()
			if err != nil {
				// Fail-open or return internal server error if redis connection fails
				response.Error(w, http.StatusInternalServerError, "Idempotency store unavailable", err.Error())
				return
			}

			if !acquired {
				response.Error(w, http.StatusConflict, "Duplicate request: idempotency key already processed or in progress", nil)
				return
			}

			ctx := context.WithValue(r.Context(), IdempotencyKeyContext, key)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// ReleaseKey allows removing the idempotency key in case of validation or pre-processing errors.
func (m *IdempotencyManager) ReleaseKey(ctx context.Context, key string) error {
	redisKey := fmt.Sprintf("idempotency:%s", key)
	return m.client.Del(ctx, redisKey).Err()
}

func GetIdempotencyKeyFromContext(ctx context.Context) (string, bool) {
	key, ok := ctx.Value(IdempotencyKeyContext).(string)
	return key, ok
}
