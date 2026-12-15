-- +goose Up
ALTER TABLE charges DROP CONSTRAINT charges_check;
ALTER TABLE charges ADD CONSTRAINT charges_paid_check CHECK (
    (source = 'cash' AND payment_id IS NULL AND paid_at IS NOT NULL)
    OR
    (source <> 'cash' AND (payment_id IS NULL) = (paid_at IS NULL))
);

-- +goose Down
ALTER TABLE charges DROP CONSTRAINT charges_paid_check;
ALTER TABLE charges ADD CONSTRAINT charges_check CHECK ((payment_id IS NULL) = (paid_at IS NULL));
