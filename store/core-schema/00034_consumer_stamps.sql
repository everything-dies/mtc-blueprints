-- +goose Up
SET LOCAL ROLE service_contracts_owner;

CREATE TABLE public.consumer_stamps (
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true),
    consumer text NOT NULL,
    key text NOT NULL CHECK (key <> ''),
    stamped_at timestamptz NOT NULL,
    PRIMARY KEY (tenant, consumer, key)
);
SELECT public.tenant_table('public.consumer_stamps');
REVOKE DELETE ON public.consumer_stamps FROM service_contracts_app;

RESET ROLE;

-- +goose Down
SET LOCAL ROLE service_contracts_owner;
DROP TABLE public.consumer_stamps;
RESET ROLE;
