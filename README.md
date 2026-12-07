# prism

> **P**lease **R**emember **I**'m **S**till **M**aking this up as i go

local-first photo library. no cloud. no sync. no venture capital. no adult supervision.

`Browser ─3000→ Next.js ─/api/v1→ Go (Echo+pgx) ── storage/users + PostgreSQL`

two processes. one database. Next.js renders pixels and holds opinions. Go owns the DB, the disk, the metadata. Node never sees a SQL string, a file handle, or a moment of glory.

## what it does

- photos on your disk, not someone's training set.
- PostgreSQL as single source of truth, every query `WHERE user_id = $1`.
- folders, search + filters, trash with restore, storage quotas enforced on upload.
- vault: PIN-protected server-side, 5 wrong tries → 15-min shared lockout. bcrypt, never client-side.
- editor at `/editor`: crop/adjust/color grade + history, engine in a web worker.
- duplicate detection via SHA-256, EXIF + palette (sanitized for the DB), video via ffmpeg (optional, like pants).
- thumbnails are generated after the upload responds: webp decodes in Go, heic/heif and video go through ffmpeg. the grid retries a 404 for a few seconds instead of parking a blank tile forever.
- at-rest encryption: every file on disk is AES-256-GCM under a memory-only master key. stolen backup = noise.

## how it works

Next = pixels only. no DB, no filesystem — all writes go through Go (uploads, editor saves, profile pics). Go = everything else. every tenant query is `WHERE user_id = $1`, file reads pass 4 path-traversal guards, EXIF is sanitized before insert. all API under `/api/v1`, one JWT cookie, Next rewrites it to Go so the browser never learns port 8080 exists.

## running it

```bash
git clone https://github.com/ltless/prism.git && cd prism
pnpm install && pnpm setup && pnpm dev   # env + postgres + schema + admin, then run
```

manual: `pnpm setup:env` + `docker compose up -d`. promote yourself: `docker exec prism-postgres psql -U prism -d prism -c "UPDATE users SET role='admin' WHERE username='you'"`. registration wants the invite code in `backend/.env` by default.

both processes must run or you get 502s. that's not a bug, it's a *trust exercise*.

## commands

```bash
pnpm dev | build | test | lint       # split with :fe / :be / :e2e
cd backend && go test -p 1 ./...     # serial: shared prism_test DB
cd backend && go run ./cmd/migrate-encrypt   # plaintext→encrypted, idempotent
```

## security

- at-rest encryption: per-file key wrapped by `ENCRYPTION_MASTER_KEY` (memory-only, fail-closed startup). serve decrypts to a `0600` temp, shreds it on close — plaintext never survives a request. thumbnails stay plaintext by design (rebuildable).
- auth: JWT cookie (HMAC-SHA256, HttpOnly, 7-day), bcrypt cost 10, invites constant-time, uploads magic-byte validated. nuke = own data only, `NUKE_CONFIRMATION_TOKEN` gated.
- rate limits: `UPLOAD_RATE_LIMIT` per minute on writes. reads and transcode-status polling are exempt, otherwise a batch of videos throttles itself. per-IP only when `TRUST_PROXY` is set; behind the Next rewrite the rest is a single proxy address, so those limits are global, not per user.
- threat model: you, curious users, attackers, and anyone who walks off with the disk or a backup (encryption = noise). not modeled: compromised servers, rogue admins.

## deployment

env: `JWT_SECRET` + `DATABASE_URL` in both env files; `ENCRYPTION_MASTER_KEY` (`openssl rand -hex 32`), `STORAGE_PATH`, `REGISTRATION_INVITE_CODE` in `backend/.env`. reverse proxy → 3000, TLS; nginx `client_max_body_size 210M`. existing library? run `migrate-encrypt` before booting the new build.

containerized production: `docker compose up -d --build` (needs `POSTGRES_PASSWORD`, `JWT_SECRET`, `ENCRYPTION_MASTER_KEY`, `AUTH_SECRET` in the environment). backend + frontend images get healthchecks and `restart: unless-stopped`; `BACKEND_URL`/`GO_API_URL` default to the compose service name. run `docker compose create --build` in CI to fail on a broken image without starting services.

backup: `pg_dump` + `rsync storage/users/` — and the encryption key *separately*, without it the backup is noise. a backup you haven't tested is a prayer, not a backup. key loss = library unreadable (no rotation tool yet — treat `ENCRYPTION_MASTER_KEY` as permanent). restore drill: fresh host → postgres up → same key in `backend/.env` → rsync storage back → open a photo to verify.

## troubleshooting

502s = one process died. profile/cover 404 = Go + Next on different `STORAGE_PATH`. every file 500 = wrong `ENCRYPTION_MASTER_KEY` or plaintext that dodged a migration. postgres refused = `docker compose up -d`. thumbnails missing on heic or video = no ffmpeg on PATH (`pnpm setup:ffmpeg`); the grid shows a placeholder until one exists.

---

<div align="center">

*one database. one query layer. two processes. zero guarantees.*

**proprietary. all rights reserved. therapy: not included.**

</div>