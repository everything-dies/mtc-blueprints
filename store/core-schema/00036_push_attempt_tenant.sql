-- +goose Up
SET LOCAL ROLE service_contracts_owner;
ALTER TABLE public.push_attempts ADD COLUMN tenant text NOT NULL DEFAULT '';
ALTER TABLE public.push_attempts DROP CONSTRAINT push_attempts_pkey;
ALTER TABLE public.push_attempts ADD PRIMARY KEY (tenant, topic, message_id);

ALTER TABLE public.push_attempts ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.push_attempts FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
CREATE FUNCTION public.push_attempt_tenant() RETURNS text
LANGUAGE sql STABLE SET search_path = pg_catalog AS $$
    SELECT CASE current_setting('app.tenant', true)
        WHEN E'\x1fregional' THEN ''
        ELSE NULLIF(NULLIF(current_setting('app.tenant', true), ''), '*')
    END
$$;
-- +goose StatementEnd

CREATE POLICY tenant_scope ON public.push_attempts FOR SELECT
    USING (tenant = public.push_attempt_tenant() OR current_setting('app.tenant', true) = '*'
        OR current_user = 'service_contracts_owner');
CREATE POLICY tenant_insert ON public.push_attempts FOR INSERT
    WITH CHECK (tenant = public.push_attempt_tenant());
CREATE POLICY tenant_update ON public.push_attempts FOR UPDATE
    USING (tenant = public.push_attempt_tenant())
    WITH CHECK (tenant = public.push_attempt_tenant());
CREATE POLICY tenant_delete ON public.push_attempts FOR DELETE
    USING (tenant = public.push_attempt_tenant() OR (
        current_user = 'service_contracts_owner' AND updated_at < statement_timestamp() - interval '7 days'
    ));

-- +goose StatementBegin
CREATE FUNCTION public.prune_push_attempts() RETURNS void
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $$
    DELETE FROM public.push_attempts WHERE updated_at < statement_timestamp() - interval '7 days'
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION public.prune_push_attempts() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.prune_push_attempts() TO service_contracts_app;
RESET ROLE;

-- +goose Down
-- Operator note: a rollback followed by a new Up gives each attempt count the tenant '' (the regional
-- scope). A city does not see its earlier count then, and its attempt limit starts again from zero.
SET LOCAL ROLE service_contracts_owner;
LOCK TABLE public.push_attempts IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
DECLARE
    collisions bigint;
BEGIN
    SELECT count(*) INTO collisions FROM (
        SELECT 1 FROM public.push_attempts GROUP BY topic, message_id HAVING count(*) > 1
    ) AS shared;
    IF collisions > 0 THEN
        RAISE EXCEPTION 'cannot roll back 00036: % topic and delivery id pairs in push_attempts have attempt counts in more than one city; the old key holds one count for each pair', collisions
            USING ERRCODE = 'unique_violation';
    END IF;
END
$$;
-- +goose StatementEnd
DROP FUNCTION public.prune_push_attempts();
DROP POLICY tenant_delete ON public.push_attempts;
DROP POLICY tenant_update ON public.push_attempts;
DROP POLICY tenant_insert ON public.push_attempts;
DROP POLICY tenant_scope ON public.push_attempts;
DROP FUNCTION public.push_attempt_tenant();
ALTER TABLE public.push_attempts NO FORCE ROW LEVEL SECURITY;
ALTER TABLE public.push_attempts DISABLE ROW LEVEL SECURITY;
ALTER TABLE public.push_attempts DROP CONSTRAINT push_attempts_pkey;
ALTER TABLE public.push_attempts DROP COLUMN tenant;
ALTER TABLE public.push_attempts ADD PRIMARY KEY (topic, message_id);
RESET ROLE;
