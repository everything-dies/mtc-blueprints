-- +goose Up
SET LOCAL lock_timeout = '5s';
SET LOCAL ROLE service_contracts_owner;

CREATE TABLE public.agent_boards (
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true) CHECK (tenant <> ''),
    id text NOT NULL,
    topic text NOT NULL,
    max_posts integer NOT NULL CHECK (max_posts > 0),
    post_count integer NOT NULL DEFAULT 0 CHECK (post_count >= 0),
    status text NOT NULL DEFAULT 'open',
    version bigint NOT NULL DEFAULT 1,
    PRIMARY KEY (tenant, id)
);

CREATE TABLE public.agent_board_posts (
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true) CHECK (tenant <> ''),
    id text NOT NULL,
    board_id text NOT NULL,
    seq integer NOT NULL,
    agent_id text NOT NULL,
    owner_id text NOT NULL DEFAULT '',
    kind text NOT NULL,
    body text NOT NULL,
    consolidated boolean NOT NULL DEFAULT false,
    version bigint NOT NULL DEFAULT 1,
    PRIMARY KEY (tenant, id),
    UNIQUE (tenant, board_id, seq)
);

CREATE INDEX idx_agent_board_posts_board_unconsolidated ON public.agent_board_posts (tenant, board_id, consolidated, seq);

CREATE TABLE public.agent_memory_chunks (
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true) CHECK (tenant <> ''),
    id text NOT NULL,
    board_id text NOT NULL,
    title text NOT NULL,
    content text NOT NULL,
    embedding real[] NOT NULL,
    search_tsv tsvector GENERATED ALWAYS AS (to_tsvector('simple', title || ' ' || content)) STORED,
    version bigint NOT NULL DEFAULT 1,
    PRIMARY KEY (tenant, id)
);

CREATE INDEX idx_agent_memory_chunks_tsv ON public.agent_memory_chunks USING GIN (search_tsv);
CREATE INDEX idx_agent_memory_chunks_board ON public.agent_memory_chunks (tenant, board_id);

CREATE TABLE public.fanout_runs (
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true) CHECK (tenant <> ''),
    id text NOT NULL,
    expected_count integer NOT NULL CHECK (expected_count > 0),
    completed_count integer NOT NULL DEFAULT 0 CHECK (completed_count >= 0),
    status text NOT NULL DEFAULT 'running',
    version bigint NOT NULL DEFAULT 1,
    PRIMARY KEY (tenant, id)
);

CREATE TABLE public.fanout_items (
    tenant text NOT NULL DEFAULT current_setting('app.tenant', true) CHECK (tenant <> ''),
    id text NOT NULL,
    run_id text NOT NULL,
    item_key text NOT NULL,
    worker_agent_id text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'pending',
    result_json text NOT NULL DEFAULT '{}',
    version bigint NOT NULL DEFAULT 1,
    PRIMARY KEY (tenant, id),
    UNIQUE (tenant, run_id, item_key)
);

CREATE INDEX idx_fanout_items_run ON public.fanout_items (tenant, run_id);

SELECT public.tenant_table('public.agent_boards');
ALTER TABLE public.agent_boards FORCE ROW LEVEL SECURITY;

SELECT public.tenant_table('public.agent_board_posts');
ALTER TABLE public.agent_board_posts FORCE ROW LEVEL SECURITY;

SELECT public.tenant_table('public.agent_memory_chunks');
ALTER TABLE public.agent_memory_chunks FORCE ROW LEVEL SECURITY;

SELECT public.tenant_table('public.fanout_runs');
ALTER TABLE public.fanout_runs FORCE ROW LEVEL SECURITY;

SELECT public.tenant_table('public.fanout_items');
ALTER TABLE public.fanout_items FORCE ROW LEVEL SECURITY;

RESET ROLE;

-- +goose Down
SET LOCAL lock_timeout = '5s';
SET LOCAL ROLE service_contracts_owner;

DROP TABLE public.fanout_items;
DROP TABLE public.fanout_runs;
DROP TABLE public.agent_memory_chunks;
DROP TABLE public.agent_board_posts;
DROP TABLE public.agent_boards;

RESET ROLE;
