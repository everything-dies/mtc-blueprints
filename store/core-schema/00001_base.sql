-- +goose Up
CREATE EXTENSION IF NOT EXISTS postgis WITH SCHEMA public;

-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'service_contracts_owner') THEN
        BEGIN
            CREATE ROLE service_contracts_owner NOLOGIN NOSUPERUSER NOBYPASSRLS;
        EXCEPTION WHEN duplicate_object OR unique_violation THEN
            NULL;
        END;
    END IF;
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'service_contracts_app') THEN
        BEGIN
            CREATE ROLE service_contracts_app NOLOGIN NOSUPERUSER NOBYPASSRLS;
        EXCEPTION WHEN duplicate_object OR unique_violation THEN
            NULL;
        END;
    END IF;
    IF EXISTS (
        SELECT FROM pg_roles
        WHERE rolname IN ('service_contracts_owner', 'service_contracts_app')
          AND (rolsuper OR rolbypassrls)
    ) THEN
        RAISE EXCEPTION 'service contract roles must obey row-level security';
    END IF;
    -- PostgreSQL 16+ grants ADMIN without SET to non-superuser CREATEROLE callers
    -- (such as Neon, RDS, or Cloud SQL owners). Grant SET so managed owners can
    -- transition into service_contracts_owner without manual pre-bootstrap SQL.
    IF NOT pg_has_role(current_user, 'service_contracts_owner', 'SET') THEN
        EXECUTE format('GRANT service_contracts_owner TO %I WITH SET TRUE', current_user);
    END IF;
END;
$$;
-- +goose StatementEnd

GRANT USAGE, CREATE ON SCHEMA public TO service_contracts_owner;
GRANT USAGE ON SCHEMA public TO service_contracts_app;
GRANT SELECT ON public.goose_db_version TO service_contracts_app;
SET LOCAL ROLE service_contracts_owner;

-- +goose StatementBegin
CREATE FUNCTION public.tenant_table(target regclass) RETURNS void
LANGUAGE plpgsql AS $$
BEGIN
    EXECUTE format('ALTER TABLE %s ADD CHECK (tenant NOT IN ('''', ''*''))', target);
    EXECUTE format('ALTER TABLE %s ENABLE ROW LEVEL SECURITY', target);
    EXECUTE format('ALTER TABLE %s FORCE ROW LEVEL SECURITY', target);
    EXECUTE format($policy$
        CREATE POLICY tenant_scope ON %s FOR SELECT
        USING (tenant = current_setting('app.tenant', true) OR current_setting('app.tenant', true) = '*')
    $policy$, target);
    EXECUTE format($policy$
        CREATE POLICY tenant_insert ON %s FOR INSERT
        WITH CHECK (tenant = current_setting('app.tenant', true) AND current_setting('app.tenant', true) NOT IN ('', '*'))
    $policy$, target);
    EXECUTE format($policy$
        CREATE POLICY tenant_update ON %s FOR UPDATE
        USING (tenant = current_setting('app.tenant', true) AND current_setting('app.tenant', true) NOT IN ('', '*'))
        WITH CHECK (tenant = current_setting('app.tenant', true) AND current_setting('app.tenant', true) NOT IN ('', '*'))
    $policy$, target);
    EXECUTE format($policy$
        CREATE POLICY tenant_delete ON %s FOR DELETE
        USING (tenant = current_setting('app.tenant', true) AND current_setting('app.tenant', true) NOT IN ('', '*'))
    $policy$, target);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %s TO service_contracts_app', target);
END;
$$;
-- +goose StatementEnd

REVOKE EXECUTE ON FUNCTION public.tenant_table(regclass) FROM PUBLIC;

CREATE TABLE public.documents (
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true),
    name text NOT NULL,
    key text NOT NULL,
    version bigint NOT NULL DEFAULT 1,
    doc jsonb NOT NULL,
    PRIMARY KEY (tenant, name, key)
);

SELECT public.tenant_table('public.documents');
RESET ROLE;

-- +goose Down
DROP TABLE public.documents;
DROP FUNCTION public.tenant_table(regclass);
REVOKE SELECT ON public.goose_db_version FROM service_contracts_app;
