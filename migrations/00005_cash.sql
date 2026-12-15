-- +goose Up
ALTER TABLE charges DROP CONSTRAINT charges_check;
ALTER TABLE charges ADD CONSTRAINT charges_paid_check CHECK (
    (source = 'cash' AND payment_id IS NULL AND paid_at IS NOT NULL)
    OR
    (source <> 'cash' AND (payment_id IS NULL) = (paid_at IS NULL))
);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM charges WHERE source = 'cash') THEN
        RAISE EXCEPTION 'charges has cash notes; delete them before rolling back';
    END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE charges DROP CONSTRAINT charges_paid_check;
ALTER TABLE charges ADD CONSTRAINT charges_check CHECK ((payment_id IS NULL) = (paid_at IS NULL));
