-- PostgreSQL schema for prism (numbered migrations, applied in order once).
-- Applied files are recorded in schema_migrations by the Go runner
-- (internal/db/migrations).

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

DROP TABLE IF EXISTS transcode_queue;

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
