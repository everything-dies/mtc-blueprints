-- +goose Up
SET LOCAL ROLE service_contracts_owner;
ALTER TABLE public.outbox_deliveries
    ADD COLUMN created_at timestamptz,
    ADD COLUMN alerted_at timestamptz;
ALTER TABLE public.outbox_deliveries ALTER COLUMN created_at SET DEFAULT statement_timestamp();
CREATE INDEX outbox_upkeep_events ON public.outbox_messages (region, tenant, created_at, id);
RESET ROLE;

-- +goose Down
SET LOCAL ROLE service_contracts_owner;
DROP INDEX public.outbox_upkeep_events;
ALTER TABLE public.outbox_deliveries DROP COLUMN alerted_at, DROP COLUMN created_at;
RESET ROLE;
