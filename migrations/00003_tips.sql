-- +goose Up
CREATE TABLE tip_settings (
    install_id uuid PRIMARY KEY,
    amounts_cents bigint[] NOT NULL CHECK (cardinality(amounts_cents) <= 3)
);

-- +goose Down
DROP TABLE tip_settings;
