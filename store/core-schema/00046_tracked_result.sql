-- +goose Up
SET LOCAL ROLE service_contracts_owner;
ALTER TABLE public.tracked_operations ADD COLUMN result jsonb;
RESET ROLE;

-- +goose Down
SET LOCAL ROLE service_contracts_owner;
ALTER TABLE public.tracked_operations DROP COLUMN result;
RESET ROLE;
