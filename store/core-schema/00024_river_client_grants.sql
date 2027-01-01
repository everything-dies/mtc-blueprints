-- +goose Up
SET LOCAL ROLE service_contracts_owner;
GRANT UPDATE, DELETE ON public.river_job TO service_contracts_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON public.river_leader TO service_contracts_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON public.river_queue TO service_contracts_app;
RESET ROLE;

-- +goose Down
SET LOCAL ROLE service_contracts_owner;
REVOKE UPDATE, DELETE ON public.river_job FROM service_contracts_app;
REVOKE SELECT, INSERT, UPDATE, DELETE ON public.river_leader FROM service_contracts_app;
REVOKE SELECT, INSERT, UPDATE, DELETE ON public.river_queue FROM service_contracts_app;
RESET ROLE;
