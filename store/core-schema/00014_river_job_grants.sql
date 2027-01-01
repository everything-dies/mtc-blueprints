-- +goose Up
SET LOCAL ROLE service_contracts_owner;
GRANT SELECT, INSERT ON public.river_job TO service_contracts_app;
GRANT USAGE ON SEQUENCE public.river_job_id_seq TO service_contracts_app;
RESET ROLE;

-- +goose Down
REVOKE USAGE ON SEQUENCE public.river_job_id_seq FROM service_contracts_app;
REVOKE SELECT, INSERT ON public.river_job FROM service_contracts_app;
