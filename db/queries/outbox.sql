-- name: CreateOutboxEvent :one
INSERT INTO outbox_events (
    aggregate_type,
    aggregate_id,
    event_type,
    payload
) VALUES (
    $1,
    $2,
    $3,
    $4
) RETURNING *;

-- name: GetUnprocessedOutboxEvents :many
SELECT * FROM outbox_events
WHERE processed_at IS NULL
ORDER BY created_at ASC
LIMIT $1
FOR UPDATE SKIP LOCKED;

-- name: MarkOutboxEventProcessed :one
UPDATE outbox_events
SET processed_at = NOW()
WHERE id = $1
RETURNING *;
