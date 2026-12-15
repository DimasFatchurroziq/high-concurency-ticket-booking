# 🏛️ Production-Grade Hybrid Architecture Blueprint: High-Concurrency Ticket Booking System (Go)

Dokumen ini adalah spesifikasi arsitektur teknis (*Single Source of Truth*) untuk sistem pemesanan tiket berbeban tinggi (*high-concurrency ticket booking*) berbasis **Go** dengan pola **Feature-First Modular Monolith**. 

Arsitektur ini dirancang khusus untuk alur kerja **Planner (High-Reasoning Model) + Executor (Fast/Cost-Effective Model)** di Antigravity, sehingga setiap batas modul, kontrak `sqlc`, standar RESTful API, dan *Definition of Done (DoD)* didefinisikan secara ketat untuk mencegah regresi atau bug dasar.

---

## 1. Visi Arsitektur & Pilar Utama

1. **Zero Overselling (Strict Consistency):** Pengurangan kuota tiket dilakukan secara atomik di memori menggunakan **Redis Lua Script** pada *Fast-Path*, lalu dipersistensikan ke PostgreSQL.
2. **Fast-Path Latency ($p(95) < 50\text{ms}$):** Request checkout tidak melakukan *locking* panjang pada tabel inventaris PostgreSQL secara langsung.
3. **Type-Safe Data Access (`sqlc` + `pgx/v5`):** Seluruh query SQL dikompilasi oleh `sqlc` menjadi kode Go yang aman secara tipe (*compile-time safety*), meminimalkan kesalahan *mapping* kolom oleh AI eksekutor.
4. **Transactional Outbox Pattern:** Event pasca-pembayaran (`OrderPaid`) disimpan ke tabel `outbox_events` di dalam transaksi PostgreSQL yang sama agar tidak pernah hilang saat broker mengalami gangguan.
5. **Resiliensi Real-World Edge Cases:** Menangani *late payment* (uang masuk setelah batas 15 menit habis $\rightarrow$ `NEED_REFUND`), *duplicate webhook* (idempotent), dan *atomic gate check-in*.
6. **Zero Premature Complexity:** Menggunakan **Chi v5** (`net/http` standar) dan **RabbitMQ** agar stabil secara API, ringan dijalankan di lingkungan lokal, dan mendukung pola antrean asinkron tanpa beban operasional Kafka.

---

## 2. Tech Stack (Hybrid Production Standard)

| Layer | Teknologi / Library | Alasan Pemilihan |
|---|---|---|
| **Language** | Go 1.23+ | Konkurensi native (Goroutine/Channel), footprint memori rendah. |
| **HTTP Router** | `go-chi/chi/v5` | 100% kompatibel dengan `net/http` standar, sangat stabil untuk AI eksekutor (menghindari *breaking changes* Fiber v3). |
| **Database Engine** | PostgreSQL 16 | Transaksi ACID, *row-level locking* (`SELECT ... FOR UPDATE`), JSONB. |
| **Database Driver & Query** | `jackc/pgx/v5` + **`sqlc`** | Performa tertinggi dengan `pgxpool` serta *auto-generated type-safe queries*. |
| **Cache & Atomic Lock** | Redis 7 (`go-redis/v9`) | Atomic stock decrement (Lua Script), Sliding Window Rate Limiter, Idempotency Key, & Event Cache. |
| **Message Broker** | RabbitMQ (`amqp091-go`) | Ringan untuk lokal, cocok untuk pemrosesan asinkron E-Ticket, Email, & retry queue. |
| **Config & Logging** | `spf13/viper` + `go.uber.org/zap` | Konfigurasi `.env` terstruktur dan *zero-allocation structured logging*. |
| **Validation & Auth** | `validator/v10`, `bcrypt`, `golang-jwt/jwt/v5` | Validasi payload ketat, password hashing aman, & JWT RBAC terverifikasi. |
| **Payment Gateway** | Mock Payment Gateway (Interface Ready) | Simulasi pembuatan Payment URL & verifikasi HMAC-SHA256 webhook (mudah diganti ke Midtrans/Xendit). |
| **Load Testing** | Grafana k6 | Pengujian *spike* 1.000+ Virtual Users untuk memverifikasi 0% *overselling*. |

---

## 3. Struktur Folder Skala Industri (Feature-First Modular Monolith)

Pendekatan **Feature-First** mengelompokkan setiap domain bisnis dalam satu direktori mandiri di `internal/modules/`. Modul `auth` dan `user` **digabungkan menjadi satu modul `iam`** agar hanya ada satu *source of truth* untuk tabel `users` dan *mapping* `role`.

```text
ticket-booking-go/
├── cmd/
│   ├── api/
│   │   └── main.go                       # Entrypoint HTTP Server (Chi), DI Bootstrap, & Graceful Shutdown
│   └── worker/
│       └── main.go                       # Entrypoint Worker (Outbox Relay, Consumer, Expiration Sweeper)
├── db/
│   ├── migrations/                       # File migrasi SQL berurutan (golang-migrate)
│   │   ├── 000001_init_schema.up.sql
│   │   └── 000001_init_schema.down.sql
│   └── queries/                          # Query SQL murni sebagai input untuk `sqlc generate`
│       ├── users.sql
│       ├── venues.sql
│       ├── events.sql
│       ├── bookings.sql
│       ├── payments.sql
│       ├── tickets.sql
│       └── outbox.sql
├── internal/
│   ├── platform/                         # Shared Infrastructure & Bootstrap (bukan business logic)
│   │   ├── config/
│   │   │   └── config.go                 # Viper env loader (App, DB, Redis, RabbitMQ, JWT, PG Secret)
│   │   ├── database/
│   │   │   ├── postgres.go               # Setup pgxpool & Transaction Manager (ExecTx helper)
│   │   │   └── sqlc/                     # AUTO-GENERATED oleh `sqlc generate` (JANGAN EDIT MANUAL)
│   │   ├── cache/
│   │   │   ├── redis.go                  # Setup go-redis client + Ping check
│   │   │   └── lua/
│   │   │       └── stock_decrement.lua   # Embedded Lua Script untuk atomic stock decrement
│   │   ├── broker/
│   │   │   └── rabbitmq.go               # Wrapper Publisher & Consumer RabbitMQ
│   │   ├── paymentgw/
│   │   │   ├── gateway.go                # Interface PaymentGatewayClient
│   │   │   └── mock_gateway.go           # Mock PG (Invoice URL + HMAC-SHA256 Webhook Signer)
│   │   ├── mailer/
│   │   │   └── mailer.go                 # Interface & Mock/SMTP Email Sender
│   │   ├── logger/
│   │   │   └── zap.go                    # Inisialisasi Zap Logger (Console dev / JSON prod)
│   │   ├── security/
│   │   │   ├── password.go               # BcryptHasher
│   │   │   └── jwt.go                    # JWTManager (Generate & Verify dengan struct Claims ketat)
│   │   └── httpserver/
│   │       ├── middleware/
│   │       │   ├── auth.go               # JWT Authentication + RBAC RequireRoles(...)
│   │       │   ├── idempotency.go        # Guard header X-Idempotency-Key (Redis SETNX + TTL)
│   │       │   ├── ratelimit.go          # Redis Sliding Window Rate Limiter per IP/User
│   │       │   └── logger.go             # Request logging & panic recovery (Zap)
│   │       └── response/
│   │           └── json.go               # Standard JSON response envelope & error mapping
│   ├── modules/                          # Feature-First Clean Architecture Modules
│   │   ├── iam/                          # Gabungan Auth + User Profile (Single Source of Truth)
│   │   │   ├── domain/                   # Entity User, Role enum, UserRepository interface
│   │   │   ├── usecase/                  # Register, Login, GetMe (pola Command/Result) + unit test
│   │   │   ├── repository/               # Implementasi berbasis sqlc + Redis Refresh Token
│   │   │   └── delivery/http/            # Handler & Route registrasi Chi
│   │   ├── venue/                        # Manajemen Lokasi / Stadion / Gedung
│   │   │   ├── domain/
│   │   │   ├── usecase/
│   │   │   ├── repository/
│   │   │   └── delivery/http/
│   │   ├── event/                        # Katalog Event, Kategori Tiket, & Redis Stock Warmup
│   │   │   ├── domain/
│   │   │   ├── usecase/
│   │   │   ├── repository/               # Postgres (sqlc) + Redis Cache-Aside & Stock Warmup
│   │   │   └── delivery/http/
│   │   ├── booking/                      # Core High-Concurrency Checkout Engine
│   │   │   ├── domain/
│   │   │   ├── usecase/                  # Redis Lua Decrement -> Create Pending Booking -> PG URL
│   │   │   ├── repository/               # Redis Stock Lua Repo + Postgres Booking Repo (sqlc)
│   │   │   └── delivery/http/
│   │   ├── payment/                      # Webhook Handler, Late Payment, & Transactional Outbox
│   │   │   ├── domain/
│   │   │   ├── usecase/                  # Verify HMAC, SELECT FOR UPDATE, Outbox / Refund Logic
│   │   │   ├── repository/
│   │   │   └── delivery/http/
│   │   └── checkin/                      # E-Ticket Issuance & Atomic Gate Scanner
│   │       ├── domain/
│   │       ├── usecase/
│   │       ├── repository/
│   │       └── delivery/http/
│   ├── worker/                           # Asynchronous Background Workers
│   │   ├── outbox_relay.go               # Polling `outbox_events` -> Publish ke RabbitMQ
│   │   ├── order_paid_consumer.go        # Consume `OrderPaid` -> Generate E-Ticket + Send Email
│   │   └── expiration_sweeper.go         # Expire booking PENDING > 15m -> INCRBY stok Redis
│   └── app/
│       └── bootstrap.go                  # Dependency Injection wiring semua modul ke Chi Router
├── deployments/
│   ├── Dockerfile.api
│   ├── Dockerfile.worker
│   └── docker-compose.yml                # PostgreSQL 16, Redis 7, RabbitMQ (Management UI)
├── loadtest/
│   └── war_ticket.js                     # Script k6 (1.000 VU memperebutkan 50 tiket)
├── sqlc.yaml                             # Konfigurasi sqlc (pgx/v5, emit_json_tags, uuid mapping)
├── Makefile                              # Shortcut: sqlc, migrate-up, test-race, run-api, run-worker
├── .env.example
├── ARCHITECTURE.md
├── go.mod
└── go.sum
```

### Aturan Ketergantungan (*Strict Architectural Rules*)
1. **Isolasi Modul:** Modul di `internal/modules/A` tidak boleh meng-import `repository` atau `delivery` milik `internal/modules/B`. Interaksi lintas modul dilakukan melalui `domain` interface atau database transaction/event.
2. **Generated Code Immutable:** File di `internal/platform/database/sqlc/` **tidak boleh diedit manual**. Setiap perubahan query dilakukan di `db/queries/*.sql` lalu jalankan `make sqlc`.
3. **Graceful Shutdown Berurutan:** Saat menerima `SIGINT`/`SIGTERM`, `cmd/api/main.go` wajib mematikan resource secara berurutan:
   `HTTP Server (10s timeout)` $\rightarrow$ `RabbitMQ Connection` $\rightarrow$ `Redis Client` $\rightarrow$ `PostgreSQL Pool`.

---

## 4. Alur Transaksi End-to-End (Real-World Flow)

```text
[Client / Browser]
       │
       ├─► 1. POST /api/v1/auth/login (Return 200 OK + JWT dengan UserID & Role)
       ├─► 2. GET  /api/v1/events (Dilayani dari Redis Cache-Aside, TTL 60s)
       │
       ▼ 3. POST /api/v1/bookings (Headers: Authorization Bearer + X-Idempotency-Key)
┌────────────────────────────────────────────────────────────────────────┐
│ Chi HTTP Middleware Stack                                              │
│  ├── Zap Request Logger & Panic Recovery                               │
│  ├── Redis Sliding Window Rate Limiter (HTTP 429 jika melebihi batas)  │
│  ├── JWT Auth Middleware (Extract UserID & Role ke request context)    │
│  └── Idempotency Guard (Redis SETNX; tolak/kembalikan hasil duplikat)  │
└────────────────────────────────────────────────────────────────────────┘
       │
       ▼
┌────────────────────────────────────────────────────────────────────────┐
│ Fast-Path Booking Usecase                                              │
│  └── Execute Redis Lua Script: stock_decrement.lua (Atomic DECRBY)     │
└────────────────────────────────────────────────────────────────────────┘
       │
  ┌────┴─────────────────────────────┐
  │                                  │
  ▼ (Return -1 / Stok Habis)         ▼ (Return >= 0 / Stok Terpotong)
[HTTP 422 Ticket Sold Out]       [Stock Reserved in Memory]
                                     │
                                     ├─► Panggil Payment Gateway Client (Mock PG -> Payment URL)
                                     ├─► Postgres Tx: Insert `bookings` (PENDING, expires +15m)
                                     │                Insert `payments` (PENDING)
                                     │   *(Jika DB/PG gagal: Compensating Rollback `INCRBY` Redis!)*
                                     └─► Return HTTP 201 Created (booking_code, payment_url, expires_at)
                                             │
                                             ▼ (User Membayar)
                                 ┌──────────────────────────────────────┐
                                 │ POST /api/v1/webhooks/payments       │
                                 │  ├── Verifikasi HMAC-SHA256 Signature│
                                 │  ├── Cek Duplicate Payment (Idempotent)
                                 │  └── Postgres Tx: SELECT FOR UPDATE  │
                                 └──────────────────────────────────────┘
                                     │                        │
               ┌─────────────────────┘                        └──────────────────────┐
               ▼ (Status == PENDING & Belum Expired)                                 ▼ (Status == EXPIRED / Late Payment)
  ┌───────────────────────────────────────────┐                         ┌─────────────────────────────────────┐
  │ UPDATE bookings SET status = 'PAID'       │                         │ UPDATE bookings SET status =        │
  │ UPDATE payments SET status = 'SUCCESS'    │                         │        'NEED_REFUND'                │
  │ UPDATE ticket_categories available - qty  │                         │ INSERT INTO refund_requests (...)   │
  │ INSERT INTO outbox_events ('OrderPaid')   │                         │ (Tidak menerbitkan E-Ticket)        │
  └───────────────────────────────────────────┘                         └─────────────────────────────────────┘
               │
               ▼
  ┌───────────────────────────────────────────┐
  │ Worker: Outbox Relay (Polling 1-2 detik)  │
  │  └── Publish `OrderPaid` ke RabbitMQ      │
  └───────────────────────────────────────────┘
               │
               ▼
  ┌───────────────────────────────────────────┐
  │ Worker: OrderPaid Consumer                │
  │  ├── Generate N rows di tabel `tickets`   │
  │  └── Kirim E-Ticket QR via Mailer         │
  └───────────────────────────────────────────┘
               │
               ▼ (Hari Acara - Role: GATE_STAFF)
  ┌───────────────────────────────────────────┐
  │ POST /api/v1/checkin/scan                 │
  │  └── Atomic UPDATE tickets SET            │
  │      status='USED', checked_in_at=NOW()   │
  │      WHERE ticket_code=$1 AND status='ACTIVE'
  └───────────────────────────────────────────┘
```

---

## 5. Skema Database PostgreSQL (`000001_init_schema.up.sql`)

```sql
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

-- 1. IAM: Users & RBAC
CREATE TYPE user_role AS ENUM ('CUSTOMER', 'ADMIN', 'GATE_STAFF');

CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    email VARCHAR(255) UNIQUE NOT NULL,
    password_hash VARCHAR(255) NOT NULL,
    full_name VARCHAR(100) NOT NULL,
    phone_number VARCHAR(20),
    role user_role NOT NULL DEFAULT 'CUSTOMER',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 2. Venues (Diadopsi dari domain Venue sebelumnya)
CREATE TABLE venues (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    name VARCHAR(255) NOT NULL,
    address TEXT NOT NULL,
    city VARCHAR(100) NOT NULL,
    capacity INT NOT NULL CHECK (capacity > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 3. Events & Ticket Categories
CREATE TYPE event_status AS ENUM ('DRAFT', 'PUBLISHED', 'COMPLETED', 'CANCELLED');

CREATE TABLE events (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    venue_id UUID NOT NULL REFERENCES venues(id) ON DELETE RESTRICT,
    title VARCHAR(255) NOT NULL,
    slug VARCHAR(255) UNIQUE NOT NULL,
    description TEXT,
    start_time TIMESTAMPTZ NOT NULL,
    end_time TIMESTAMPTZ NOT NULL,
    status event_status NOT NULL DEFAULT 'DRAFT',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_event_time CHECK (end_time > start_time)
);

CREATE INDEX idx_events_venue ON events(venue_id);
CREATE INDEX idx_events_status ON events(status);

CREATE TABLE ticket_categories (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    name VARCHAR(100) NOT NULL, -- Contoh: VIP, CAT 1, Festival
    price NUMERIC(12,2) NOT NULL CHECK (price >= 0),
    total_quantity INT NOT NULL CHECK (total_quantity >= 0),
    available_quantity INT NOT NULL CHECK (available_quantity >= 0 AND available_quantity <= total_quantity),
    version INT NOT NULL DEFAULT 1, -- Optimistic locking fallback
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_ticket_categories_event ON ticket_categories(event_id);

-- 4. Bookings
CREATE TYPE booking_status AS ENUM ('PENDING', 'PAID', 'EXPIRED', 'CANCELLED', 'NEED_REFUND');

CREATE TABLE bookings (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    booking_code VARCHAR(32) UNIQUE NOT NULL,
    idempotency_key VARCHAR(255) UNIQUE NOT NULL,
    user_id UUID NOT NULL REFERENCES users(id),
    ticket_category_id UUID NOT NULL REFERENCES ticket_categories(id),
    quantity INT NOT NULL CHECK (quantity > 0),
    total_amount NUMERIC(12,2) NOT NULL CHECK (total_amount >= 0),
    status booking_status NOT NULL DEFAULT 'PENDING',
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_bookings_user ON bookings(user_id);
CREATE INDEX idx_bookings_pending_expires ON bookings(expires_at) WHERE status = 'PENDING';

-- 5. Payments
CREATE TYPE payment_status AS ENUM ('PENDING', 'SUCCESS', 'FAILED', 'EXPIRED');

CREATE TABLE payments (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    booking_id UUID NOT NULL REFERENCES bookings(id) ON DELETE CASCADE,
    payment_gateway VARCHAR(50) NOT NULL, -- MOCK_PG, MIDTRANS, XENDIT
    transaction_id VARCHAR(255) UNIQUE,
    payment_method VARCHAR(50),
    payment_url TEXT,
    amount NUMERIC(12,2) NOT NULL CHECK (amount >= 0),
    status payment_status NOT NULL DEFAULT 'PENDING',
    raw_payload JSONB,
    paid_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_payments_booking ON payments(booking_id);

-- 6. E-Tickets & Gate Check-In
CREATE TYPE ticket_status AS ENUM ('ACTIVE', 'USED', 'REVOKED');

CREATE TABLE tickets (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    booking_id UUID NOT NULL REFERENCES bookings(id),
    ticket_code VARCHAR(64) UNIQUE NOT NULL,
    user_id UUID NOT NULL REFERENCES users(id),
    ticket_category_id UUID NOT NULL REFERENCES ticket_categories(id),
    status ticket_status NOT NULL DEFAULT 'ACTIVE',
    checked_in_at TIMESTAMPTZ,
    checked_in_by UUID REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_tickets_booking ON tickets(booking_id);

-- 7. Transactional Outbox Events
CREATE TABLE outbox_events (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    aggregate_type VARCHAR(50) NOT NULL,
    aggregate_id VARCHAR(255) NOT NULL,
    event_type VARCHAR(100) NOT NULL, -- Contoh: OrderPaid
    payload JSONB NOT NULL,
    processed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_outbox_unprocessed ON outbox_events(created_at) WHERE processed_at IS NULL;

-- 8. Refund Requests (Late Payment Safety Net)
CREATE TYPE refund_status AS ENUM ('PENDING', 'PROCESSED', 'REJECTED');

CREATE TABLE refund_requests (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    booking_id UUID NOT NULL REFERENCES bookings(id),
    payment_id UUID REFERENCES payments(id),
    amount NUMERIC(12,2) NOT NULL,
    reason TEXT NOT NULL,
    status refund_status NOT NULL DEFAULT 'PENDING',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
```

---

## 6. Script Atomik Redis Lua (`stock_decrement.lua`)

```lua
-- KEYS[1]: stock:category:{category_id}
-- ARGV[1]: requested quantity (integer > 0)

local stock_key = KEYS[1]
local requested_qty = tonumber(ARGV[1])

if not requested_qty or requested_qty <= 0 then
    return -3 -- Invalid quantity
end

local current_stock = tonumber(redis.call('GET', stock_key) or "-1")

if current_stock == -1 then
    return -2 -- Key belum di-warmup (Event belum published)
elseif current_stock < requested_qty then
    return -1 -- Stok tidak mencukupi (Sold Out)
else
    return redis.call('DECRBY', stock_key, requested_qty)
end
```

---

## 7. Kontrak RESTful API Standar

Seluruh endpoint wajib mengikuti konvensi RESTful (tanpa kata kerja di URL resource seperti `/create`) dan HTTP status code yang tepat.

| Modul | Method & Endpoint | Akses / Role | HTTP Status Sukses | Keterangan |
|---|---|---|---|---|
| **IAM** | `POST /api/v1/auth/register` | Public | `201 Created` | Registrasi customer baru |
| **IAM** | `POST /api/v1/auth/login` | Public | `200 OK` | Return Access Token (JWT) & Refresh Token |
| **IAM** | `GET /api/v1/users/me` | Authenticated | `200 OK` | Return profil lengkap termasuk `role` |
| **Venue** | `POST /api/v1/venues` | `ADMIN` | `201 Created` | Buat venue baru |
| **Venue** | `GET /api/v1/venues` | Public | `200 OK` | List semua venue |
| **Event** | `POST /api/v1/events` | `ADMIN` | `201 Created` | Buat event (`DRAFT`) + kategori tiket |
| **Event** | `POST /api/v1/events/{id}/publish` | `ADMIN` | `200 OK` | Ubah ke `PUBLISHED` & warmup stok ke Redis |
| **Event** | `GET /api/v1/events` | Public | `200 OK` | List event `PUBLISHED` (Redis Cache-Aside 60s) |
| **Event** | `GET /api/v1/events/{id}` | Public | `200 OK` | Detail event, venue, & kategori tiket |
| **Booking** | `POST /api/v1/bookings` | Authenticated | `201 Created` | Wajib header `X-Idempotency-Key`; return `payment_url` |
| **Booking** | `GET /api/v1/bookings/{code}` | Owner / `ADMIN` | `200 OK` | Cek status booking & daftar E-Ticket jika `PAID` |
| **Payment** | `POST /api/v1/webhooks/payments` | Signature HMAC | `200 OK` | Callback Payment Gateway (Idempotent) |
| **Check-in** | `POST /api/v1/checkin/scan` | `GATE_STAFF` / `ADMIN` | `200 OK` | Validasi & redeem QR code secara atomik |

---

## 8. Guardrail Anti-Bug untuk AI Eksekutor (Wajib Dipatuhi)

Aturan ini disusun langsung dari pembelajaran audit sebelumnya agar model eksekutor yang lebih murah tidak menghasilkan bug tersembunyi:

1. **Dilarang Membuat Dummy Middleware:** Middleware RBAC `RequireRoles(roles ...domain.UserRole)` wajib membaca claims JWT dari `r.Context()` dan langsung mengembalikan `403 Forbidden` jika role tidak cocok.
2. **Verifikasi Parameter JWT:** Fungsi `JWTManager.Generate(userID uuid.UUID, role domain.UserRole)` wajib memakai tipe data spesifik (`domain.UserRole`, bukan `string` generik) agar tidak mungkin tertukar dengan `email` di waktu kompilasi.
3. **Verifikasi Complete Mapping:** Setiap mapper dari struct `sqlc` ke `domain` entity wajib memetakan seluruh field (termasuk `Role`, `Status`, `CreatedAt`) dan diuji lewat *unit test*.
4. **Compensating Rollback pada Booking:** Jika Redis Lua Script berhasil mengurangi stok, tetapi insert ke PostgreSQL atau pemanggilan Payment Gateway gagal, blok `defer`/error handler **wajib** mengeksekusi `INCRBY` untuk mengembalikan stok ke Redis agar stok tidak bocor (*stock leak*).
5. **Wajib Lulus Test Race Condition:** Setiap akhir fase, eksekutor wajib menjalankan `go test -race ./...` dan memastikan seluruh test *PASS* sebelum lanjut ke fase berikutnya.

---

## 9. Master Roadmap Execution (Prompt Modular untuk Model Eksekutor)

Jalankan fase-fase berikut secara berurutan di Antigravity. Berikan konteks file `ARCHITECTURE.md` di setiap prompt, lalu jalankan perintah verifikasi sebelum berpindah fase.

### 📍 FASE 1: Project Setup, Docker, Migrasi & `sqlc` Foundation
> **Prompt:**
> *"Berdasarkan `ARCHITECTURE.md` (Section 2, 3, dan 5), inisialisasi project `ticket-booking-go` (`go.mod`, `Makefile`, `.env.example`, `sqlc.yaml`), buat `deployments/docker-compose.yml` (PostgreSQL 16, Redis 7, RabbitMQ dengan Management UI), file migrasi `db/migrations/000001_init_schema.up.sql` & `.down.sql`. Lalu bangun fondasi `internal/platform/`: `config` (Viper), `logger` (Zap), `database/postgres.go` (`pgxpool` + `ExecTx` transaction manager), `cache/redis.go`, dan `httpserver/response/json.go`."*

* **Definition of Done (DoD):** `docker compose up -d` sehat, `make migrate-up` sukses tanpa error, dan `go build ./...` berhasil.

---

### 📍 FASE 2: Modul IAM (Unified Auth & User) + Real RBAC Middleware
> **Prompt:**
> *"Berdasarkan `ARCHITECTURE.md` (Section 3, 7, dan 8), buat `db/queries/users.sql` lalu jalankan `sqlc generate`. Implementasikan `internal/platform/security` (`BcryptHasher` dan `JWTManager` dengan tipe ketat `domain.UserRole`), middleware `auth.go` (`IsAuthenticated` + `RequireRoles`) dan `ratelimit.go` (Redis Sliding Window). Bangun modul `internal/modules/iam` (domain, usecase pola Command/Result, repository sqlc, delivery Chi) untuk `POST /api/v1/auth/register` (`201`), `POST /api/v1/auth/login` (`200`), dan `GET /api/v1/users/me` (`200`). Sertakan unit test untuk memastikan JWT berisi `Role` yang benar (bukan email), `GetMe` mengembalikan `Role` non-kosong, dan middleware `RequireRoles` menolak role ilegal dengan `403`."*

* **Definition of Done (DoD):** `go test -race ./internal/modules/iam/... ./internal/platform/...` lulus 100%.

---

### 📍 FASE 3: Modul Venue, Event Catalog & Redis Stock Warmup
> **Prompt:**
> *"Berdasarkan `ARCHITECTURE.md`, buat `db/queries/venues.sql` dan `db/queries/events.sql` lalu jalankan `sqlc generate`. Implementasikan modul `internal/modules/venue` (`POST /api/v1/venues` khusus `ADMIN`, `GET /api/v1/venues` publik) dan `internal/modules/event` (`POST /api/v1/events` khusus `ADMIN`, `POST /api/v1/events/{id}/publish` khusus `ADMIN`, `GET /api/v1/events`, `GET /api/v1/events/{id}`). Saat endpoint `publish` dipanggil, simpan kuota tiap kategori ke Redis dengan key `stock:category:{id}`. Terapkan Redis Cache-Aside (TTL 60s) pada `GET /api/v1/events`. Buat unit test untuk memastikan user `CUSTOMER` mendapat `403 Forbidden` saat mencoba membuat venue atau event."*

* **Definition of Done (DoD):** Endpoint `POST /api/v1/venues` dan `publish` terproteksi RBAC, key `stock:category:{id}` muncul di Redis setelah publish, `go test -race ./...` lulus.

---

### 📍 FASE 4: Fast-Path Booking Engine (Redis Lua + Idempotency + Rollback)
> **Prompt:**
> *"Berdasarkan `ARCHITECTURE.md` (Section 4, 6, dan 8), buat `db/queries/bookings.sql` dan `db/queries/payments.sql` lalu jalankan `sqlc generate`. Implementasikan `internal/platform/cache/lua/stock_decrement.lua` (embed via `//go:embed`), middleware `idempotency.go` (`X-Idempotency-Key`), dan `internal/platform/paymentgw/mock_gateway.go`. Bangun modul `internal/modules/booking` untuk `POST /api/v1/bookings` (`201 Created`) dan `GET /api/v1/bookings/{code}`. Pastikan urutan: cek idempotency $\rightarrow$ Redis Lua atomic decrement $\rightarrow$ panggil Mock PG $\rightarrow$ insert `bookings` (`PENDING`, expires +15m) & `payments` dalam satu Postgres Tx. Wajib tambahkan compensating rollback (`INCRBY` Redis) jika DB/PG gagal. Sertakan unit test skenario sold-out (`422`), duplicate idempotency key, dan rollback saat DB error."*

* **Definition of Done (DoD):** Simulasi booking gagal di DB tidak mengurangi stok Redis secara permanen; `go test -race ./...` lulus.

---

### 📍 FASE 5: Payment Webhook, Late Payment Safety Net & Outbox
> **Prompt:**
> *"Berdasarkan `ARCHITECTURE.md` (Section 4 dan 5), buat `db/queries/outbox.sql` dan tambahkan query `FOR UPDATE` serta `refund_requests` di `bookings.sql`/`payments.sql`, lalu jalankan `sqlc generate`. Implementasikan modul `internal/modules/payment` untuk endpoint `POST /api/v1/webhooks/payments`. Wajib verifikasi header `X-Signature` (HMAC-SHA256). Di dalam transaksi PostgreSQL (`SELECT ... FOR UPDATE`), tangani 3 skenario: (1) Duplicate webhook $\rightarrow$ langsung return `200 OK` tanpa proses ulang; (2) Normal payment (`PENDING`) $\rightarrow$ update `PAID`, kurangi `available_quantity`, insert event `OrderPaid` ke `outbox_events`; (3) Late payment (`EXPIRED`) $\rightarrow$ update booking ke `NEED_REFUND` dan insert ke `refund_requests`. Sertakan unit test untuk ketiga skenario tersebut."*

* **Definition of Done (DoD):** Ketiga skenario webhook (Normal, Duplicate, Late Payment) teruji dan lulus `go test -race ./...`.

---

### 📍 FASE 6: RabbitMQ Workers, E-Ticket Generation & Atomic Gate Check-In
> **Prompt:**
> *"Berdasarkan `ARCHITECTURE.md`, buat `db/queries/tickets.sql` lalu jalankan `sqlc generate`. Implementasikan `internal/platform/broker/rabbitmq.go` dan `internal/platform/mailer/mailer.go` (mock logger mailer). Bangun `internal/worker/outbox_relay.go` (polling `outbox_events` $\rightarrow$ publish RabbitMQ), `internal/worker/order_paid_consumer.go` (consume `OrderPaid` $\rightarrow$ insert N tiket unik ke tabel `tickets` $\rightarrow$ kirim email), dan wiring-nya di `cmd/worker/main.go` dengan Graceful Shutdown. Bangun modul `internal/modules/checkin` untuk `POST /api/v1/checkin/scan` (khusus `GATE_STAFF`/`ADMIN`) yang melakukan atomic `UPDATE ... WHERE ticket_code = $1 AND status = 'ACTIVE' RETURNING *` agar satu QR tidak bisa dipakai dua kali."*

* **Definition of Done (DoD):** Scan tiket yang sama dua kali secara paralel hanya meloloskan tepat 1 request; `cmd/api` dan `cmd/worker` berjalan dengan graceful shutdown bersih.

---

### 📍 FASE 7: Expiration Sweeper, DI Bootstrap & k6 War-Ticket Load Test
> **Prompt:**
> *"Berdasarkan `ARCHITECTURE.md`, implementasikan `internal/worker/expiration_sweeper.go` yang berjalan periodik mencari booking `PENDING` dengan `expires_at < NOW()` (`FOR UPDATE SKIP LOCKED`), mengubah status menjadi `EXPIRED`, dan mengembalikan stok ke Redis (`INCRBY`). Lengkapi wiring di `internal/app/bootstrap.go` dan `cmd/api/main.go` dengan urutan graceful shutdown: HTTP Server $\rightarrow$ RabbitMQ $\rightarrow$ Redis $\rightarrow$ PostgreSQL. Terakhir, buat script `loadtest/war_ticket.js` (Grafana k6) yang menembakkan 1.000 Virtual Users secara bersamaan untuk memperebutkan tepat 50 tiket."*

* **Definition of Done (DoD):** Setelah menjalankan `k6 run loadtest/war_ticket.js` pada kategori berkuota 50 tiket: jumlah respons `201 Created` **tepat 50**, jumlah baris `bookings` di PostgreSQL **tepat 50**, stok di Redis **tepat 0**, dan tidak ada error `500 Internal Server Error`.