# prism

> **P**lease **R**emember **I**'m **S**till **M**aking this up as i go

local-first photo library. no cloud. no sync. no venture capital. no adult supervision.

`Browser ─3000→ Next.js ─/api/v1→ Go (Echo+pgx) ── storage/users + PostgreSQL`
`                                              └─ local ONNX Runtime (RAM++ + CLIP)`

two processes. one database. Next.js renders pixels and holds opinions. Go owns the DB, the disk, the metadata, and the AI. Node never sees a SQL string, a file handle, or a moment of glory.

## what it does

- photos and videos on your disk, not someone's training set.
- PostgreSQL as single source of truth: row-level security on tenant tables, composite tenant foreign keys, and `WHERE user_id = $1` everywhere.
- responsive virtualized library grid + timeline view with month/year quick-jump, favorites, folders, smart folders (AI categories), and bulk actions (favorite, move, trash, restore, vault).
- search + filters: **Describe** (AI semantic search + AI tags) or **By name** (file title only), with image/video and date-range filters.
- upload queue with progress, duplicate detection via SHA-256, quotas enforced on upload, and a duplicates page to compare and resolve copies (near-duplicates cluster on stored embedding cosine `>= 0.95`).
- find similar: from any photo or video's lightbox (or the Similar tool) browse visually related photos and videos ranked by stored CLIP embedding similarity, with scores; works offline from already-indexed embeddings even when the AI runtime is unloaded.
- people (face clustering): optional face detection + recognition during image AI indexing groups faces into people automatically; browse them in the People tool, rename, merge duplicates, split or remove photos from a grouping, recluster from stored embeddings, or delete a grouping, and view all photos featuring a person. Works without extra model downloads for the rest of AI - see `people` below.
- lightbox with info cards for dates, location, color palette, video details, and AI tags; slideshow, find similar, trash/restore, and vault gating.
- editor at `/editor`: crop/transform, light/tone, color grade, lens corrections, effects, detail/noise reduction, split toning, levels, navigator/histogram, and undo history. The canvas pipeline runs in a web worker; saving can overwrite the original or create a copy.
- vault: PIN-protected server-side, 5 wrong tries → 15-min shared lockout. bcrypt, never client-side. Locked vault items return 404 for both originals and thumbnails.
- AI auto-tagging + semantic search: RAM++ multi-label tagging (4,585 tags) and quantized CLIP ViT-B/32 embeddings run server-side through ONNX Runtime, with DirectML on Windows and CPU fallback elsewhere. Images are embedded directly; videos sample up to 5 frames via ffmpeg and merge their tags + averaged embedding, so Describe search, smart folders, duplicates, and find similar cover videos too. Models load lazily and unload when idle.
- thumbnails are generated after the upload responds: webp/jpeg/png/gif decode in Go, heic/heif and video go through ffmpeg. The grid retries a 404 for a few seconds instead of parking a blank tile forever.
- accepted uploads: `jpg`, `jpeg`, `png`, `gif`, `webp`, `heic`, `heif`, `mp4`, `mov`, `webm` (magic-byte validated, max 200MB per file; editor saves max 70MB).
- at-rest encryption: every stored file (media and thumbnails) is chunked AES-256-GCM with a per-file DEK wrapped by a memory-only master key. stolen backup = noise.
- light/dark themes, profile and cover images, settings for security/storage, and per-user audit events.

## ai

AI is embedded in the Go backend — no Python sidecar. It activates automatically when the local model/runtime assets exist; otherwise the server runs normally and search falls back to keywords.

**how it runs**

- On backend start, `ai.Service` checks `Config.ModelsAvailable()`. Missing assets → logs `[ai] disabled: bundled models/runtime not found ...` and stays off.
- When available, it starts a background worker that runs `backfill()` once: resets jobs stuck in `processing` from a crash and enqueues every existing image or video that has no `ai_jobs` row yet.
- New image/video uploads (`POST /api/v1/media`) and editor saves that write new bytes (overwrite or saved copy) enqueue a job immediately (job kind follows the media row's mime type). AI enqueue failures never fail the upload/save.
- Workers claim jobs in batches of 16 per user (`FOR UPDATE SKIP LOCKED`), decode/decrypt the image or decrypt the video and sample up to 5 evenly spaced frames with ffmpeg, run RAM++ tagging + CLIP vision embedding, store up to 64 tags in `media_tags` (with 9 smart categories: `people`, `nature`, `food`, `animal`, `building`, `vehicle`, `document`, `indoor`, `outdoor`) and a 512-dim embedding in `media_embeddings`, then mark the job done/failed.
- For a video, tags keep the highest score across sampled frames (deduplicated case-insensitively and sorted) and the frame embeddings are averaged then L2-normalized into one 512-dim vector in the same CLIP space as images. Video jobs require `ffmpeg`/`ffprobe` on PATH (same dependency as thumbnails); if frame extraction fails the job is marked `failed` with the error in `ai_jobs.error`.
- Models are refcounted and lazy: the worker pipeline loads only when pending jobs exist and unloads as soon as the queue is empty; the CLIP text pipeline loads for one query and unloads right after. A 30s ticker re-checks for work.
- The embedding index is loaded lazily per tenant into memory and searched with exact cosine similarity — no pgvector extension required.

**semantic search**

- Default mode (`Describe`, or no `mode` param) applies structural filters first (folder, date, mime, tags, vault, trash, dedup), embeds the query with CLIP text, ranks candidate embeddings, and keeps scores `>= 0.22` within `0.03` of the top hit (max 100 results).
- If AI is unavailable, no embeddings exist, no hits clear the threshold, or anything errors → automatic fallback to keyword matching over title, metadata, and AI tags.
- `mode=name` matches the file title only.
- List/search/dashboard/detail responses carry the top 10 tags per item; the lightbox renders the full `AITagsCard`.
- Status endpoint: `GET /api/v1/media/ai/status` → `{ available, images, videos, indexed, pending, processing, done, failed, total }` for the signed-in user; job counters aggregate image and video jobs, and `indexed` counts persisted embeddings for both.

**similar photos & videos**

- `GET /api/v1/media/:id/similar?limit=24` (max 60) loads the persisted embedding for `:id` (image or video) from `media_embeddings`, scores candidate items by exact cosine similarity, excludes trash, and keeps hits `>= 0.68` within `0.25` of the best match. Near-duplicates (`>= 0.95`) stay on the Duplicates page.
- Lookups read stored vectors only, so no model runtime is loaded and the feature keeps working when AI assets are offline or unloaded.
- Vault items stay hidden while locked (and a locked vault source returns 404), matching `GET /api/v1/media/:id`.

**people (face clustering)**

- Optional face models: OpenCV Zoo YuNet (`face_detection_yunet_2023mar.onnx`) and ArcFace w600k_r50 (`face_recognition_arcface_w600k_r50.onnx`, from InsightFace buffalo_l) under `models/faces/`. If either file is missing, the backend logs that face models are unavailable and keeps running RAM++/CLIP indexing normally; People simply stays empty.
- On every image AI job (not videos), each detected face is embedded with ArcFace (512-d, L2-normalized) after aligning the five landmarks to the 112x112 reference template. Quality gates skip weak, small or blurry detections: detector score `>= 0.7`, face box at least `max(40px, 2.5% of the shorter image side)`, and Laplacian sharpness `>= 20`; up to 64 faces per image (NMS `0.3`) are stored in `media_faces` with normalized bounding boxes. Face inference is best-effort: a failure is logged and the image job still finishes.
- Faces are clustered incrementally into `people`: a face joins the person whose centroid has cosine similarity `>= 0.55`, but only when it beats the runner-up person by at least `0.05`; otherwise it starts a new person so lookalike or ambiguous faces stay apart. Each person's centroid is the L2-normalized mean of its assigned face embeddings. Re-indexing a media row replaces its faces, keeps manual split/removed faces fixed by bounding-box IoU, and prunes empty people; clusters are never merged automatically later, so use Merge in the UI. `POST /api/v1/people/recluster` rebuilds automatic clusters from stored embeddings with the same rules (manual faces keep their assignment/removal, names follow clusters by maximum face overlap, no image re-detection).
- Upgrading from the old SFace 128-d embeddings: on startup with face models available, the AI worker detects incompatible embedding sizes, drops the old `media_faces`/`people` rows per user, and requeues that user's finished image jobs so ArcFace faces are rebuilt automatically.
- `GET /api/v1/people` lists visible people with `faceCount`, `photoCount`, and a `coverFaceId`; `GET /api/v1/people/:id` returns the person plus up to 200 non-trash photos; `PATCH /api/v1/people/:id` renames (`{ "name": "..." }`, max 80 chars, empty clears); `POST /api/v1/people/merge` moves all faces from `source_id` into `target_id`, recomputes the target's centroid/count, and keeps the target's id (carrying the source's name over only if the target is unnamed); `POST /api/v1/people/:id/split` (`{ "media_id": "..." }`) moves this person's faces in one media item into a new unnamed person and marks them manual; `POST /api/v1/people/:id/remove` (`{ "media_id": "..." }`) detaches this person's faces in one media item and marks them manual so re-indexing keeps them out; `DELETE /api/v1/people/:id` removes the grouping while leaving the photos and detaching their faces (they can be regrouped on a future re-index).
- `GET /api/v1/people/faces/:faceId/crop` returns a 256x256 JPEG face avatar (private cache for 1 day). Trash is always excluded; vault photos and people stay hidden unless the vault is unlocked, otherwise 404.

**local assets (not checked in)**

Required layout (defaults resolve by walking up from `backend/` to the repo root):

```text
models/
  ram-plus/ram_plus_int8.onnx
  ram-plus/ram_tag_list.txt
  ram-plus/ram_tag_list_threshold.txt
  clip/vision_model_quantized.onnx
  clip/text_model_quantized.onnx
  clip/vocab.json
  clip/merges.txt
  faces/                          # optional (People); download with `pnpm setup:faces`
    face_detection_yunet_2023mar.onnx
    face_recognition_arcface_w600k_r50.onnx
runtime/ai/
  windows-x64/onnxruntime.dll      # or linux-x64/libonnxruntime.so, darwin-arm64/libonnxruntime.dylib, ...
```

The directory is `runtime/ai/<goos>-<arch>` (`amd64` maps to `x64`); include any provider libraries the runtime needs there. `models/` and `runtime/ai/` are gitignored and are not baked into the Docker images. Run `pnpm setup:faces` (or set `AI_MODELS_PATH`) to fetch the optional face models into `models/faces/`; then restart the backend. Images that already finished AI indexing are not reprocessed automatically: delete their `ai_jobs` rows and restart the backend so `backfill()` enqueues them again (their EXIF/metadata stays intact).

Environment (all optional, in `backend/.env`):

```bash
AI_PROVIDER=auto       # auto | directml | cpu (DirectML is Windows-only)
AI_THREADS=4
AI_MODELS_PATH=../models
AI_RUNTIME_PATH=../runtime/ai
```

## how it works

Next = pixels and session plumbing. no DB, no filesystem — all writes go through Go (uploads, editor saves, profile pics). Go = everything else. Every tenant query runs through a `TenantDB` that sets `app.current_user_id` on the session for RLS; tenant tables also enforce composite foreign keys so a row cannot reference another tenant's parent. File reads pass path-traversal guards, uploads are magic-byte validated, and EXIF/palette metadata is sanitized before insert. All API lives under `/api/v1` behind one HttpOnly JWT cookie; in dev Next rewrites `/api/v1/*` to Go on port 8080 so the browser never learns Go exists, and server-side code calls Go via `goFetch` using `GO_API_URL`.

`proxy.ts` adds a per-request nonce CSP, `X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy`, HSTS, `Permissions-Policy`, route gating for `/dashboard` and `/editor`, and same-origin Origin/Referer checks on every mutating request (CSRF). `next.config.ts` raises the proxy/Server Actions body limit to 210MB to match Echo's upload limit.

## running it

```bash
git clone https://github.com/ltless/prism.git && cd prism
pnpm install && pnpm run setup && pnpm dev   # deps + env + native postgres check + schema + admin + ffmpeg, then run
```

> note: use `pnpm run setup` (not `pnpm setup`, which is pnpm's built-in installer command).

native PostgreSQL 16 (recommended for local dev, no Docker needed): install PostgreSQL 16, create the `prism` role/database (plus `prism_test` for `go test`), then run `pnpm run setup`. `scripts/setup.js` auto-detects native PostgreSQL (including standard Windows/macOS/Linux install paths) and skips Docker unless `prism-postgres` is already running or `--docker` is passed. It also checks frontend/Go dependencies, generates/reconciles `.env.local` + `backend/.env` (`AUTH_SECRET`, shared `JWT_SECRET`, `ENCRYPTION_MASTER_KEY`, `DATABASE_URL`), applies the schema, creates/promotes the admin user, tries to create `prism_test` when permitted, and installs FFmpeg via the platform package manager (winget/Homebrew/apt/dnf/pacman/...) when missing. Shared logic lives in `scripts/lib/`; pass `--skip-ffmpeg` or `--skip-install` to opt out, or run `pnpm setup:env` / `pnpm setup:ffmpeg` individually.

manual: `pnpm setup:env` + start PostgreSQL 16 + apply `backend/internal/db/migrations/*.sql` in order (the server also applies embedded migrations on boot and records them in `schema_migrations`). promote yourself: `psql "$DATABASE_URL" -c "UPDATE users SET role='admin' WHERE username='you'"`. registration wants the invite code in `backend/.env` by default (`REQUIRE_INVITE=true`).

optional Docker: `docker compose up -d postgres` and `pnpm run setup -- --docker` (or promote via `docker exec prism-postgres psql -U prism -d prism -c "UPDATE users SET role='admin' WHERE username='you'"`).

to enable AI after setup, place the model/runtime assets under `models/` and `runtime/ai/` (or point `AI_MODELS_PATH` / `AI_RUNTIME_PATH` at them) and restart the backend. When `pnpm dev` runs, the Go backend processes existing images and videos automatically and logs indexing progress; `curl` the status endpoint with your auth cookie to check `images`/`videos`/`indexed` counts.

both processes must run or you get 502s. that's not a bug, it's a *trust exercise*.

## commands

```bash
pnpm dev                    # Next (:3000) + Go (:8080), including the AI worker
pnpm dev:fe | pnpm dev:be   # run one side only
pnpm build | pnpm start     # production frontend
pnpm build:be | pnpm start:be | pnpm start:all | pnpm prod
pnpm lint | pnpm typecheck | pnpm test | pnpm test:watch
pnpm test:e2e               # Playwright against a running app (see e2e/)
pnpm run setup | setup:env | setup:ffmpeg | setup:faces
pnpm doctor                 # React Doctor scan
cd backend && go test ./... # each test gets an isolated schema in prism_test (parallel-safe)
cd backend && go run ./cmd/migrate-encrypt   # plaintext→encrypted, idempotent
```

## testing & ci

- Frontend: Vitest + Testing Library unit/component tests (`src/**/*.test.*`).
- Backend: Go tests with real PostgreSQL tenant schemas (`backend/**/*_test.go`), including RLS/composite-FK checks and AI service/manager/search tests.
- E2E: Playwright specs under `e2e/specs/` (auth, register, upload, search, folders, trash, editor, people, vault, duplicates, bulk, ai-fallback).
- GitHub Actions `CI` runs on pushes to `beta`/`main` and PRs to `beta`. `quality`: `pnpm lint`, `pnpm typecheck`, `pnpm audit --prod --audit-level=high`, `go vet`, `staticcheck@v0.8.2`, `govulncheck@v1.11.0`, `go build`, `go test -count=1 ./...`, race tests for concurrency-sensitive packages, `pnpm test`, `pnpm build`. `e2e`: prod build + Go backend + Playwright Chromium. `React Doctor` runs advisory scans on PRs and pushes to `main`.
- Toolchain: Node 22, pnpm 12.30.1, Go 1.26 (`backend/go.mod` `go 1.26.0`).

## security

- at-rest encryption: per-file data key wrapped by `ENCRYPTION_MASTER_KEY` (32 bytes, hex, memory-only, fail-closed startup); payloads are chunked AES-256-GCM in a `PRE1` envelope. media and thumbnails are encrypted; serve decrypts to a `0600` temp (or in-memory for small thumbnails) and shreds it on close.
- auth: JWT cookie (HMAC-SHA256, HttpOnly, 7-day default via `JWT_DURATION`), bcrypt cost 10, constant-time invite checks, vault unlock as a separate short-lived (15 min) HttpOnly cookie bound to the auth secret. Password changes and vault events are audited.
- vault: server-side PIN verify + persisted 5-failure / 15-min lockout shared between PIN verify and vault media access; locked vault files/thumbnails return 404.
- web hardening: nonce-based CSP and security headers + same-origin CSRF checks in `proxy.ts`; `COOKIE_SECURE=true` behind TLS; `TRUST_PROXY=true` only behind a trusted proxy; `CORS_ORIGIN` restricted by default.
- rate limits: auth endpoints 10 req/min per IP per route; protected endpoints `UPLOAD_RATE_LIMIT` (default 100) req/min per authenticated user per route. High-frequency media reads (list/dashboard/search/duplicates/counts/people), file and face-crop serving, transcode-status polling, and AI status are exempt so batches and polling don't throttle themselves.
- multi-tenant DB: `FORCE ROW LEVEL SECURITY` policies on media/folders/tags/embeddings/jobs/logs/transcode/people/media_faces, plus composite tenant foreign keys. Production uses a non-superuser role and a direct/session-mode connection (not transaction pooling) so session-scoped `app.current_user_id` sticks.
- uploads: extension allowlist + magic bytes/ISO BMFF brand checks, 200MB upload cap (210MB multipart slack), 70MB editor save cap, quota checks in a transaction, sanitized EXIF/palette before DB insert, 4 path-traversal guards on file reads.
- audit/ops: security-relevant actions recorded insert-only in `error_logs` per user; `/api/v1/system/metrics` is admin-only; Prometheus-style metrics middleware on the Go server.
- threat model: you, curious users, attackers, and anyone who walks off with the disk or a backup (encryption = noise). not modeled: compromised servers, rogue admins.

## deployment

env: `JWT_SECRET` in both env files (used by Go; `pnpm setup:env` keeps them in sync); `DATABASE_URL`, `ENCRYPTION_MASTER_KEY` (`openssl rand -hex 32`), `STORAGE_PATH`, `REGISTRATION_INVITE_CODE`, `REQUIRE_INVITE`, `REGISTER_RATE_LIMIT`, `NUKE_CONFIRMATION_TOKEN`, `UPLOAD_RATE_LIMIT`, `MEDIA_PROCESSING_CONCURRENCY`, `COOKIE_SECURE`, `TRUST_PROXY` in `backend/.env`; `GO_API_URL` / `BACKEND_URL` point at Go. `REGISTER_RATE_LIMIT` caps public registration attempts per IP per 15 minutes (default 5); keep `REQUIRE_INVITE=true` unless you intentionally want open registration. Reverse proxy → 3000 with TLS; nginx `client_max_body_size 210M`. Existing plaintext library? run `migrate-encrypt` before booting the new build. AI is optional: the backend process needs the local assets (see `ai` above) or `AI_*` paths pointing to them; otherwise it runs with keyword search.

for Vercel/serverless (`vercel.json` uses Next + Go services), use a managed PostgreSQL database with a **direct / session-mode** connection string (do not use transaction-mode pooling: `TenantPool` sets `app.current_user_id` per session for RLS). Vercel's Go service will only have AI if the model/runtime assets are available to it; otherwise AI stays off.

containerized production (optional): `docker compose up -d --build` (needs `POSTGRES_PASSWORD`, `JWT_SECRET`, `ENCRYPTION_MASTER_KEY`, `AUTH_SECRET` in the environment). backend + frontend images get healthchecks and `restart: unless-stopped`; `BACKEND_URL`/`GO_API_URL` default to `http://backend:8080`. Images don't include `models/` or `runtime/ai/`; to enable AI in containers, mount those directories and set `AI_MODELS_PATH` / `AI_RUNTIME_PATH` (with the Linux runtime build under `runtime/ai/linux-x64/`). `docker compose create --build` validates the images without starting services.

backup: `pg_dump` + `rsync storage/users/` — and the encryption key *separately*, without it the backup is noise. AI tags/embeddings live in PostgreSQL so they are included in `pg_dump`; model/runtime assets can be re-provisioned separately. a backup you haven't tested is a prayer, not a backup: `cd backend && go run ./cmd/verify-backup` authenticates every encrypted file with the current key before you trust the copy. rotating key: stop the backend first (writes during rotation would use the old key), set `NEW_ENCRYPTION_MASTER_KEY` (`openssl rand -hex 32`), run `cd backend && go run ./cmd/rotate-key` (rewraps only the PRE1 header per file, idempotent), put the new key in `backend/.env`, keep the old key until `verify-backup` passes on the new key. key loss with no copy = library unreadable.

deploy / preflight checklist (run before every upgrade that can migrate the DB or rotate the key):
0. Run `pnpm deploy:preflight` (validates env/secrets matching, DB reachability, storage path). Add `-- --verify-storage` to authenticate the live storage tree with `cmd/verify-backup` before treating the host as deployable.
1. Quiesce writes or snapshot at a known-good point; record the current version/migration ledger (`SELECT name FROM schema_migrations ORDER BY name;`).
2. Database backup: `pg_dump --format=custom --file=prism-$(date +%F).dump "$DATABASE_URL"` and verify the dump is readable (`pg_restore --list prism-*.dump > /dev/null`).
3. Storage backup: `rsync -a storage/users/ backup/storage/users/` (or your object-store equivalent). Copy `ENCRYPTION_MASTER_KEY` to a separate secret store, never next to the backup.
4. Verify the backup copy, not the live tree: `cd backend && go run ./cmd/verify-backup -storage <backup-storage-root>`; exit 0 with 0 failed files is required before deploying.
5. Apply migrations to the backup first (fresh restore DB) or let the server apply embedded migrations on boot; check `schema_migrations` advanced as expected and `/api/v1/health` is 200.
6. Smoke test: login, open a photo/video, check `GET /api/v1/media/ai/status` and `GET /api/v1/system/metrics` (admin), confirm requeue/backlog counters are healthy (`prism_media_processing_pending`/`_failed` and `prism_processing_requeue_consecutive_failures` stay near 0; sustained failures log `processing_requeue_alert`).

restore drill (quarterly, on a fresh host): postgres up → restore `pg_dump` → same key in `backend/.env` → rsync storage back → `cd backend && go run ./cmd/verify-backup` → open a photo and a video → verify a trashed/vault item behaves as expected. Record the restore time and any missing files; a backup you haven't restored is only a theory.

## troubleshooting

502s = one process died. profile/cover 404 = Go + Next on different `STORAGE_PATH`. every file 500 = wrong `ENCRYPTION_MASTER_KEY` or plaintext that dodged a migration (`cd backend && go run ./cmd/migrate-encrypt`). postgres refused = check your local PostgreSQL 16 service is running on `localhost:5432` (or `docker compose up -d postgres` if using Docker). `go test` fails on `prism_test` = create the `prism_test` database owned by `prism` (`pnpm run setup` tries automatically). thumbnails missing on heic or video = no ffmpeg on PATH (`pnpm setup:ffmpeg`); the grid shows a placeholder until one exists. AI disabled (`[ai] disabled` in backend logs) = missing model files or runtime library under the configured paths; verify the required files from the `ai` section and `GET /api/v1/media/ai/status`. AI loads but fails on Windows = try `AI_PROVIDER=cpu` to rule out DirectML/provider issues. Video AI job failed = check `ai_jobs.error` for ffmpeg/ffprobe failures (install with `pnpm setup:ffmpeg`, then re-upload or otherwise requeue); video Describe/similar results missing = wait for `indexed` to catch up or check the failed jobs count. Describe search returning keyword-ish results = AI unavailable, no embeddings yet, or nothing cleared the semantic threshold; check status and logs. People empty = AI disabled, optional face models missing from `models/faces/` (run `pnpm setup:faces`, restart, and re-index existing images), images not indexed yet, legacy SFace rows awaiting re-index, or all matching media is trashed or locked in vault. Person split in two = face clusters never merge retroactively (the stricter threshold/margin prefers starting a new person over guessing); open the person and use Merge, or use Recluster to rebuild from stored embeddings. Wrong face grouped with someone = on the person's photo card use Split (new person) or Remove (hide from People); manual fixes survive re-indexing. Face crop 404 = media is trashed, belongs to a locked vault, or the face row was replaced by a re-index.

---

<div align="center">

*one database. one query layer. two processes. zero guarantees.*

**proprietary. all rights reserved. therapy: not included.**

</div>
