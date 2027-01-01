-- +goose Up
SET LOCAL ROLE service_contracts_owner;
CREATE TABLE public.agent_credentials (
    id text PRIMARY KEY CHECK (btrim(id) <> ''),
    owner_id text NOT NULL CHECK (btrim(owner_id) <> ''),
    default_tenant text NOT NULL DEFAULT '',
    roles text[] NOT NULL DEFAULT '{}',
    grants jsonb NOT NULL DEFAULT '{}'::jsonb,
    features text[] NOT NULL DEFAULT '{}',
    active boolean NOT NULL DEFAULT true,
    updated_at timestamptz NOT NULL DEFAULT now()
);
GRANT SELECT, INSERT, UPDATE ON public.agent_credentials TO service_contracts_app;
RESET ROLE;

-- +goose Down
SET LOCAL ROLE service_contracts_owner;
DROP TABLE public.agent_credentials;
RESET ROLE;
