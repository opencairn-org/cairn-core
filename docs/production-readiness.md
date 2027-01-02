# Production readiness

A candid assessment of what's solid, what's missing, and the runbook for a
real deployment. Last reviewed 2026-06-05.

## Verdict

Cairn is **feature-complete and usable as a self-hosted, multi-user tracker**:
import → merge → analysis → web UI all work end-to-end and have been exercised
against a real ~280-activity import. The code is in good shape —
hexagonal boundaries intact, unit + targeted integration tests in CI, dev
surfaces removed from the binary.

It is **not yet a safe public 1.0**. The gaps below are mostly operational and
validation, not architectural.

## Pre-flight checklist

- [ ] **Secrets** — `cairn gen-secrets > cairn.secrets.env`, store in a secrets
      manager, inject as env. Never commit. The dev compose's fixed
      `dev-only-*` secrets must NOT ship.
  - `CAIRN_AUTH_SESSION_SECRET`, `CAIRN_AUTH_MASTER_ENCRYPTION_KEY` (the master
    key encrypts all secrets-at-rest: OAuth tokens, webhook signing secrets,
    NATS account key — losing it means re-entering them all). OIDC client
    secrets are NOT stored: they come from `CAIRN_OIDC_*` env at runtime.
    Since v0.8.2 the server **refuses to start** if either is empty, under 32
    bytes, or a recognisable placeholder (`changeme`, `example`, …) — the
    example Kubernetes `CHANGE_ME_*` values will not boot.
  - `cairn rotate-key` re-encrypts every at-rest secret (oauth tokens,
    connection secrets, signing seeds, **webhook secrets and federation private
    keys** — the last two since v0.8.2); run a dry run first and do not retire
    the previous key until it reports zero failures.
- [ ] **No dev admin surface** — the legacy token-gated `/admin/*` smoketest
      layer has been **removed from the binary**. Operator actions live on the
      admin-session-gated `/api/admin/*` surface (NATS key bootstrap/rotate,
      DLQ, geocode backfill, worker onboarding, invites). Nothing to disable.
- [ ] **TLS / proxy** — terminate TLS at a reverse proxy; set
      `CAIRN_HTTP_PUBLIC_BASE_URL` to the public https origin (drives OIDC
      redirect URIs, webhook callback URLs, password-reset + share links).
      Confirm `X-Forwarded-*` is set and set `CAIRN_INSTANCE_TRUSTED_PROXIES`
      to the proxy's address/CIDR. Since v0.8.2 this is **required** behind a
      proxy: forwarded headers are trusted only from a listed peer, so without
      it every client is bucketed under the proxy's IP (and a client cannot
      spoof `X-Forwarded-For` to dodge the rate/login limits or forge the
      audited address).
- [ ] **CSP** — shipped by the app, not the proxy (since v0.8.2). The SPA
      carries its own tailored, hash-based Content-Security-Policy in the built
      HTML, and the Go server sets a strict `default-src 'none'` CSP on backend
      (JSON/binary) responses plus the baseline headers (`nosniff`, `DENY`,
      HSTS-when-TLS). A proxy may add to this but is no longer required for it.
      If you point `VITE_MAP_STYLE_URL` at a non-default tile host, add that
      host to `connect-src` in `web/vite.config.ts`.
- [ ] **Migrations** — see below. Decide auto vs. explicit.
- [ ] **Backups** — see below. Verify a restore before you need one.
- [ ] **Email** — point `CAIRN_EMAIL_SMTP_*` at a real relay
      (`STARTTLS=true` + `SMTP_USERNAME/PASSWORD`), not the dev Mailpit catcher.
- [ ] **NATS auth-callout** — bootstrap the account key
      (`POST /api/admin/nats/bootstrap-account-key`), run NATS with
      `docker/nats-auth-callout.conf` (issuer = the returned public key), set
      `CAIRN_NATS_AUTH_CALLOUT=true` + `CAIRN_NATS_WORKER_ACCOUNT=CAIRN` on
      core, and onboard workers via enrollment tokens (not the dev anonymous
      path). See `docs/architecture.md` §4.5.
- [ ] **OAuth dynamic client registration** — `POST /oauth/register` is no
      longer anonymous (since v0.8.2): a caller needs a logged-in session/PAT or
      the operator initial access token `CAIRN_OAUTH_REGISTRATION_TOKEN`. Set
      that token only if headless/MCP clients must self-register; otherwise
      leave it unset and register through the UI.

## Migrate-on-deploy

The schema is goose migrations embedded in the binary; the running version is
checked at startup (see `cairn serve` doc: current / older+AUTO_MIGRATE /
older / newer).

- **Single-node**: set `CAIRN_DATABASE_AUTO_MIGRATE=true` — startup applies
  pending migrations, then serves.
- **Multi-replica**: leave AUTO_MIGRATE **off**. Run `cairn migrate up` as a
  discrete pipeline step (a pre-deploy job) before rolling out the new binary.
  The binary refuses to start against an older schema, which gates the rollout
  safely.
- Concurrent runs take turns through a lock row in the `goose_lock` table,
  which also works behind PgBouncer. A waiting run gives up after 5 minutes; if
  the migrating process dies, the next one takes over within 30 seconds.
- TimescaleDB note: migrations run on a dedicated **simple-protocol** pgx
  connection (continuous-aggregate DDL fails over the default prepared
  protocol) — already handled in `db.go`, but relevant if you run migrations
  out-of-band.

## Backup & restore

Three stateful stores; back up all three consistently.

1. **Postgres / TimescaleDB / PostGIS** (the source of truth — activities,
   streams hypertable + continuous aggregates, segments, metrics, users,
   encrypted secrets).
   - Use `pg_dump`/`pg_restore` or a Timescale-aware physical backup
     (`pg_basebackup` + WAL archiving / `pgBackRest`). The streams hypertable
     is large; a logical dump is slow at scale — prefer physical + PITR for
     anything sizeable.
   - **CAggs**: after a logical restore, the continuous aggregates exist but
     their refresh policies cover only a recent window. Historical buckets are
     materialised on demand by `StreamRepo.RefreshAggregates` after each
     ingest; a bulk backfill is a one-time `refresh_continuous_aggregate` over
     the historical range (see Update 2026-06-04f in the session memory).
2. **Object storage (S3/MinIO)** — archived raw blobs (`raw_blob_id`). Back up
   the bucket. Losing it disables per-source download + quota-free re-parse,
   but activities + streams survive (re-fetch from the provider restores blobs).
3. **NATS JetStream** — job/result/event streams + KV (presence, rate limits,
   manifests). These are **transient/operational**, not source of
   truth — a fresh NATS loses in-flight jobs (re-driven on the next reconcile)
   but no durable data. The one thing to preserve is the **NATS account signing
   key**, which lives encrypted in Postgres (`instance_signing_keys`), so a
   Postgres backup already covers it.

**The master key is the crown jewel.** All at-rest secrets are AES-GCM-encrypted
with `CAIRN_AUTH_MASTER_ENCRYPTION_KEY` (AAD-bound to the row). Back it up
*separately* from the database. Rotate with `cairn rotate-key --new-key=<new>`.

## Monitoring

- **Liveness**: `GET /healthz` (cheap; the container healthcheck).
- **Readiness**: `GET /readyz` — checks Postgres + (when wired) NATS + S3;
  returns 503 with a generic per-dependency status (the cause is logged, not
  echoed). Route traffic on this.
- **Metrics**: `GET /metrics` (Prometheus). Internal-only — scrape it in-cluster
  on the pod port, do **not** route it from the public ingress (the shipped
  ingress returns 404 for `/metrics`). Optionally gate it with a bearer token
  via `CAIRN_HTTP_METRICS_TOKEN`. `cairn_http_*` request counters/histograms
  (path-normalised), `go_*`/`process_*`, `cairn_build_info`. `/readyz` reports a
  generic per-dependency status; the underlying error is logged, not returned.
- **DLQ**: jobs that exhaust redelivery are captured in `dead_lettered_jobs`;
  inspect/replay via `/api/admin/dlq`. Alert on a growing DLQ.

## Known gaps (before a public 1.0)

| Gap | Status |
| --- | --- |
| **Live-provider validation** | The Strava worker's HTTP paths are unit-tested (httptest), but the full round-trip against the real Strava API — incl. its real rate limits — needs an operator session. This is the single biggest "verify in prod" item. |
| **Rate-limiter under load** | The KV CAS thundering-herd livelock that bit us in dev is **fixed** (jittered backoff + soft-deny, #80) and tested at 300 concurrent reservers. |
| **Notification retry queue** | Email/webhook sends are best-effort (fire-and-forget) with a per-event delivery audit. No automated retry yet (#78 deferred; `notification_deliveries.next_retry_at` column exists). |
| **`worker_offline` alerts** | The notification type exists but nothing creates it (needs a presence-staleness watcher + admin-broadcast recipient model). |
| **HTTP-level integration tests** | Repo-layer integration tests run in CI (real Postgres); there's no automated test that boots the server and exercises the REST surface end-to-end. |
| **Webhook account disambiguation** | When the same provider athlete is linked by two users/connections, the webhook owner-lookup can be ambiguous (#50) — needs a subscription→connection table + live Strava to build/verify. |
| **Social / multi-user** | **Shipped.** Per-field visibility, follow graph + feed, public profiles, share links, kudos + comments, clubs, moderation, quotas, delegated-admin roles (#79, #83–92). **Federation / ActivityPub shipped** (Phases 1–5, off by default — `CAIRN_FEDERATION_ENABLED` + per-user opt-in; see `docs/federation-design.md`). |

## What's deliberately out of scope

Cairn now ships a full **multi-user social layer** (#79 epic) — per-field
visibility, follow graph + feed, public profiles, share links, kudos + comments,
clubs, moderation, quotas, delegated-admin roles — and **ActivityPub federation**
(off by default). Still out of scope: hard multi-tenant isolation beyond
per-user data scoping (no per-tenant resource limits / billing), and the v2/v3
federation polish in `docs/federation-design.md` §12.6 (shared-inbox fan-out,
`Move`/account migration, key-rotation UI).
