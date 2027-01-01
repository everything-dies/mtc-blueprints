-- +goose Up
SET LOCAL ROLE service_contracts_owner;
ALTER TABLE public.outbox_deliveries
    ADD COLUMN attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    ADD COLUMN updated_at timestamptz;
ALTER TABLE public.outbox_deliveries ALTER COLUMN updated_at SET DEFAULT statement_timestamp();
RESET ROLE;

-- +goose Down
SET LOCAL ROLE service_contracts_owner;
ALTER TABLE public.outbox_deliveries DROP COLUMN updated_at, DROP COLUMN attempts;
RESET ROLE;
