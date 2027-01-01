-- +goose Up
SET LOCAL ROLE service_contracts_owner;

ALTER TABLE public.tenants ADD CONSTRAINT tenants_regional_storage_reserved
    CHECK (id <> (chr(31) || 'regional'));
ALTER TABLE public.schedule_state
    ADD COLUMN sweep_after text,
    DROP CONSTRAINT schedule_state_check,
    ADD CONSTRAINT schedule_state_scope CHECK (
        (tenant IN ('regional', chr(31) || 'regional') AND tenant_scope = '') OR tenant = tenant_scope
    );

RESET ROLE;

-- +goose Down
SET LOCAL ROLE service_contracts_owner;

ALTER TABLE public.schedule_state
    DROP COLUMN sweep_after,
    DROP CONSTRAINT schedule_state_scope,
    ADD CONSTRAINT schedule_state_check CHECK (
        (tenant = 'regional' AND tenant_scope = '') OR tenant = tenant_scope
    );
ALTER TABLE public.tenants DROP CONSTRAINT tenants_regional_storage_reserved;

RESET ROLE;
