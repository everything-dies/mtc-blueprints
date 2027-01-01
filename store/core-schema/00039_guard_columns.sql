-- +goose Up
SET LOCAL ROLE service_contracts_owner;

-- +goose StatementBegin
CREATE FUNCTION public.enforce_guarded_columns() RETURNS trigger
LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
DECLARE
    column_name text;
    changed boolean;
BEGIN
    IF TG_OP = 'UPDATE' THEN
        changed := NEW.tenant IS DISTINCT FROM OLD.tenant OR NEW.id IS DISTINCT FROM OLD.id;
        FOREACH column_name IN ARRAY TG_ARGV LOOP
            EXIT WHEN changed;
            EXECUTE format('SELECT ($1).%1$I IS DISTINCT FROM ($2).%1$I', column_name)
                INTO changed USING OLD, NEW;
        END LOOP;
        IF NOT changed THEN
            RETURN NEW;
        END IF;
    END IF;

    IF EXISTS (SELECT FROM public.flow_guards
               WHERE tenant = OLD.tenant AND row_table = TG_TABLE_NAME AND row_id = OLD.id) THEN
        RAISE EXCEPTION USING ERRCODE = 'SC409', MESSAGE = 'row is guarded by an open flow';
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION public.guard_columns(target regclass, columns text[]) RETURNS void
LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
DECLARE
    column_name text;
BEGIN
    IF coalesce(cardinality(columns), 0) = 0 THEN
        RAISE EXCEPTION 'guard_columns requires at least one column';
    END IF;
    -- The trigger finds the guard with the tenant and the ID of the row.
    FOREACH column_name IN ARRAY ARRAY['tenant', 'id'] || columns LOOP
        IF NOT EXISTS (SELECT FROM pg_attribute
                       WHERE attrelid = target AND attname::text = column_name AND attnum > 0 AND NOT attisdropped) THEN
            RAISE EXCEPTION 'guard_columns: unknown column % on %', column_name, target;
        END IF;
    END LOOP;
    -- A later call for the same table replaces its list of columns.
    EXECUTE format('CREATE OR REPLACE TRIGGER guard_columns BEFORE UPDATE OR DELETE ON %s
                    FOR EACH ROW EXECUTE FUNCTION public.enforce_guarded_columns(%s)',
                   target, (SELECT string_agg(quote_literal(name), ', ') FROM unnest(columns) AS name));
END;
$$;
-- +goose StatementEnd

REVOKE EXECUTE ON FUNCTION public.guard_columns(regclass, text[]) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.enforce_guarded_columns() FROM PUBLIC;
RESET ROLE;

-- +goose Down
SET LOCAL ROLE service_contracts_owner;
DROP FUNCTION public.guard_columns(regclass, text[]);
DROP FUNCTION public.enforce_guarded_columns();
RESET ROLE;
