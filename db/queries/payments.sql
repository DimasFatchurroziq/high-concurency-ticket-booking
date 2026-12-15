-- name: CreatePayment :one
INSERT INTO payments (
    booking_id,
    payment_gateway,
    transaction_id,
    payment_method,
    payment_url,
    amount,
    status
) VALUES (
    $1,
    $2,
    $3,
    $4,
    $5,
    $6,
    $7
) RETURNING *;

-- name: GetPaymentByBookingID :one
SELECT * FROM payments
WHERE booking_id = $1 LIMIT 1;

-- name: GetPaymentByBookingIDForUpdate :one
SELECT * FROM payments
WHERE booking_id = $1 LIMIT 1
FOR UPDATE;

-- name: GetPaymentByTransactionID :one
SELECT * FROM payments
WHERE transaction_id = $1 LIMIT 1;

-- name: UpdatePaymentStatus :one
UPDATE payments
SET status = $2, paid_at = $3, updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: UpdatePaymentOnWebhook :one
UPDATE payments
SET status = $2,
    payment_method = COALESCE(NULLIF(@payment_method::text, ''), payment_method),
    transaction_id = COALESCE(NULLIF(@transaction_id::text, ''), transaction_id),
    raw_payload = COALESCE($3, raw_payload),
    paid_at = $4,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: CreateRefundRequest :one
INSERT INTO refund_requests (
    booking_id,
    payment_id,
    amount,
    reason,
    status
) VALUES (
    $1,
    $2,
    $3,
    $4,
    $5
) RETURNING *;

-- name: GetRefundRequestByBookingID :one
SELECT * FROM refund_requests
WHERE booking_id = $1 LIMIT 1;

-- name: ExpirePendingPaymentByBookingID :exec
UPDATE payments
SET status = 'EXPIRED', updated_at = NOW()
WHERE booking_id = $1 AND status = 'PENDING';
