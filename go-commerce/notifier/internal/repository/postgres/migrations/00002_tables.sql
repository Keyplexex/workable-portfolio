-- +goose Up
CREATE TABLE IF NOT EXISTS notifier.bindings (
    user_id uuid PRIMARY KEY,
    chat_id bigint NOT NULL CHECK (chat_id <> 0)
);

CREATE TABLE IF NOT EXISTS notifier.inbox (
    event_id uuid PRIMARY KEY,
    user_id uuid NOT NULL,
    order_id uuid NOT NULL,
    sequence bigint NOT NULL CHECK (sequence > 0),
    status text NOT NULL,
    state text NOT NULL DEFAULT 'pending',
    chat_id bigint,
    available_at timestamptz NOT NULL DEFAULT now(),
    lease_until timestamptz,
    UNIQUE (order_id, sequence)
);

-- +goose Down
DROP TABLE IF EXISTS notifier.inbox;
DROP TABLE IF EXISTS notifier.bindings;
