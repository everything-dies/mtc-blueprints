-- +goose Up
SET LOCAL ROLE service_contracts_owner;

ALTER TABLE public.tenants ADD CONSTRAINT tenants_schedule_scope_reserved
    CHECK (id <> '__service_contracts_regional_schedule__');

CREATE TABLE public.schedule_state (
    region text NOT NULL CHECK (region <> ''),
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true),
    id text NOT NULL,
    version bigint NOT NULL DEFAULT 1,
    tenant_scope text NOT NULL DEFAULT '',
    job_name text NOT NULL CHECK (job_name <> ''),
    last_scheduled_at timestamptz,
    owner_token bigint NOT NULL DEFAULT 0 CHECK (owner_token >= 0),
    acquired_at timestamptz,
    min_until timestamptz,
    locked_until timestamptz,
    last_outcome text NOT NULL DEFAULT '',
    ticks_total bigint NOT NULL DEFAULT 0 CHECK (ticks_total >= 0),
    started_total bigint NOT NULL DEFAULT 0 CHECK (started_total >= 0),
    busy_total bigint NOT NULL DEFAULT 0 CHECK (busy_total >= 0),
    PRIMARY KEY (tenant, id),
    UNIQUE (tenant, region, tenant_scope, job_name),
    CHECK ((tenant = 'regional' AND tenant_scope = '') OR tenant = tenant_scope),
    CHECK (tenant NOT IN ('', '*'))
);

ALTER TABLE public.schedule_state ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.schedule_state FORCE ROW LEVEL SECURITY;
SELECT public.tenant_table('public.schedule_state');
GRANT SELECT, INSERT, UPDATE, DELETE ON public.schedule_state TO service_contracts_app;

RESET ROLE;

-- +goose Down
DROP TABLE public.schedule_state;
ALTER TABLE public.tenants DROP CONSTRAINT tenants_schedule_scope_reserved;
