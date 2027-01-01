-- +goose Up
SET LOCAL ROLE service_contracts_owner;

CREATE TABLE public.tenants (
    id text PRIMARY KEY CHECK (id NOT IN ('', '*')),
    region text NOT NULL CHECK (region <> ''),
    name text NOT NULL,
    disabled boolean NOT NULL DEFAULT false
);
CREATE INDEX tenants_enabled_by_region ON public.tenants (region, id COLLATE "C") WHERE NOT disabled;
GRANT SELECT ON public.tenants TO service_contracts_app;

RESET ROLE;

-- +goose Down
DROP TABLE public.tenants;
