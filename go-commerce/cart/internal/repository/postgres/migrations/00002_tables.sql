-- +goose Up
CREATE TABLE IF NOT EXISTS cart.carts (
    user_id uuid PRIMARY KEY
);

CREATE TABLE IF NOT EXISTS cart.items (
    user_id uuid NOT NULL,
    sku text NOT NULL,
    count bigint NOT NULL CHECK (count > 0 AND count <= 4294967295),
    PRIMARY KEY (user_id, sku)
);

CREATE TABLE IF NOT EXISTS cart.checkouts (
    user_id uuid NOT NULL,
    request_id uuid NOT NULL,
    items jsonb NOT NULL,
    order_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, request_id)
);

-- +goose Down
DROP TABLE IF EXISTS cart.checkouts;
DROP TABLE IF EXISTS cart.items;
DROP TABLE IF EXISTS cart.carts;
