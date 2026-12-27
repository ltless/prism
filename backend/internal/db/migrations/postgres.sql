-- PostgreSQL schema for prism
-- Merged from global.sql + tenant.sql (single-DB architecture with user_id tenancy)

-- ===== MIGRATION LEDGER =====
-- This file is re-executed on every startup, so one-shot data fixes must be
-- guarded: an unguarded `UPDATE users SET storage_limit = NULL WHERE
-- storage_limit = 0` here would silently undo an admin's deliberate
-- storage_limit = 0 on the next restart.
-- ponytail: a ledger row per data fix is enough while every change is
-- idempotent DDL. Split into numbered files + a transactional runner with
-- pg_advisory_lock when the first non-idempotent change (rename column, alter
-- type, backfill) lands.
CREATE TABLE IF NOT EXISTS schema_migrations (
    name       TEXT PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Baseline: a database that already has `users` predates this ledger, so any
-- pre-ledger data fix already ran (or was intentionally skipped) and must not
-- be replayed. Fresh databases are left unmarked and get the fix below.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_tables WHERE schemaname = current_schema() AND tablename = 'users') THEN
        INSERT INTO schema_migrations (name) VALUES ('f6_storage_limit_zero_to_null')
        ON CONFLICT (name) DO NOTHING;
    END IF;
END $$;

-- ===== GLOBAL TABLES =====

CREATE TABLE IF NOT EXISTS users (
    id TEXT PRIMARY KEY,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL DEFAULT 'user',
    image TEXT,
    cover_image TEXT,
    vault_pin TEXT,
    storage_limit BIGINT,
    preferences TEXT,
    has_completed_setup BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    password_changed_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Idempotent add-column for DBs created before password_changed_at existed.
-- (CREATE TABLE IF NOT EXISTS does not alter existing tables.)
ALTER TABLE users ADD COLUMN IF NOT EXISTS password_changed_at TIMESTAMPTZ NOT NULL DEFAULT NOW();

-- Vault-PIN lockout state lives on the user row (not in Go memory) so a
-- backend restart cannot reset a brute-force budget mid-attack.
ALTER TABLE users ADD COLUMN IF NOT EXISTS vault_failed_attempts INT NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN IF NOT EXISTS vault_first_failure_at TIMESTAMPTZ;
ALTER TABLE users ADD COLUMN IF NOT EXISTS vault_locked_until TIMESTAMPTZ;

CREATE TABLE IF NOT EXISTS app_config (
    id TEXT PRIMARY KEY DEFAULT 'global',
    ai TEXT,
    updated_at INTEGER,
    updated_by TEXT
);

CREATE TABLE IF NOT EXISTS app_settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

-- ===== TENANT TABLES (with user_id column) =====

CREATE TABLE IF NOT EXISTS folders (
    id TEXT PRIMARY KEY NOT NULL,
    user_id TEXT NOT NULL,
    name TEXT NOT NULL,
    color TEXT,
    parent_id TEXT,
    created_at BIGINT DEFAULT (EXTRACT(EPOCH FROM NOW()) * 1000)::BIGINT,
    updated_at BIGINT DEFAULT (EXTRACT(EPOCH FROM NOW()) * 1000)::BIGINT,
    folder_type TEXT NOT NULL DEFAULT 'manual',
    filter_query TEXT,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
    -- parent_id FK is added below as a tenant-aware composite constraint
);

CREATE TABLE IF NOT EXISTS media (
    id TEXT PRIMARY KEY NOT NULL,
    user_id TEXT NOT NULL,
    title TEXT NOT NULL,
    file_path TEXT NOT NULL,
    mime_type TEXT NOT NULL,
    size BIGINT NOT NULL,
    width INTEGER,
    height INTEGER,
    hash TEXT NOT NULL,
    captured_at BIGINT,
    metadata JSONB,
    folder_id TEXT,
    is_favorite BOOLEAN DEFAULT FALSE,
    is_trash BOOLEAN DEFAULT FALSE,
    updated_at BIGINT DEFAULT (EXTRACT(EPOCH FROM NOW()) * 1000)::BIGINT,
    created_at BIGINT DEFAULT (EXTRACT(EPOCH FROM NOW()) * 1000)::BIGINT,
    duration INTEGER,
    transcode_status TEXT,
    is_vault BOOLEAN DEFAULT FALSE,
    -- folder_id FK is added below as a tenant-aware composite constraint
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_media_user_hash ON media (user_id, hash);
CREATE INDEX IF NOT EXISTS idx_media_user_created ON media (user_id, created_at DESC);
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE INDEX IF NOT EXISTS idx_media_title_trgm ON media USING GIN (title gin_trgm_ops);
-- Composite indexes lead with user_id: every tenant query filters on
-- user_id, and non-leading indexes forced scans across all users' rows.
-- The old single-column indexes are dropped so existing deployments converge.
DROP INDEX IF EXISTS idx_media_trash;
DROP INDEX IF EXISTS idx_media_folder;
DROP INDEX IF EXISTS idx_media_favorite;
DROP INDEX IF EXISTS idx_media_vault;
DROP INDEX IF EXISTS media_trash_created_idx;
CREATE INDEX IF NOT EXISTS idx_media_user_trash ON media (user_id, is_trash);
CREATE INDEX IF NOT EXISTS idx_media_user_folder ON media (user_id, folder_id);
CREATE INDEX IF NOT EXISTS idx_media_user_favorite ON media (user_id, is_favorite);
CREATE INDEX IF NOT EXISTS idx_media_user_vault ON media (user_id, is_vault);
CREATE INDEX IF NOT EXISTS idx_media_user_trash_created ON media (user_id, is_trash, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_media_user_id ON media (user_id);

CREATE TABLE IF NOT EXISTS media_tags (
    id SERIAL PRIMARY KEY,
    media_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    tag TEXT NOT NULL,
    score REAL NOT NULL,
    category TEXT NOT NULL,
    -- media_id FK is added below as a tenant-aware composite constraint
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_media_tags_media_id ON media_tags (media_id);
CREATE INDEX IF NOT EXISTS idx_media_tags_tag ON media_tags (tag);
CREATE INDEX IF NOT EXISTS idx_media_tags_category ON media_tags (category);
CREATE INDEX IF NOT EXISTS idx_media_tags_cat_score ON media_tags (category, score);
CREATE INDEX IF NOT EXISTS idx_media_tags_user_id ON media_tags (user_id);

CREATE TABLE IF NOT EXISTS error_logs (
    id SERIAL PRIMARY KEY,
    user_id TEXT,
    level TEXT NOT NULL,
    message TEXT NOT NULL,
    meta TEXT,
    source TEXT,
    timestamp TEXT NOT NULL,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_error_logs_user_id ON error_logs (user_id);

CREATE TABLE IF NOT EXISTS transcode_queue (
    id SERIAL PRIMARY KEY,
    media_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    created_at INTEGER NOT NULL DEFAULT (EXTRACT(EPOCH FROM NOW()))::INTEGER,
    started_at INTEGER,
    finished_at INTEGER,
    error TEXT,
    -- media_id FK is added below as a tenant-aware composite constraint
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_transcode_queue_user_id ON transcode_queue (user_id);

-- AI embeddings: one normalized float32 CLIP vector per media item, stored as
-- little-endian bytes. Kept in Postgres (no pgvector) and searched exactly in
-- memory; model/dimensions let a future model swap coexist/backfill.
CREATE TABLE IF NOT EXISTS media_embeddings (
    media_id TEXT PRIMARY KEY NOT NULL,
    user_id TEXT NOT NULL,
    model TEXT NOT NULL,
    dimensions INTEGER NOT NULL,
    embedding BYTEA NOT NULL,
    updated_at BIGINT DEFAULT (EXTRACT(EPOCH FROM NOW()) * 1000)::BIGINT,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_media_embeddings_user_id ON media_embeddings (user_id);
CREATE INDEX IF NOT EXISTS idx_media_embeddings_user_model ON media_embeddings (user_id, model);

-- Persistent AI job queue. kind is open-ended ('image' today; 'video' later).
-- processing rows are reset to pending on server startup (resumable after a
-- crash); a unique (media_id, kind) row per item lets re-edits re-enqueue.
CREATE TABLE IF NOT EXISTS ai_jobs (
    id BIGSERIAL PRIMARY KEY,
    media_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    kind TEXT NOT NULL DEFAULT 'image',
    status TEXT NOT NULL DEFAULT 'pending',
    attempts INTEGER NOT NULL DEFAULT 0,
    error TEXT,
    created_at BIGINT NOT NULL DEFAULT (EXTRACT(EPOCH FROM NOW()) * 1000)::BIGINT,
    started_at BIGINT,
    finished_at BIGINT,
    UNIQUE (media_id, kind),
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_ai_jobs_user_status ON ai_jobs (user_id, status, id);

-- Face clustering: detected faces with ArcFace embeddings belong to media rows
-- and are grouped into per-user people clusters. Bounding boxes are stored
-- normalized (0..1) to the image, and embeddings are unit-normalized 512-d
-- float32 little-endian bytes. manual marks user split/removed faces that
-- re-indexing must preserve.
CREATE TABLE IF NOT EXISTS people (
    id TEXT PRIMARY KEY NOT NULL,
    user_id TEXT NOT NULL,
    name TEXT NOT NULL DEFAULT '',
    centroid BYTEA NOT NULL,
    face_count INTEGER NOT NULL DEFAULT 0,
    created_at BIGINT NOT NULL DEFAULT (EXTRACT(EPOCH FROM NOW()) * 1000)::BIGINT,
    updated_at BIGINT NOT NULL DEFAULT (EXTRACT(EPOCH FROM NOW()) * 1000)::BIGINT,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_people_user ON people (user_id, created_at);

CREATE TABLE IF NOT EXISTS media_faces (
    id TEXT PRIMARY KEY NOT NULL,
    media_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    person_id TEXT,
    bbox_x REAL NOT NULL,
    bbox_y REAL NOT NULL,
    bbox_w REAL NOT NULL,
    bbox_h REAL NOT NULL,
    score REAL NOT NULL,
    embedding BYTEA NOT NULL,
    manual BOOLEAN NOT NULL DEFAULT FALSE,
    created_at BIGINT NOT NULL DEFAULT (EXTRACT(EPOCH FROM NOW()) * 1000)::BIGINT,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

ALTER TABLE media_faces ADD COLUMN IF NOT EXISTS manual BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS idx_media_faces_user_person ON media_faces (user_id, person_id);
CREATE INDEX IF NOT EXISTS idx_media_faces_user_media ON media_faces (user_id, media_id);

-- ===== TENANT-AWARE COMPOSITE FKs (H-04) =====
-- A plain FK (media.folder_id -> folders.id) allows a child row to reference
-- a parent owned by a DIFFERENT user. RLS stops cross-tenant reads/writes on
-- rows, but not the reference itself. These composite constraints make
-- same-user ownership a database invariant: (child.parent_id, child.user_id)
-- must exist in parent(id, user_id).
-- FK checks bypass RLS by design, so validation works under FORCE RLS.
-- If this block fails on an existing deployment, cross-tenant rows exist
-- and must be cleaned up before the server will start (fail closed).

CREATE UNIQUE INDEX IF NOT EXISTS uq_folders_id_user ON folders (id, user_id);
CREATE UNIQUE INDEX IF NOT EXISTS uq_media_id_user ON media (id, user_id);
CREATE UNIQUE INDEX IF NOT EXISTS uq_people_id_user ON people (id, user_id);

DO $$
BEGIN
    -- legacy single-column FKs from the original CREATE TABLE statements
    ALTER TABLE folders DROP CONSTRAINT IF EXISTS folders_parent_id_fkey;
    ALTER TABLE media DROP CONSTRAINT IF EXISTS media_folder_id_fkey;
    ALTER TABLE media_tags DROP CONSTRAINT IF EXISTS media_tags_media_id_fkey;
    ALTER TABLE transcode_queue DROP CONSTRAINT IF EXISTS transcode_queue_media_id_fkey;
    ALTER TABLE media_embeddings DROP CONSTRAINT IF EXISTS media_embeddings_media_id_fkey;
    ALTER TABLE ai_jobs DROP CONSTRAINT IF EXISTS ai_jobs_media_id_fkey;

    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'folders_parent_user_fkey' AND conrelid = 'folders'::regclass) THEN
        ALTER TABLE folders ADD CONSTRAINT folders_parent_user_fkey
            FOREIGN KEY (parent_id, user_id) REFERENCES folders(id, user_id);
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'media_folder_user_fkey' AND conrelid = 'media'::regclass) THEN
        ALTER TABLE media ADD CONSTRAINT media_folder_user_fkey
            FOREIGN KEY (folder_id, user_id) REFERENCES folders(id, user_id);
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'media_tags_media_user_fkey' AND conrelid = 'media_tags'::regclass) THEN
        ALTER TABLE media_tags ADD CONSTRAINT media_tags_media_user_fkey
            FOREIGN KEY (media_id, user_id) REFERENCES media(id, user_id) ON DELETE CASCADE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'transcode_queue_media_user_fkey' AND conrelid = 'transcode_queue'::regclass) THEN
        ALTER TABLE transcode_queue ADD CONSTRAINT transcode_queue_media_user_fkey
            FOREIGN KEY (media_id, user_id) REFERENCES media(id, user_id) ON DELETE CASCADE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'media_embeddings_media_user_fkey' AND conrelid = 'media_embeddings'::regclass) THEN
        ALTER TABLE media_embeddings ADD CONSTRAINT media_embeddings_media_user_fkey
            FOREIGN KEY (media_id, user_id) REFERENCES media(id, user_id) ON DELETE CASCADE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ai_jobs_media_user_fkey' AND conrelid = 'ai_jobs'::regclass) THEN
        ALTER TABLE ai_jobs ADD CONSTRAINT ai_jobs_media_user_fkey
            FOREIGN KEY (media_id, user_id) REFERENCES media(id, user_id) ON DELETE CASCADE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'media_faces_media_user_fkey' AND conrelid = 'media_faces'::regclass) THEN
        ALTER TABLE media_faces ADD CONSTRAINT media_faces_media_user_fkey
            FOREIGN KEY (media_id, user_id) REFERENCES media(id, user_id) ON DELETE CASCADE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'media_faces_person_user_fkey' AND conrelid = 'media_faces'::regclass) THEN
        ALTER TABLE media_faces ADD CONSTRAINT media_faces_person_user_fkey
            FOREIGN KEY (person_id, user_id) REFERENCES people(id, user_id) ON DELETE CASCADE;
    END IF;
END $$;

-- ===== ROW-LEVEL SECURITY (defense-in-depth tenant isolation) =====
-- App queries still filter WHERE user_id = $1, but RLS enforces the boundary
-- at the database even if a future query forgets the predicate.
-- app.current_user_id is set per-request by TenantPool.Get (tenant.go) and
-- reset on TenantDB.Close. An unset/empty variable fails closed: policies
-- treat '' as matching no tenant.
-- FORCE ROW LEVEL SECURITY makes the table owner subject to the policies too
-- (app connects as the table owner).

ALTER TABLE media ENABLE ROW LEVEL SECURITY;
ALTER TABLE media FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS media_tenant_isolation ON media;
CREATE POLICY media_tenant_isolation ON media
    USING (user_id = current_setting('app.current_user_id', true))
    WITH CHECK (user_id = current_setting('app.current_user_id', true));

ALTER TABLE folders ENABLE ROW LEVEL SECURITY;
ALTER TABLE folders FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS folders_tenant_isolation ON folders;
CREATE POLICY folders_tenant_isolation ON folders
    USING (user_id = current_setting('app.current_user_id', true))
    WITH CHECK (user_id = current_setting('app.current_user_id', true));

ALTER TABLE media_tags ENABLE ROW LEVEL SECURITY;
ALTER TABLE media_tags FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS media_tags_tenant_isolation ON media_tags;
CREATE POLICY media_tags_tenant_isolation ON media_tags
    USING (user_id = current_setting('app.current_user_id', true))
    WITH CHECK (user_id = current_setting('app.current_user_id', true));

ALTER TABLE error_logs ENABLE ROW LEVEL SECURITY;
ALTER TABLE error_logs FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS error_logs_tenant_isolation ON error_logs;
CREATE POLICY error_logs_tenant_isolation ON error_logs
    USING (user_id = current_setting('app.current_user_id', true))
    WITH CHECK (user_id = current_setting('app.current_user_id', true));

ALTER TABLE transcode_queue ENABLE ROW LEVEL SECURITY;
ALTER TABLE transcode_queue FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS transcode_queue_tenant_isolation ON transcode_queue;
CREATE POLICY transcode_queue_tenant_isolation ON transcode_queue
    USING (user_id = current_setting('app.current_user_id', true))
    WITH CHECK (user_id = current_setting('app.current_user_id', true));

ALTER TABLE media_embeddings ENABLE ROW LEVEL SECURITY;
ALTER TABLE media_embeddings FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS media_embeddings_tenant_isolation ON media_embeddings;
CREATE POLICY media_embeddings_tenant_isolation ON media_embeddings
    USING (user_id = current_setting('app.current_user_id', true))
    WITH CHECK (user_id = current_setting('app.current_user_id', true));

ALTER TABLE ai_jobs ENABLE ROW LEVEL SECURITY;
ALTER TABLE ai_jobs FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS ai_jobs_tenant_isolation ON ai_jobs;
CREATE POLICY ai_jobs_tenant_isolation ON ai_jobs
    USING (user_id = current_setting('app.current_user_id', true))
    WITH CHECK (user_id = current_setting('app.current_user_id', true));

ALTER TABLE people ENABLE ROW LEVEL SECURITY;
ALTER TABLE people FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS people_tenant_isolation ON people;
CREATE POLICY people_tenant_isolation ON people
    USING (user_id = current_setting('app.current_user_id', true))
    WITH CHECK (user_id = current_setting('app.current_user_id', true));

ALTER TABLE media_faces ENABLE ROW LEVEL SECURITY;
ALTER TABLE media_faces FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS media_faces_tenant_isolation ON media_faces;
CREATE POLICY media_faces_tenant_isolation ON media_faces
    USING (user_id = current_setting('app.current_user_id', true))
    WITH CHECK (user_id = current_setting('app.current_user_id', true));

-- F6: storage_limit semantics — NULL means unlimited, 0 means zero bytes.
-- Older builds wrote 0 when an admin sent `storage_limit: null` or 0 and the
-- backend silently treated <=0 as unlimited. Convert any legacy 0 to NULL so
-- nobody's account flips from "unlimited" to "locked" with the fix deployed.
-- Guarded by the ledger: unguarded, this re-runs on every boot and reverts a
-- deliberate storage_limit = 0 back to unlimited.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM schema_migrations WHERE name = 'f6_storage_limit_zero_to_null') THEN
        UPDATE users SET storage_limit = NULL WHERE storage_limit = 0;
        INSERT INTO schema_migrations (name) VALUES ('f6_storage_limit_zero_to_null');
    END IF;
END $$;
