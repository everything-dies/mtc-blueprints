-- +goose Up
SET LOCAL ROLE service_contracts_owner;

DROP FUNCTION public.reserve_tracked_capacity(text, text, text, integer);
ALTER TABLE public.tracked_capacity_slots DROP COLUMN waiting;

CREATE INDEX tracked_operations_active ON public.tracked_operations (region, feature)
WHERE state IN ('queued', 'running');

-- +goose StatementBegin
CREATE FUNCTION public.lock_tracked_capacity(capacity_id text, target_region text, target_feature text)
RETURNS TABLE (job_id bigint, job_queue text, state text)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public AS $$
DECLARE
    caller_tenant text := current_setting('app.tenant');
BEGIN
    INSERT INTO public.tracked_capacity_slots (id, region, feature)
    VALUES (capacity_id, target_region, target_feature)
    ON CONFLICT (id) DO NOTHING;
    PERFORM 1 FROM public.tracked_capacity_slots WHERE id = capacity_id FOR UPDATE;

    PERFORM set_config('app.tenant', '*', true);
    RETURN QUERY SELECT op.job_id, op.job_queue, op.state FROM public.tracked_operations AS op
    WHERE op.region = target_region AND op.feature = target_feature AND op.state IN ('queued', 'running');
    PERFORM set_config('app.tenant', caller_tenant, true);
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION public.lock_tracked_capacity(text, text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.lock_tracked_capacity(text, text, text) TO service_contracts_app;
RESET ROLE;

-- +goose Down
SET LOCAL ROLE service_contracts_owner;
DROP FUNCTION public.lock_tracked_capacity(text, text, text);
DROP INDEX public.tracked_operations_active;

ALTER TABLE public.tracked_capacity_slots ADD COLUMN waiting integer NOT NULL DEFAULT 0 CHECK (waiting >= 0);
SELECT set_config('app.tenant', '*', true);
UPDATE public.tracked_capacity_slots AS slot SET waiting = queued.total
FROM (
    SELECT region, feature, count(*)::integer AS total
    FROM public.tracked_operations WHERE state = 'queued'
    GROUP BY region, feature
) AS queued
WHERE slot.region = queued.region AND slot.feature = queued.feature;
ALTER TABLE public.tracked_capacity_slots ALTER COLUMN waiting DROP DEFAULT;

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
RESET ROLE;
