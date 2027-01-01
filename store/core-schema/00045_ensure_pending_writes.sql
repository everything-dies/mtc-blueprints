-- +goose Up
SET LOCAL ROLE service_contracts_owner;

-- An existing open intent represents at least one unresolved outside write.
ALTER TABLE public.ensure_intents
    ADD COLUMN pending_writes integer NOT NULL DEFAULT 1 CHECK (pending_writes >= 0);

RESET ROLE;

-- +goose Down
SET LOCAL ROLE service_contracts_owner;

ALTER TABLE public.ensure_intents DROP COLUMN pending_writes;

RESET ROLE;
