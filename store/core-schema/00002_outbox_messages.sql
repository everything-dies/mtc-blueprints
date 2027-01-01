-- +goose Up
SET LOCAL ROLE service_contracts_owner;

CREATE TABLE public.outbox_messages (
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true),
    id text NOT NULL,
    topic text NOT NULL,
    body jsonb,
    trace_id text NOT NULL,
    attempt integer NOT NULL,
    PRIMARY KEY (tenant, id)
);

SELECT public.tenant_table('public.outbox_messages');
RESET ROLE;

-- +goose Down
DROP TABLE public.outbox_messages;
