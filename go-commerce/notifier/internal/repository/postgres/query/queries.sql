-- name: Bind :exec
INSERT INTO notifier.bindings(user_id, chat_id) VALUES ($1, $2)
ON CONFLICT (user_id) DO UPDATE SET chat_id = EXCLUDED.chat_id;

-- name: AcceptEvent :execrows
INSERT INTO notifier.inbox(event_id, user_id, order_id, sequence, status, chat_id, state)
VALUES (
    $1, $2, $3, sqlc.arg(sequence), $4,
    (SELECT chat_id FROM notifier.bindings WHERE user_id = $2),
    CASE WHEN EXISTS (SELECT 1 FROM notifier.bindings WHERE user_id = $2) THEN 'pending' ELSE 'processed' END
)
ON CONFLICT DO NOTHING;

-- name: GetInboxEvent :one
SELECT event_id::text AS event_id, user_id::text AS user_id, order_id::text AS order_id, sequence, status
FROM notifier.inbox
WHERE event_id = $1;

-- name: ClaimEvent :one
WITH candidate AS MATERIALIZED (
    SELECT i.event_id
    FROM notifier.inbox i
    WHERE ((i.state = 'pending' AND i.available_at <= now())
       OR (i.state = 'in_progress' AND i.lease_until < now()))
      AND (i.sequence = 1
       OR EXISTS (
            SELECT 1 FROM notifier.inbox p
            WHERE p.order_id = i.order_id
              AND p.sequence = i.sequence - 1
              AND p.state = 'processed'))
    ORDER BY i.available_at, i.event_id
    FOR UPDATE OF i SKIP LOCKED
    LIMIT 1
)
UPDATE notifier.inbox i
SET state = 'in_progress',
    lease_until = now() + sqlc.arg(lease_seconds)::float8 * interval '1 second'
FROM candidate c
WHERE i.event_id = c.event_id
RETURNING i.event_id::text AS event_id, i.user_id::text AS user_id, i.order_id::text AS order_id, i.sequence, i.status, COALESCE(i.chat_id::text, '')::text AS chat;

-- name: MarkDone :exec
UPDATE notifier.inbox SET state = 'processed', lease_until = NULL WHERE event_id = $1;

-- name: MarkRetry :exec
UPDATE notifier.inbox
SET state = 'pending',
    available_at = now() + sqlc.arg(delay_seconds)::float8 * interval '1 second',
    lease_until = NULL
WHERE event_id = $1;
