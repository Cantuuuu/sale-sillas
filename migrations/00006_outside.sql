-- +goose Up
-- A charge the business closed as paid outside SALE: counted like cash, but it is not a note the owner wrote.
ALTER TABLE charges DROP CONSTRAINT charges_source_check;
ALTER TABLE charges ADD CONSTRAINT charges_source_check CHECK (source IN ('team', 'customer', 'cash', 'outside'));
ALTER TABLE charges DROP CONSTRAINT charges_paid_check;
ALTER TABLE charges ADD CONSTRAINT charges_paid_check CHECK (
    (source IN ('cash', 'outside') AND payment_id IS NULL AND paid_at IS NOT NULL)
    OR
    (source NOT IN ('cash', 'outside') AND (payment_id IS NULL) = (paid_at IS NULL))
);

-- +goose Down
UPDATE charges SET source = 'cash' WHERE source = 'outside';
ALTER TABLE charges DROP CONSTRAINT charges_paid_check;
ALTER TABLE charges ADD CONSTRAINT charges_paid_check CHECK (
    (source = 'cash' AND payment_id IS NULL AND paid_at IS NOT NULL)
    OR
    (source <> 'cash' AND (payment_id IS NULL) = (paid_at IS NULL))
);
ALTER TABLE charges DROP CONSTRAINT charges_source_check;
ALTER TABLE charges ADD CONSTRAINT charges_source_check CHECK (source IN ('team', 'customer', 'cash'));
