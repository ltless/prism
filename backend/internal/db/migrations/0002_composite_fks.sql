-- Tenant-aware composite FKs (H-04).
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
