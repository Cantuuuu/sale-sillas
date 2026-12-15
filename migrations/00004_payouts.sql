-- +goose Up
CREATE TABLE payouts (
    install_id uuid NOT NULL,
    staff_id uuid NOT NULL,
    week_start date NOT NULL CHECK (extract(isodow FROM week_start) = 1),
    amount_cents bigint NOT NULL CHECK (amount_cents >= 0),
    paid_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (install_id, staff_id, week_start),
    FOREIGN KEY (install_id, staff_id) REFERENCES staff (install_id, id)
);

CREATE INDEX charges_paid_by_install ON charges (install_id, paid_at) WHERE paid_at IS NOT NULL;

-- +goose Down
DROP INDEX charges_paid_by_install;
DROP TABLE payouts;
