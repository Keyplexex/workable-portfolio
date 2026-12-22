-- name: Add :execrows
INSERT INTO cart.items(user_id, sku, count) VALUES ($1, $2, $3)
ON CONFLICT (user_id, sku) DO UPDATE SET count = cart.items.count + EXCLUDED.count
WHERE cart.items.count + EXCLUDED.count <= 4294967295;

-- name: Set :exec
INSERT INTO cart.items(user_id, sku, count) VALUES ($1, $2, $3)
ON CONFLICT (user_id, sku) DO UPDATE SET count = EXCLUDED.count;

-- name: Delete :exec
DELETE FROM cart.items WHERE user_id = $1 AND sku = $2;

-- name: Clear :exec
DELETE FROM cart.items WHERE user_id = $1;

-- name: Items :many
SELECT sku, count FROM cart.items WHERE user_id = $1 ORDER BY sku;

-- name: ItemsForUpdate :many
SELECT sku, count FROM cart.items WHERE user_id = $1 ORDER BY sku FOR UPDATE;

-- name: LockCart :exec
INSERT INTO cart.carts(user_id) VALUES ($1) ON CONFLICT DO NOTHING;

-- name: AcquireCartLock :one
SELECT user_id::text FROM cart.carts WHERE user_id = $1 FOR UPDATE;

-- name: GetCheckoutByRequest :one
SELECT items, COALESCE(order_id::text, '')::text AS order_id
FROM cart.checkouts WHERE user_id = $1 AND request_id = $2;

-- name: GetPendingCheckout :one
SELECT request_id::text AS request_id, items
FROM cart.checkouts WHERE user_id = $1 AND order_id IS NULL ORDER BY created_at LIMIT 1;

-- name: InsertCheckout :exec
INSERT INTO cart.checkouts(user_id, request_id, items) VALUES ($1, $2, $3);

-- name: GetCheckoutOrderForUpdate :one
SELECT COALESCE(order_id::text, '')::text AS order_id
FROM cart.checkouts WHERE user_id = $1 AND request_id = $2 FOR UPDATE;

-- name: SetCheckoutOrder :exec
UPDATE cart.checkouts SET order_id = $3 WHERE user_id = $1 AND request_id = $2;

-- name: InsertCompletedCheckout :exec
INSERT INTO cart.checkouts(user_id, request_id, items, order_id) VALUES ($1, $2, $3, $4)
ON CONFLICT DO NOTHING;
