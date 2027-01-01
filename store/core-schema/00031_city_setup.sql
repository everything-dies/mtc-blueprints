-- +goose Up
SET LOCAL ROLE service_contracts_owner;
ALTER TABLE public.tenants ADD COLUMN version bigint NOT NULL DEFAULT 1;
GRANT INSERT ON public.tenants TO service_contracts_app;
RESET ROLE;

-- +goose Down
SET LOCAL ROLE service_contracts_owner;
REVOKE INSERT ON public.tenants FROM service_contracts_app;
ALTER TABLE public.tenants DROP COLUMN version;
RESET ROLE;
