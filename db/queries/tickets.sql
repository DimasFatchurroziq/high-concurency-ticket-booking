-- name: CreateTicket :one
INSERT INTO tickets (
    booking_id,
    ticket_code,
    user_id,
    ticket_category_id,
    status
) VALUES (
    $1,
    $2,
    $3,
    $4,
    $5
) RETURNING *;

-- name: GetTicketsByBookingID :many
SELECT * FROM tickets
WHERE booking_id = $1
ORDER BY created_at ASC;

-- name: GetTicketByCode :one
SELECT * FROM tickets
WHERE ticket_code = $1 LIMIT 1;

-- name: CheckInTicket :one
UPDATE tickets
SET status = 'USED',
    checked_in_at = NOW(),
    checked_in_by = $2,
    updated_at = NOW()
WHERE ticket_code = $1 AND status = 'ACTIVE'
RETURNING *;
