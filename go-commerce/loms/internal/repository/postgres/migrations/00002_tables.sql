-- +goose Up
CREATE TABLE IF NOT EXISTS loms.products (
    sku text PRIMARY KEY,
    name text NOT NULL,
    price bigint NOT NULL,
    active boolean NOT NULL
);

CREATE TABLE IF NOT EXISTS loms.stocks (
    sku text PRIMARY KEY REFERENCES loms.products(sku),
    available bigint NOT NULL DEFAULT 0 CHECK (available >= 0),
    reserved bigint NOT NULL DEFAULT 0 CHECK (reserved >= 0)
);

CREATE TABLE IF NOT EXISTS loms.receipts (
    operation_id uuid PRIMARY KEY,
    sku text NOT NULL,
    count bigint NOT NULL
);

CREATE TABLE IF NOT EXISTS loms.orders (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL,
    data jsonb NOT NULL
);

CREATE INDEX IF NOT EXISTS orders_user_id_id ON loms.orders(user_id, id);

CREATE TABLE IF NOT EXISTS loms.order_requests (
    user_id uuid NOT NULL,
    request_id uuid NOT NULL,
    items jsonb NOT NULL,
    order_id uuid,
    PRIMARY KEY (user_id, request_id)
);

CREATE TABLE IF NOT EXISTS loms.outbox (
    id uuid PRIMARY KEY,
    order_id uuid NOT NULL,
    user_id uuid NOT NULL,
    sequence bigint NOT NULL CHECK (sequence > 0),
    status text NOT NULL,
    state text NOT NULL DEFAULT 'pending',
    available_at timestamptz NOT NULL DEFAULT now(),
    lease_until timestamptz,
    UNIQUE (order_id, sequence)
);

-- +goose Down
DROP TABLE IF EXISTS loms.outbox;
DROP TABLE IF EXISTS loms.order_requests;
DROP TABLE IF EXISTS loms.orders;
DROP TABLE IF EXISTS loms.receipts;
DROP TABLE IF EXISTS loms.stocks;
DROP TABLE IF EXISTS loms.products;
