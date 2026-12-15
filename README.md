# High-Concurrency Ticket Booking System (Go)

Production-grade **Feature-First Modular Monolith** ticket booking backend built in Go (`Chi v5`, `pgx/v5`, `sqlc`, `Redis 7` Lua atomic stock decrement, `RabbitMQ`, `Zap`, `Viper`).

See [ARCHITECTURE.md](ARCHITECTURE.md) for the full technical blueprint, database schema, and transaction flows.

---

## Core Architecture Highlights

- **Zero Overselling:** Atomic stock reservation in Redis via embedded Lua script (`internal/platform/cache/lua/stock_decrement.lua`) with compensating `INCRBY` rollback on DB/payment failures.
- **Type-Safe Persistence:** Compile-time checked SQL via `sqlc` + `pgx/v5` connection pooling and explicit `ExecTx` transaction boundaries.
- **Idempotency & Rate Limiting:** Redis `SETNX` guard (`X-Idempotency-Key`) and sliding-window rate limiter (`X-Forwarded-For` / UserID).
- **Transactional Outbox & Async Workers:** Webhook payments write `OrderPaid` events to `outbox_events` inside the same `SELECT ... FOR UPDATE` transaction; background workers relay events to RabbitMQ, issue unique e-tickets, and sweep expired `PENDING` bookings back to Redis.
- **Atomic Gate Check-In:** `UPDATE tickets SET status = 'USED' WHERE ticket_code = $1 AND status = 'ACTIVE' RETURNING *` guarantees each QR code can only be redeemed once.

---

## Prerequisites

- Go `1.26+`
- Docker & Docker Compose
- `golang-migrate` CLI
- `sqlc` CLI (only when modifying `db/queries/*.sql`)
- Grafana `k6` (optional, for spike load testing)

---

## Local Development Setup

1. **Configure environment variables:**
   ```bash
   cp .env.example .env
   ```
   *(Update `DB_PORT` if your local `deployments/docker-compose.yml` maps PostgreSQL to `5434`.)*

2. **Start infrastructure (PostgreSQL 16, Redis 7, RabbitMQ):**
   ```bash
   make docker-up
   ```

3. **Run database migrations:**
   ```bash
   make migrate-up
   ```

4. **Start API server and Background Worker (in separate terminals):**
   ```bash
   make run-api
   make run-worker
   ```

---

## Verification & Load Testing

```bash
# Build all binaries
make build

# Run unit tests
make test

# Run race detector tests (requires CGO/GCC, enabled in CI)
make test-race

# Run 1,000-VU spike test for 50 tickets (requires running API + Redis + Postgres)
k6 run loadtest/war_ticket.js
```

---

## Production Deployment

1. Copy `.env.production.example` to `.env` on the target host and set strong secrets (`JWT_SECRET`, `PAYMENT_GATEWAY_SECRET`, `DB_PASSWORD`, `RABBITMQ_PASSWORD`).
2. Start the production stack (includes migration runner, API with `/health` check, and worker):
   ```bash
   docker compose -f deployments/docker-compose.prod.yml --env-file .env up -d --build
   ```

---

## API Endpoints Overview

| Method & Path | Access | Description |
|---|---|---|
| `GET /health` | Public | Health check |
| `POST /api/v1/auth/register` | Public | Register user (`201`) |
| `POST /api/v1/auth/login` | Public | Login & get JWT + refresh token (`200`) |
| `GET /api/v1/users/me` | Authenticated | Get current user profile (`200`) |
| `POST /api/v1/venues` | `ADMIN` | Create venue (`201`) |
| `GET /api/v1/venues` | Public | List venues (`200`) |
| `POST /api/v1/events` | `ADMIN` | Create draft event + ticket categories (`201`) |
| `POST /api/v1/events/{id}/publish` | `ADMIN` | Publish event & warmup Redis stock (`200`) |
| `GET /api/v1/events` | Public | List published events (Redis Cache-Aside 60s) (`200`) |
| `GET /api/v1/events/{id}` | Public | Get event detail (`200`) |
| `POST /api/v1/bookings` | Authenticated | Create booking with `X-Idempotency-Key` (`201`) |
| `GET /api/v1/bookings/{code}` | Owner / `ADMIN` | Get booking & payment details (`200`) |
| `POST /api/v1/webhooks/payments` | `X-Signature` HMAC | Process payment callback (idempotent) (`200`) |
| `POST /api/v1/checkin/scan` | `GATE_STAFF` / `ADMIN` | Atomic ticket QR check-in (`200`) |
