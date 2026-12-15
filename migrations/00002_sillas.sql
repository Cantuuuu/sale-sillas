-- +goose Up
CREATE TABLE staff (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    install_id uuid NOT NULL,
    nickname text NOT NULL CHECK (char_length(trim(nickname)) BETWEEN 1 AND 20),
    percent integer NOT NULL CHECK (percent BETWEEN 0 AND 100),
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (install_id, id)
);

CREATE INDEX staff_active_by_install ON staff (install_id, nickname, id) WHERE active;

CREATE TABLE services (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    install_id uuid NOT NULL,
    name text NOT NULL CHECK (char_length(trim(name)) BETWEEN 1 AND 40),
    price_cents bigint NOT NULL CHECK (price_cents BETWEEN 100 AND 2000000),
    kind text NOT NULL CHECK (kind IN ('service', 'extra')),
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (install_id, id)
);

CREATE INDEX services_active_by_install ON services (install_id, kind, name, id) WHERE active;

CREATE TABLE charges (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    install_id uuid NOT NULL,
    staff_id uuid NOT NULL,
    percent integer NOT NULL CHECK (percent BETWEEN 0 AND 100),
    lines jsonb NOT NULL CHECK (jsonb_typeof(lines) = 'array'),
    service_cents bigint NOT NULL CHECK (service_cents > 0),
    tip_cents bigint NOT NULL DEFAULT 0 CHECK (tip_cents >= 0),
    source text NOT NULL CHECK (source IN ('team', 'customer', 'cash')),
    created_at timestamptz NOT NULL DEFAULT now(),
    payment_id uuid UNIQUE,
    paid_at timestamptz,
    FOREIGN KEY (install_id, staff_id) REFERENCES staff (install_id, id),
    CHECK ((payment_id IS NULL) = (paid_at IS NULL))
);

CREATE INDEX charges_by_install_created ON charges (install_id, created_at DESC);

-- +goose Down
DROP TABLE charges;
DROP TABLE services;
DROP TABLE staff;
