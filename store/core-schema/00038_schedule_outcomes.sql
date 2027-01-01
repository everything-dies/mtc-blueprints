-- +goose Up
SET LOCAL ROLE service_contracts_owner;

ALTER TABLE public.schedule_state
    ADD COLUMN ran_total bigint NOT NULL DEFAULT 0 CHECK (ran_total >= 0),
    ADD COLUMN idle_total bigint NOT NULL DEFAULT 0 CHECK (idle_total >= 0),
    ADD COLUMN skipped_total bigint NOT NULL DEFAULT 0 CHECK (skipped_total >= 0),
    ADD COLUMN failed_total bigint NOT NULL DEFAULT 0 CHECK (failed_total >= 0);

RESET ROLE;

-- +goose Down
SET LOCAL ROLE service_contracts_owner;

ALTER TABLE public.schedule_state
    DROP COLUMN ran_total,
    DROP COLUMN idle_total,
    DROP COLUMN skipped_total,
    DROP COLUMN failed_total;

RESET ROLE;
