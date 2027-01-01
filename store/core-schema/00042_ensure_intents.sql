-- +goose Up
SET LOCAL ROLE service_contracts_owner;

CREATE TABLE public.ensure_intents (
    region text NOT NULL CHECK (region <> ''),
    feature text NOT NULL CHECK (feature <> ''),
    definition_hash text NOT NULL CHECK (definition_hash ~ '^[0-9a-f]{64}$'),
    action text NOT NULL CHECK (action <> ''),
    desired jsonb NOT NULL,
    state text NOT NULL DEFAULT 'open',
    outcome text,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    closed_at timestamptz,
    PRIMARY KEY (region, feature, definition_hash),
    CHECK ((state = 'open' AND outcome IS NULL AND closed_at IS NULL)
        OR (state = 'closed' AND outcome IS NOT NULL AND closed_at IS NOT NULL
            AND outcome IN ('accepted', 'same', 'refused', 'reconciled', 'unconfirmed')))
);
GRANT SELECT, INSERT, UPDATE, DELETE ON public.ensure_intents TO service_contracts_app;

RESET ROLE;

-- +goose Down
SET LOCAL ROLE service_contracts_owner;
DROP TABLE public.ensure_intents;
RESET ROLE;
