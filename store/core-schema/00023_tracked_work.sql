-- +goose Up
SET LOCAL ROLE service_contracts_owner;

CREATE TABLE public.tracked_operations (
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true),
    id text NOT NULL,
    version bigint NOT NULL DEFAULT 1,
    feature text NOT NULL,
    region text NOT NULL,
    principal text NOT NULL,
    trace_id text NOT NULL,
    input jsonb NOT NULL,
    job_id bigint NOT NULL,
    job_queue text NOT NULL,
    state text NOT NULL CHECK (state IN ('queued', 'running', 'succeeded', 'failed')),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    accepted_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    finished_at timestamptz,
    failure_code text,
    PRIMARY KEY (tenant, id)
);
SELECT public.tenant_table('public.tracked_operations');

CREATE TABLE public.tracked_capacity_slots (
    id text PRIMARY KEY,
    version bigint NOT NULL DEFAULT 1,
    region text NOT NULL,
    feature text NOT NULL,
    waiting integer NOT NULL CHECK (waiting >= 0)
);

-- +goose StatementBegin
CREATE FUNCTION public.reserve_tracked_capacity(capacity_id text, target_region text, target_feature text, limit_count integer)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public AS $$
BEGIN
    INSERT INTO public.tracked_capacity_slots (id, region, feature, waiting) VALUES (capacity_id, target_region, target_feature, 1)
    ON CONFLICT (id) DO UPDATE SET waiting = tracked_capacity_slots.waiting + 1
    WHERE tracked_capacity_slots.waiting < limit_count;
    RETURN FOUND;
END;
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION public.reserve_tracked_capacity(text, text, text, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.reserve_tracked_capacity(text, text, text, integer) TO service_contracts_app;
REVOKE ALL ON public.tracked_capacity_slots FROM PUBLIC, service_contracts_app;
RESET ROLE;

-- +goose Down
-- +goose StatementBegin
DROP FUNCTION public.reserve_tracked_capacity(text, text, text, integer);
-- +goose StatementEnd
DROP TABLE public.tracked_capacity_slots;
DROP TABLE public.tracked_operations;
