-- +goose Up
SET LOCAL ROLE service_contracts_owner;

ALTER TABLE public.flow_runs ADD COLUMN partner text NOT NULL DEFAULT '';

ALTER TABLE public.ensure_intents
    ADD COLUMN tenant text NOT NULL DEFAULT '',
    DROP CONSTRAINT ensure_intents_pkey,
    ADD PRIMARY KEY (region, tenant, feature, definition_hash);

-- Like push attempts, regional intents use '' only for the regional session scope.
ALTER TABLE public.ensure_intents ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.ensure_intents FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_scope ON public.ensure_intents FOR SELECT
    USING (tenant = public.push_attempt_tenant() OR current_setting('app.tenant', true) = '*');
CREATE POLICY tenant_insert ON public.ensure_intents FOR INSERT
    WITH CHECK (tenant = public.push_attempt_tenant());
CREATE POLICY tenant_update ON public.ensure_intents FOR UPDATE
    USING (tenant = public.push_attempt_tenant())
    WITH CHECK (tenant = public.push_attempt_tenant());
CREATE POLICY tenant_delete ON public.ensure_intents FOR DELETE
    USING (tenant = public.push_attempt_tenant());

RESET ROLE;

-- +goose Down
SET LOCAL ROLE service_contracts_owner;

DROP POLICY tenant_delete ON public.ensure_intents;
DROP POLICY tenant_update ON public.ensure_intents;
DROP POLICY tenant_insert ON public.ensure_intents;
DROP POLICY tenant_scope ON public.ensure_intents;
ALTER TABLE public.ensure_intents NO FORCE ROW LEVEL SECURITY;
ALTER TABLE public.ensure_intents DISABLE ROW LEVEL SECURITY;

-- Restore uniqueness before dropping tenant so a collision aborts the rollback.
ALTER TABLE public.ensure_intents
    DROP CONSTRAINT ensure_intents_pkey,
    ADD PRIMARY KEY (region, feature, definition_hash);
ALTER TABLE public.ensure_intents DROP COLUMN tenant;

ALTER TABLE public.flow_runs DROP COLUMN partner;

RESET ROLE;
