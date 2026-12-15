-- name: CreateBooking :one
INSERT INTO bookings (
    booking_code,
    idempotency_key,
    user_id,
    ticket_category_id,
    quantity,
    total_amount,
    status,
    expires_at
) VALUES (
    $1,
    $2,
    $3,
    $4,
    $5,
    $6,
    $7,
    $8
) RETURNING *;

-- name: GetBookingByCode :one
SELECT * FROM bookings
WHERE booking_code = $1 LIMIT 1;

-- name: GetBookingByCodeForUpdate :one
SELECT * FROM bookings
WHERE booking_code = $1 LIMIT 1
FOR UPDATE;

-- name: GetBookingByID :one
SELECT * FROM bookings
WHERE id = $1 LIMIT 1;

-- name: GetBookingByIdempotencyKey :one
SELECT * FROM bookings
WHERE idempotency_key = $1 LIMIT 1;

-- name: UpdateBookingStatus :one
UPDATE bookings
SET status = $2, updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: GetExpiredPendingBookingsForUpdate :many
SELECT * FROM bookings
WHERE status = 'PENDING' AND expires_at < NOW()
ORDER BY expires_at ASC
LIMIT $1
FOR UPDATE SKIP LOCKED;

-- name: DecrementTicketCategoryAvailableQuantity :one
UPDATE ticket_categories
SET available_quantity = available_quantity - $2,
    version = version + 1,
    updated_at = NOW()
WHERE id = $1 AND available_quantity >= $2
RETURNING *;
