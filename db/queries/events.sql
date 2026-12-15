-- name: CreateEvent :one
INSERT INTO events (
    venue_id,
    title,
    slug,
    description,
    start_time,
    end_time,
    status
) VALUES (
    $1,
    $2,
    $3,
    $4,
    $5,
    $6,
    $7
)
RETURNING *;

-- name: GetEventByID :one
SELECT * FROM events
WHERE id = $1 LIMIT 1;

-- name: GetEventBySlug :one
SELECT * FROM events
WHERE slug = $1 LIMIT 1;

-- name: ListPublishedEvents :many
SELECT * FROM events
WHERE status = 'PUBLISHED'
ORDER BY start_time ASC;

-- name: UpdateEventStatus :one
UPDATE events
SET status = $2, updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: CreateTicketCategory :one
INSERT INTO ticket_categories (
    event_id,
    name,
    price,
    total_quantity,
    available_quantity
) VALUES (
    $1,
    $2,
    $3,
    $4,
    $5
)
RETURNING *;

-- name: ListTicketCategoriesByEventID :many
SELECT * FROM ticket_categories
WHERE event_id = $1
ORDER BY price ASC;

-- name: GetTicketCategoryByID :one
SELECT * FROM ticket_categories
WHERE id = $1 LIMIT 1;
