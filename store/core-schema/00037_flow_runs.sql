-- +goose Up
SET LOCAL ROLE service_contracts_owner;

CREATE TABLE public.flow_runs (
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true),
    id text NOT NULL,
    version bigint NOT NULL DEFAULT 1,
    feature text NOT NULL,
    region text NOT NULL,
    request_key text NOT NULL,
    principal text NOT NULL,
    trace_id text NOT NULL,
    job_id bigint NOT NULL DEFAULT 0,
    job_queue text NOT NULL DEFAULT '',
    state text NOT NULL CHECK (state IN ('pending', 'running', 'ready', 'completed', 'applied', 'discarded', 'failed', 'timed_out')),
    state_version integer NOT NULL,
    state_data jsonb NOT NULL,
    result jsonb,
    failure_code text,
    completion_hash bytea,
    delivery_id text NOT NULL DEFAULT '',
    accepted_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    finished_at timestamptz,
    expires_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant, id)
);
SELECT public.tenant_table('public.flow_runs');

CREATE INDEX flow_runs_open ON public.flow_runs (tenant, feature, state, expires_at, id)
    WHERE state IN ('pending', 'running', 'ready');
CREATE INDEX flow_runs_delivery ON public.flow_runs (tenant, delivery_id) WHERE delivery_id <> '';
CREATE INDEX flow_runs_ended ON public.flow_runs (tenant, feature, finished_at) WHERE finished_at IS NOT NULL;

CREATE TABLE public.flow_guards (
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true),
    row_table text NOT NULL,
    row_id text NOT NULL,
    run_id text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant, row_table, row_id),
    -- A submission saves the guard before the run, so the check waits for the commit.
    FOREIGN KEY (tenant, run_id) REFERENCES public.flow_runs (tenant, id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED
);
SELECT public.tenant_table('public.flow_guards');
CREATE INDEX flow_guards_run ON public.flow_guards (tenant, run_id);

CREATE TABLE public.flow_run_tenants (
    run_id text PRIMARY KEY,
    city text NOT NULL CHECK (city NOT IN ('', '*')),
    feature text NOT NULL,
    region text NOT NULL
);
GRANT SELECT, INSERT, DELETE ON public.flow_run_tenants TO service_contracts_app;
RESET ROLE;

-- +goose Down
SET LOCAL ROLE service_contracts_owner;
DROP TABLE public.flow_run_tenants;
DROP TABLE public.flow_guards;
DROP TABLE public.flow_runs;
RESET ROLE;
