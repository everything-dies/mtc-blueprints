-- +goose Up

SET LOCAL ROLE service_contracts_owner;

CREATE TABLE public.post_like_buckets (
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true),
    id text NOT NULL,
    post_id text NOT NULL,
    bucket integer NOT NULL DEFAULT 0,
    delta bigint NOT NULL DEFAULT 0,
    version bigint NOT NULL DEFAULT 1,
    PRIMARY KEY (tenant, id),
    UNIQUE (tenant, post_id, bucket)
);
SELECT public.tenant_table('public.post_like_buckets');
ALTER TABLE public.post_like_buckets FORCE ROW LEVEL SECURITY;

CREATE TABLE public.chat_read_cursors (
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true),
    id text NOT NULL,
    conversation_id text NOT NULL,
    participant_id text NOT NULL,
    last_read_seq bigint NOT NULL DEFAULT 0,
    version bigint NOT NULL DEFAULT 1,
    PRIMARY KEY (tenant, id)
);
SELECT public.tenant_table('public.chat_read_cursors');
ALTER TABLE public.chat_read_cursors FORCE ROW LEVEL SECURITY;

CREATE TABLE public.playback_checkpoints (
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true),
    id text NOT NULL,
    profile_id text NOT NULL,
    media_id text NOT NULL,
    position_sec bigint NOT NULL DEFAULT 0,
    updated_ms bigint NOT NULL DEFAULT 0,
    version bigint NOT NULL DEFAULT 1,
    PRIMARY KEY (tenant, id)
);
SELECT public.tenant_table('public.playback_checkpoints');
ALTER TABLE public.playback_checkpoints FORCE ROW LEVEL SECURITY;

CREATE TABLE public.reservations (
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true),
    id text NOT NULL,
    listing_id text NOT NULL,
    guest_id text NOT NULL,
    check_in date NOT NULL,
    check_out date NOT NULL,
    status text NOT NULL DEFAULT 'held',
    version bigint NOT NULL DEFAULT 1,
    PRIMARY KEY (tenant, id)
);
SELECT public.tenant_table('public.reservations');
ALTER TABLE public.reservations FORCE ROW LEVEL SECURITY;

CREATE TABLE public.prompt_completions (
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true),
    id text NOT NULL,
    prompt_text text NOT NULL,
    model_name text NOT NULL,
    response_text text NOT NULL,
    version bigint NOT NULL DEFAULT 1,
    PRIMARY KEY (tenant, id)
);
SELECT public.tenant_table('public.prompt_completions');
ALTER TABLE public.prompt_completions FORCE ROW LEVEL SECURITY;

CREATE TABLE public.driver_locations (
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true),
    id text NOT NULL,
    lon double precision NOT NULL,
    lat double precision NOT NULL,
    updated_ms bigint NOT NULL DEFAULT 0,
    version bigint NOT NULL DEFAULT 1,
    PRIMARY KEY (tenant, id)
);
SELECT public.tenant_table('public.driver_locations');
ALTER TABLE public.driver_locations FORCE ROW LEVEL SECURITY;

CREATE TABLE public.sync_files (
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true),
    id text NOT NULL,
    file_path text NOT NULL,
    object_key text NOT NULL,
    expected_sha256 text NOT NULL,
    actual_sha256 text NOT NULL DEFAULT '',
    size_bytes bigint NOT NULL DEFAULT 0,
    status text NOT NULL DEFAULT 'pending',
    version bigint NOT NULL DEFAULT 1,
    PRIMARY KEY (tenant, id)
);
SELECT public.tenant_table('public.sync_files');
ALTER TABLE public.sync_files FORCE ROW LEVEL SECURITY;

CREATE TABLE public.catalog_terms (
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true),
    id text NOT NULL,
    term text NOT NULL,
    weight integer NOT NULL DEFAULT 1,
    version bigint NOT NULL DEFAULT 1,
    PRIMARY KEY (tenant, id)
);
SELECT public.tenant_table('public.catalog_terms');
ALTER TABLE public.catalog_terms FORCE ROW LEVEL SECURITY;

CREATE TABLE public.video_assets (
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true),
    id text NOT NULL,
    title text NOT NULL,
    raw_object_key text NOT NULL,
    manifest_key text NOT NULL DEFAULT '',
    renditions_json text NOT NULL DEFAULT '[]',
    status text NOT NULL DEFAULT 'uploaded',
    version bigint NOT NULL DEFAULT 1,
    PRIMARY KEY (tenant, id)
);
SELECT public.tenant_table('public.video_assets');
ALTER TABLE public.video_assets FORCE ROW LEVEL SECURITY;

RESET ROLE;

-- +goose Down
DROP TABLE public.video_assets;
DROP TABLE public.catalog_terms;
DROP TABLE public.sync_files;
DROP TABLE public.driver_locations;
DROP TABLE public.prompt_completions;
DROP TABLE public.reservations;
DROP TABLE public.playback_checkpoints;
DROP TABLE public.chat_read_cursors;
DROP TABLE public.post_like_buckets;
