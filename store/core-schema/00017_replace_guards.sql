-- +goose Up
SET LOCAL ROLE service_contracts_owner;

CREATE TABLE public.replace_guards (
    scope text[] PRIMARY KEY
);
GRANT SELECT, INSERT, UPDATE ON public.replace_guards TO service_contracts_app;

RESET ROLE;

-- +goose Down
DROP TABLE public.replace_guards;
