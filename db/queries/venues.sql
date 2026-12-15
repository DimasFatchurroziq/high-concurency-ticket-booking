-- name: CreateVenue :one
INSERT INTO venues (
    name,
    address,
    city,
    capacity
) VALUES (
    $1,
    $2,
    $3,
    $4
)
RETURNING *;

-- name: GetVenueByID :one
SELECT * FROM venues
WHERE id = $1 LIMIT 1;

-- name: ListVenues :many
SELECT * FROM venues
ORDER BY created_at DESC;
