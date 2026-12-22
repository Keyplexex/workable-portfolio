-- name: CreateProduct :execrows
INSERT INTO loms.products(sku, name, price, active)
VALUES ($1, $2, $3, $4)
ON CONFLICT DO NOTHING;

-- name: CreateStock :exec
INSERT INTO loms.stocks(sku) VALUES ($1) ON CONFLICT DO NOTHING;

-- name: GetProduct :one
SELECT sku, name, price, active FROM loms.products WHERE sku = $1;

-- name: UpdateProduct :execrows
UPDATE loms.products SET name = $2, price = $3, active = $4 WHERE sku = $1;

-- name: ListProducts :many
SELECT sku, name, price, active
FROM loms.products
WHERE sku > sqlc.arg(after)
ORDER BY sku
LIMIT sqlc.arg(page_limit);

-- name: Stock :one
SELECT available FROM loms.stocks WHERE sku = $1;

-- name: SetStock :execrows
UPDATE loms.stocks
SET available = sqlc.arg(available)
WHERE sku = sqlc.arg(sku) AND sqlc.arg(available) + reserved <= sqlc.arg(max_stock);

-- name: ReserveStock :execrows
UPDATE loms.stocks
SET available = available - sqlc.arg(count), reserved = reserved + sqlc.arg(count)
WHERE sku = sqlc.arg(sku) AND available >= sqlc.arg(count);

-- name: RestoreStock :exec
UPDATE loms.stocks
SET available = available + sqlc.arg(count), reserved = reserved - sqlc.arg(count)
WHERE sku = sqlc.arg(sku);

-- name: ReceiveStock :execrows
UPDATE loms.stocks
SET available = available + sqlc.arg(count)
WHERE sku = sqlc.arg(sku) AND available + reserved + sqlc.arg(count) <= sqlc.arg(max_stock);

-- name: GetReceipt :one
SELECT sku, count FROM loms.receipts WHERE operation_id = $1;

-- name: InsertReceipt :execrows
INSERT INTO loms.receipts(operation_id, sku, count)
VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: InsertOrderRequest :execrows
INSERT INTO loms.order_requests(user_id, request_id, items)
VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: GetOrderRequestForUpdate :one
SELECT items, COALESCE(order_id::text, '')::text AS order_id
FROM loms.order_requests
WHERE user_id = $1 AND request_id = $2
FOR UPDATE;

-- name: SetOrderRequestOrderID :exec
UPDATE loms.order_requests SET order_id = $3 WHERE user_id = $1 AND request_id = $2;

-- name: SaveOrder :exec
INSERT INTO loms.orders(id, user_id, data)
VALUES ($1, $2, $3)
ON CONFLICT (id) DO UPDATE SET data = EXCLUDED.data;

-- name: GetOrder :one
SELECT data FROM loms.orders WHERE id = $1;

-- name: GetOrderForUpdate :one
SELECT data FROM loms.orders WHERE id = $1 FOR UPDATE;

-- name: ListOrders :many
SELECT data
FROM loms.orders
WHERE user_id = sqlc.arg(user_id) AND id::text > sqlc.arg(after)
ORDER BY id
LIMIT sqlc.arg(page_limit);

-- name: InsertOutbox :exec
INSERT INTO loms.outbox(id, order_id, user_id, sequence, status)
VALUES ($1, $2, $3, (SELECT count(*) + 1 FROM loms.outbox WHERE order_id = $2), $4);

-- name: ClaimOutbox :one
UPDATE loms.outbox
SET state = 'in_progress',
    lease_until = now() + sqlc.arg(lease_seconds)::float8 * interval '1 second'
WHERE id = (
    SELECT id FROM loms.outbox
    WHERE (state = 'pending' AND available_at <= now())
       OR (state = 'in_progress' AND lease_until < now())
    ORDER BY available_at
    FOR UPDATE SKIP LOCKED
    LIMIT 1
)
RETURNING id::text AS id, order_id::text AS order_id, user_id::text AS user_id, sequence, status;

-- name: MarkOutboxSent :exec
UPDATE loms.outbox SET state = 'sent', lease_until = NULL WHERE id = $1;

-- name: MarkOutboxRetry :exec
UPDATE loms.outbox
SET state = 'pending',
    available_at = now() + sqlc.arg(delay_seconds)::float8 * interval '1 second',
    lease_until = NULL
WHERE id = sqlc.arg(id);
