-- +goose Up
SET LOCAL ROLE service_contracts_owner;

ALTER TABLE public.outbox_messages
    ADD COLUMN region text NOT NULL DEFAULT '',
    ADD COLUMN body_bytes bytea,
    ADD COLUMN created_at timestamptz NOT NULL DEFAULT now();

CREATE TABLE public.outbox_deliveries (
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true),
    id text NOT NULL,
    message_id text NOT NULL,
    sink text NOT NULL CHECK (sink <> ''),
    replay_number integer NOT NULL DEFAULT 0 CHECK (replay_number >= 0),
    job_id bigint NOT NULL CHECK (job_id > 0),
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'sent', 'failed')),
    PRIMARY KEY (tenant, id),
    UNIQUE (tenant, message_id, sink, replay_number),
    FOREIGN KEY (tenant, message_id) REFERENCES public.outbox_messages (tenant, id)
);

SELECT public.tenant_table('public.outbox_deliveries');
RESET ROLE;

-- +goose Down
SET LOCAL ROLE service_contracts_owner;
DROP TABLE public.outbox_deliveries;
ALTER TABLE public.outbox_messages DROP COLUMN created_at, DROP COLUMN body_bytes, DROP COLUMN region;
RESET ROLE;
