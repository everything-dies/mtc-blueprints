-- +goose Up
SET LOCAL ROLE service_contracts_owner;
CREATE TABLE public.partner_signatures (
    partner text NOT NULL,
    signature bytea NOT NULL,
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (partner, signature)
);
CREATE INDEX partner_signatures_expiry ON public.partner_signatures (expires_at);
GRANT INSERT, DELETE ON public.partner_signatures TO service_contracts_app;
GRANT SELECT (expires_at) ON public.partner_signatures TO service_contracts_app;
RESET ROLE;

-- +goose Down
SET LOCAL ROLE service_contracts_owner;
DROP TABLE public.partner_signatures;
RESET ROLE;
