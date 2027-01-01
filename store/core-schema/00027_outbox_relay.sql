-- +goose Up
SET LOCAL ROLE service_contracts_owner;
ALTER TABLE public.outbox_deliveries ADD COLUMN error_code text NOT NULL DEFAULT ''
    CHECK (error_code IN ('', 'refused', 'exhausted'));
CREATE INDEX outbox_delivery_job ON public.outbox_deliveries (job_id);
RESET ROLE;

-- +goose Down
SET LOCAL ROLE service_contracts_owner;
DROP INDEX public.outbox_delivery_job;
ALTER TABLE public.outbox_deliveries DROP COLUMN error_code;
RESET ROLE;
