-- +goose Up
SET LOCAL ROLE service_contracts_owner;
CREATE TABLE public.access_audit (
    id text PRIMARY KEY,
    occurred_at timestamptz NOT NULL DEFAULT now(),
    scope_tenant text NOT NULL DEFAULT '',
    actor text NOT NULL,
    agent_id text NOT NULL DEFAULT '',
    owner_id text NOT NULL DEFAULT '',
    feature text NOT NULL,
    action text NOT NULL,
    target text NOT NULL DEFAULT '',
    resource_version bigint NOT NULL DEFAULT 0,
    purpose text NOT NULL DEFAULT '',
    policy text NOT NULL DEFAULT '',
    grant_ref text NOT NULL DEFAULT '',
    decision text NOT NULL CHECK (decision IN ('allow','deny')),
    trace_id text NOT NULL DEFAULT '',
    safe_meta jsonb NOT NULL DEFAULT '{}'::jsonb
);
GRANT SELECT, INSERT ON public.access_audit TO service_contracts_app;
RESET ROLE;

-- +goose Down
SET LOCAL ROLE service_contracts_owner;
DROP TABLE public.access_audit;
RESET ROLE;
