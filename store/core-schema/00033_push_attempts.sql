-- +goose Up
SET LOCAL ROLE service_contracts_owner;
CREATE TABLE public.push_attempts (
    topic text NOT NULL,
    message_id text NOT NULL,
    failures bigint NOT NULL CHECK (failures > 0),
    updated_at timestamptz NOT NULL,
    PRIMARY KEY (topic, message_id)
);
CREATE INDEX push_attempts_updated_at ON public.push_attempts (updated_at);
GRANT SELECT, INSERT, UPDATE, DELETE ON public.push_attempts TO service_contracts_app;
RESET ROLE;

-- +goose Down
SET LOCAL ROLE service_contracts_owner;
DROP TABLE public.push_attempts;
RESET ROLE;
