# Changelog

All notable changes to Cairn are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/), and the project aims to follow
[Semantic Versioning](https://semver.org/). Dates are ISO-8601.

## [Unreleased]

## [0.8.2] — 2027-01-02

A security-hardening release. Runs one migration (79, purges orphaned GPS/
heart-rate stream rows and refreshes the continuous aggregates; no downtime),
no change to the worker contract — provider workers of `v0.8.x` keep working.
Two operational changes need attention before upgrading (see below): behind a
reverse proxy you must now set `CAIRN_INSTANCE_TRUSTED_PROXIES`, and the server
refuses to start with an empty, too-short or placeholder session secret or
master key.

### Security
- Permanently deleting an activity or a user now erases their GPS and
  heart-rate samples from `activity_streams` and from the continuous
  aggregates, not just the parent rows. A one-off migration purges samples
  orphaned by earlier deletes. Previously the full tracks — including home
  locations — remained in the live table and every backup.
- REST endpoints are held to the scope of the token that calls them: a personal
  access token or OAuth token now reaches only the data families its scopes
  grant, and sensitive routes require a real session. Cookie sessions are
  unaffected.
- The real client IP is resolved through `CAIRN_INSTANCE_TRUSTED_PROXIES`;
  `X-Forwarded-For` is believed only from a configured proxy, so a client can
  no longer spoof its address to evade the rate and login limits or forge the
  audited IP.
- Dynamic OAuth client registration (`POST /oauth/register`) requires
  authentication — a logged-in session/PAT or the operator initial access token
  `CAIRN_OAUTH_REGISTRATION_TOKEN`; it is never anonymous.
- OAuth refresh-token rotation is atomic and detects reuse: a token used twice,
  or a stolen token replayed after rotation, is refused and ends the whole
  token family for that user and client.
- `cairn rotate-key` now re-encrypts webhook signing secrets and federation
  private keys too; rotating the master key no longer leaves them unreadable.
- Suspended and deleted accounts are rejected for every credential type (PAT,
  OAuth, passkey, OIDC), not only password login.
- Map snapshots are keyed by the owner's privacy zones and re-rendered when a
  zone changes, and are deleted with the activity; a privacy-zone load error now
  fails closed (hides the track) instead of returning it.
- Activity projections gate the summary tier behind its category, closing a
  field leak. Secrets are validated at startup. `/metrics` can be gated with
  `CAIRN_HTTP_METRICS_TOKEN` and is no longer routed by the example ingress;
  `/readyz` returns a generic per-dependency status.

### Changed
- Uploaded GPX files are streamed with a 200k track-point ceiling and TCX/FIT
  are bounded likewise; image decoding is held to a concurrency limit — one
  upload can no longer exhaust the server's memory.
- Inbound-webhook and internal JetStream streams carry per-message and (for the
  unauthenticated webhook stream) on-disk size caps
  (`CAIRN_NATS_WEBHOOK_STREAM_MAX_BYTES`).
- The example Kubernetes manifests no longer hard-code a private StorageClass,
  ship a NetworkPolicy that fences the NATS job bus to core and the workers, and
  keep `/metrics` off the public ingress.

## [0.8.1] — 2026-12-29

No migration, no change to the configuration or to the worker contract:
provider workers of `v0.8.x` keep working.

### Added
- A page for a multisport event, under "Whole event" in the activity list and
  on the activity page of each leg. It shows every activity of the event in
  the order it was done, the transitions included, with time, distance and
  elevation of each and what they add up to.

### Changed
- The activity list shows the legs of a multisport event together: one block
  with the sports, the distance and time they add up to, and each leg as a row
  in the order it was done. Before, the legs were separate rows with a badge,
  newest first. A leg that a filter leaves alone stays a row of its own, and
  the distance and time on the block are those of the legs shown, so they
  leave the transitions out. This applies while the list is sorted by date;
  sorted by distance, duration, elevation or speed, each leg is a row where
  that order puts it.
- The activity page of a leg names the distance and time of the whole event,
  transitions included, next to "leg 2 of 3".

## [0.8.0] — 2026-12-27

Runs one migration (78, adds three nullable columns and one index to
`activities` and allows the new `transition` type; no downtime), no change to
the configuration. A new minor version of the worker contract: provider
workers must be upgraded to their `v0.8.x` release together with the server,
workers of `v0.7.x` are refused. Uploaded files keep their laps, pauses and
sports, and a multisport recording becomes one activity per leg.

### Added
- Multisport. An uploaded FIT file with several sessions (a triathlon, a
  duathlon, a brick workout) or a TCX file with several activities becomes one
  activity per leg instead of one activity mixing all sports. The legs are
  linked: the activity page shows "leg 2 of 3" with links to the others, and
  the activity list marks them with a badge. Each leg counts as one activity
  for the quota; a file whose legs do not all fit is refused as a whole.
- The change-over between two legs is an activity of the new type
  `transition`. It appears only inside its multisport event: not in the
  activity list, totals, statistics, training load, records, heatmap, feeds,
  notifications or federation, it does not count against the quota, and it is
  never merged with an activity of another provider.
- Uploaded FIT and TCX files keep their laps. Before, laps showed only for
  activities imported by a provider worker.
- An uploaded FIT file without samples (recorded without a position, such as
  an indoor workout) becomes an activity from its session: start, duration,
  pauses and laps. Before, such a file was refused.
- API: `Activity.multisport` (group, leg number, leg count),
  `ActivityService.ListMultisportLegs`, `UploadActivityResponse.activity_ids`
  (every activity the file produced; `activity_id` stays the first),
  `ACTIVITY_TYPE_TRANSITION`, and the fields `multisport_group`,
  `multisport_leg_index` and `multisport_leg_count` on
  `ActivitySourcePayload` for provider workers. REST: `activity_ids` in the
  upload response, `GET /api/activities/{id}/legs`, and `multisport_leg` /
  `multisport_legs` in the activity feed.

### Changed
- Uploaded FIT files: the moving time comes from the recording's pause and
  resume events (before, it equalled the elapsed time), the sport and
  sub-sport of the session set type and discipline for all sports Cairn knows
  (before, only ride, run, swim, hike and walk), and the time zone comes from
  the device's clock offset when the file has one (before, always UTC).
- Uploading a multisport file ignores the sport hint of the upload request;
  tags apply to every leg.
- A multisport file uploaded before this version stays one activity until the
  same file is uploaded again; then the first leg replaces it and the other
  legs are added.

### Fixed
- Imported activities of ten sports (snowboard, skate, kayak, SUP, surf, golf,
  climb, tennis, elliptical, wheelchair) were stored as generic workouts,
  whatever the provider worker sent.
- Two users uploading the same file: the second upload updated the first
  user's activity instead of creating one for the second user.
- Uploaded files with samples that have no GPS position (tunnel, indoor part,
  late GPS fix) no longer draw a line to latitude 0, longitude 0; the samples
  are stored without a position, and the distance skips the gap.
- Deleting an activity for good no longer deletes an original file that
  another activity's source still references.
- Servers or `cairn migrate` runs that start at the same time no longer race
  through the same migrations, where one could fail with a duplicate-key
  error. They take turns through a lock row in a new `goose_lock` table, which
  is created on the next migration and also works behind PgBouncer in
  transaction mode. A waiting run gives up after 5 minutes.

## [0.7.7] — 2026-12-11

Runs one migration (77, adds a nullable column; no downtime), no change to the
configuration. Accounts whose login can no longer be renewed are now flagged
and paused, and reconnecting them works. Right after upgrading, accounts whose
token is already dead get flagged on their next refresh and send one
notification email.

### Fixed
- `make test-integration` passes on a fresh test database. `go test` runs
  packages in parallel, and the ones sharing `CAIRN_TEST_DATABASE_URL` applied
  the first migrations at the same time, failing with `duplicate key value
  violates unique constraint "pg_extension_name_index"` and similar until the
  schema existed. The test helpers now migrate under a Postgres advisory lock,
  so any `go test -tags integration` invocation is safe (#314).
- Reconnecting an OAuth connection such as Strava that was already linked now
  saves the new login. The token write only accepted a first-time token, so
  every reconnect failed with "could not save token" while the account was
  already reset to active: it kept the old, often revoked, token and imports
  kept failing. A reconnect now replaces the stored token, and the account and
  its token are saved together or not at all. A provider that issues no new
  refresh token on reconnect keeps the stored one. Token refreshes by the
  workers still reject a write that lost the race against a concurrent
  refresh (#316).
- An OAuth account whose login can no longer be renewed is now flagged as
  needing re-authorisation. The flag was written with a status the database
  rejects, so the write always failed, the worker's report was only logged,
  and the account looked healthy while its imports failed. It is now stored as
  `auth_invalid`: the connections page shows a "Needs reauth" badge, scheduled
  syncs and queued (pending) imports pause, workers are told the account needs
  re-authorisation, and you get one re-authorisation notification.
  Reconnecting makes the account active again and resumes the queued imports;
  as before, a reconnect also re-activates an account an admin had disabled.
  A report from a refresh that raced a newer token (another worker's refresh,
  or a reconnect within the last two minutes) no longer flags the account.
  Right after upgrading, accounts whose token is already dead get flagged on
  their next refresh and send one notification email. Migration 77 adds the
  column that records when a token was stored (#316).

### Changed
- A flagged credential account such as Garmin no longer hands its login to
  the worker, and saving a new login or password on its connection makes it
  active again. Nothing flags credential accounts yet; this prepares for
  workers that report a rejected login.

## [0.7.6] — 2026-12-11

Drop-in for 0.7.5: no migration, no change to the configuration. Built with
Go 1.27.5, which fixes six standard-library vulnerabilities. Editing a Garmin
connection's email now updates its account as well; together with Garmin
worker 0.7.2, the corrected login is used without a worker restart. Thanks to
@ccronemberger for the report (#299).

### Fixed
- `make` targets work when a version manager such as mise or asdf exports
  `GOROOT` for a different Go than the toolchain in `go.mod`. Since 0.7.5 put
  that toolchain first on `PATH`, `make lint` and the pre-push `make check`
  failed there with `compile: version … does not match`. The Makefile now
  exports the toolchain's `GOROOT`.
- Editing the login of a credential connection such as Garmin now updates its
  account too (#299, reported by @ccronemberger). The account kept the email
  the connection was created with, so a corrected typo never showed up. A
  login already used by another of your accounts for that provider on the
  same worker pool is refused with an error instead of being saved halfway.

### Security
- Cleared the moderate and low Dependabot findings in the web build tooling
  (#294, #295): `glob` pinned to ^15.0.0 and `minimatch` to ^11.0.10 with npm
  overrides, since `license-checker-rseidelsohn` pins an `@npmcli/arborist`
  that holds unpatched `glob` 13 and `minimatch` 10. Neither package ships in
  the image.
- Built with Go 1.27.5 (#310), which fixes GO-2026-7037, -7038, -7039, -7049,
  -7051 and -7052 in `net/http`, `mime/multipart` and `encoding/json`:
  excessive allocations or CPU from crafted form, media-type and IDNA input,
  and an HTTPS-proxy connection-pooling flaw in the HTTP client.

## [0.7.5] — 2026-12-03

Drop-in for 0.7.4: no migration, no change to the configuration. The web app
tells an unreachable server apart from an empty answer, and a fresh checkout
runs with less setup. Thanks to @ccronemberger, who reported both (#241,
#267) and contributed the setup work (#273), the first contribution to Cairn
from outside the project. 🎉

### Fixed
- The web app no longer mistakes an unreachable server for an answer (#267).
  With the API down, the app showed you as signed out, Login showed no sign-in
  methods, and lists and stats showed their "nothing here yet" states. Every
  page now shows one banner instead. It retries on its own, with back-off up to
  30 s, and has a "Retry now" button. Once the server answers again, the page
  reloads its data. When the server is up but a request fails, the page shows
  that error where the data would be. Empty states only appear after a
  successful response.
- Several failed requests in the web app went unreported:
  - forgot password said a reset link was on its way;
  - reporting a user always said it was submitted;
  - hiding an activity (moderation) reported success;
  - a photo upload's result was ignored.

  Each now shows the server's error. Settings pages whose load failed showed
  defaults, and saving them would have overwritten the stored merge policy or
  quiet hours. They now show the error instead of the form.

### Changed
- First-run development setup (#241, #273, by @ccronemberger):
  - `make run` reads `dev.env` when it exists, like `make dev-server` and
    `make dev-web`; its values take precedence over variables exported in the
    shell.
  - `make dev-web` installs the web dependencies and generates the TypeScript
    protobuf stubs when they are missing, so it works on a fresh checkout.
  - `protoc-gen-es` is a pinned web devDependency and `make proto` finds it
    and the Go plugins on its own; a global npm install and `PATH` changes are
    no longer needed. `make` puts the active Go toolchain first on `PATH`, so
    `govulncheck` no longer fails when another `go` binary comes first.
  - README, `docs/run-local.md` and `CONTRIBUTING.md` no longer refer to the
    Strava worker as part of this repository (it lives in
    `cairn-provider-strava`), name the right bootstrap-admin variables
    (`CAIRN_INSTANCE_BOOTSTRAP_ADMIN_*`) and list the Node.js prerequisite.
- Go dependencies: `nats.go` 1.56.0, `goose` 3.30.2, AWS SDK (`s3` 1.117.0,
  `smithy-go` 1.28.11), `golang-jwt` 5.4.0. `golang-jwt` is reached only
  through `go-webauthn`; its stricter token parsing does not affect sign-in.
- Build toolchain: Node.js 26.14.0.

### Security
- Cleared the high and critical `npm audit` findings in the web build tooling:
  `cross-spawn` 7.1.2, and `tar` pinned to 8.1.0 with an npm override until
  `pacote` and `node-gyp` accept `tar` 8. Neither package ships in the image.

## [0.7.4] — 2026-11-20

Drop-in for 0.7.3: no migration, no change to the configuration. Server
streams work over HTTP for the first time.

### Fixed
- Server streams did not work over HTTP in any release from 0.6.0, where they
  were added, to 0.7.3: `StreamActivityEvents`, `StreamNotifications` and
  `StreamAdminEvents` answered `200` with a single error frame,
  `internal: *main.statusWriter does not implement http.Flusher`, and closed.
  The request-metrics middleware wrapped the response writer without passing
  on flushing or the write-deadline control; it does now, so a stream stays
  open and is exempt from `CAIRN_HTTP_WRITE_TIMEOUT` as documented. The web
  app does not use these streams and was not affected.

### Changed
- The three server streams send their response headers as soon as the
  subscription is in place instead of with the first event. A client that
  waits for the headers sees the stream open at once, not up to 30 s later
  with the first heartbeat, and every event from then on reaches it.
- The dev stack (`docker-compose.dev.yml`) and the Kubernetes manifest
  (`deploy/k8s/minio.yaml`) run `pgsty/silo`, the community-maintained MinIO
  fork, at `RELEASE.2026-11-12T00-00-00Z`. The pinned `minio/minio` image can
  no longer be pulled, so `make dev-up` failed on a machine without it cached.
  Silo keeps the S3 API, the `MINIO_*` variables and the health routes;
  service names, volumes, secrets and `CAIRN_STORAGE_*` stay as they are. It
  documents the same on-disk format, but an existing MinIO volume was not
  tested against it: back the volume up before switching the image.
- Dev stack: Mailpit 1.34. The build-base toolchain image builds on a newer
  `debian:bookworm-slim` digest.

## [0.7.3] — 2026-11-20

Drop-in for 0.7.2: security and dependency updates, no migration, no change
to the API or the configuration.

### Security
- Built with Go 1.27.4, which fixes a crash of HTTP/1 servers caused by a
  header race in `net/http`'s `MaxBytesReader` (GO-2026-6859,
  CVE-2026-97054). The build-base toolchain image carries the same Go, so
  workers built on it get the fix with their next release.
- `golang.org/x/crypto` 0.59.0 (GO-2026-5932, the unmaintained `openpgp`
  package). Cairn uses `argon2` from this module only.

### Changed
- Go modules: pgx 5.13.0, goose 3.30.1, nats-server 2.15.3 with nats/jwt
  2.8.3 and nkeys 0.4.17, go-jose 4.1.9, go-mail 0.8.2, the AWS SDK for S3,
  `golang.org/x/image` 0.48.0 and `golang.org/x/oauth2` 0.38.0.
- Web app: SvelteKit 3.2.0 with adapter-node 6.0.2, Tailwind CSS 4.3.5 and
  Vite 8.3.8.
- Renovate writes `web/package-lock.json` with npm 11, like CI. npm 12 cannot
  update the lock file while it holds `@tailwindcss/oxide-wasm32-wasi`
  (npm/cli#9800), which left web dependency updates without a lock file. A
  rule keeps Renovate from raising that constraint by itself again.

## [0.7.2] — 2026-11-07

Drop-in for 0.7.1 with one migration (00076, adds a column; existing API
tokens keep working). MCP clients re-authorize once.

### Fixed
- MCP clients that look for a server-to-client stream (Claude.ai, the MCP
  TypeScript SDK) never connected: an authenticated `GET /mcp` answered `401`,
  which they read as a rejected token, so they refreshed and retried without
  end. It now answers `405`, the Streamable HTTP signal for "no stream".
- The MCP endpoint has its own protected-resource metadata at
  `/.well-known/oauth-protected-resource/mcp`: `resource` is `<base>/mcp` and
  `scopes_supported` lists only what the tools use (`activities:read`,
  `profile:read`), so clients no longer ask for write scopes. Its `401` points
  there, and a rejected token adds `error="invalid_token"`.
- Unknown `/.well-known/` paths answer `404` instead of the web app's HTML.

### Changed
- OAuth tokens are bound to one resource (RFC 8707). Authorize, token and
  refresh requests take `resource`: the base URL (the API) or `<base>/mcp`;
  anything else is `invalid_target`. The MCP endpoint accepts only tokens
  issued for it, and the REST/Connect API refuses those. A request without
  `resource` gets an API token as before; MCP tokens issued before 0.7.2 are
  refused at `/mcp`.

## [0.7.1] — 2026-11-06

Drop-in for 0.7.0: no migration, 0.7 workers keep working.

### Added
- The Health page lists everything in the metrics store below the daily
  health cards: the newest value of every key, grouped into reserved keys
  and one group per provider, with a sparkline over the selected period for
  numbers and the fields of structured values (sleep stages as minutes per
  stage). Selecting
  a metric shows its last 30 entries with provider, worker, version and
  external id. Units come from the key's suffix (`_pct`, `_bpm`, `_min`, …);
  day values stamped at 00:00 UTC show their calendar day in every timezone.

### Fixed
- The `CAIRN_WEBHOOKS` stream captures only `cairn.webhooks.*.event`, not the
  GET verify request/reply: it answered with its pub-ack before the worker
  could (Strava's `hub.challenge` never echoed back) and kept every verify
  request until MaxAge. Core applies the narrowed subject to an existing
  stream on start.
- `cmd/worker-conformance --active` awaited the reconcile result on the
  pre-pool subject `cairn.results.reconcile.<provider>.<account>` and so
  reported every 0.5+ worker, which publishes on
  `cairn.results.reconcile.<provider>.<pool>.<account>` (docs/adr/0006), as
  "no reconcile result".
- Worker METRIC events are no longer dropped. Time-series data-type keys
  (`Steps`, `HRV`, `RestingHR`, `Sleep`, `Weight`, `WaterIntake`) still feed
  the health series, now keyed by the ref's `external_id` and with
  `value_json` kept as `value_struct`; every other key (reserved keys such as
  `spo2_pct` or `sleep_stages`, provider-namespaced keys such as
  `whoop.recovery_score`) lands in the `metrics` store (`GET /api/metrics`,
  `MetricsService`) with provider, account, external id (derived from key and
  timestamp when the worker sends none) and worker name/version. A metric
  core still refuses is logged at Warn and counted in
  `cairn_worker_metrics_refused_total`; `cairn_worker_metrics_stored_total`
  counts the stored ones.
- A METRIC event is stored only for its ref's account: the account must
  belong to the ref's user and provider and be served by the result's pool
  (docs/adr/0006), else it is refused as `account_mismatch`
  (`bad_external_account_id` when the ref has none). Previously any worker
  could write health samples for any user id.
- A health sample saved with an external id replaces the row of the same
  user, type, instant and provider stored without one, so re-imports replace
  the rows written before samples carried their external id.

### Changed
- A transient storage error on a METRIC event NAKs the result for
  redelivery instead of logging and losing the metric; both stores upsert on
  their natural key, so the redelivery adds no rows.

## [0.7.0] — 2026-11-05

Contract change: core 0.7 needs 0.7 workers (docs/adr/0005); release the
workers with it.

### Added
- Provider knowledge comes from the workers: a manifest's `provider_meta`
  (display name, auth method, OAuth authorize endpoint, scopes, PKCE, extra
  authorize parameters, connect-form field labels, activity link template,
  setup docs link) is stored in the new `providers` table (migration 00075),
  bound to the first package that published it. Migration seeds Strava and
  Garmin so existing connections keep working until their 0.7 workers
  publish.
- The connect form labels its two credential slots from the provider's
  `config_fields`; `GET /api/connections` and `ListAvailableProviders` carry
  them.
- Health metrics import on a schedule: alongside reconcile, core publishes
  `import_metrics` once a day per account whose pool declares a metric data
  type (a day of overlap, 30 days on the first run). The manual "Import
  health" refuses pools that declare none, like gear.
- `GET /api/accounts` lists what each pool reads (`worker_pools[].reads`);
  the Sync gear / Import health buttons follow it instead of the provider
  name. The Connect `WorkerPoolInfo` carries the same `reads`.
- Admin: `GET /api/admin/providers` lists the declared providers with the
  package each is bound to; `DELETE /api/admin/providers/{provider}` unbinds
  one so another package can take it over (the live manifests are
  re-applied at once). The admin page has a Providers panel for it; the
  action is audited as `provider.unbound`.

### Changed
- The OAuth authorization-code exchange runs in the provider's pool
  (`cairn.oauth.<provider>.<worker_name>.exchange`, granted by the template):
  core builds the authorize URL (PKCE S256 when declared), keeps state, and
  stores the tokens and provider account id the pool returns. The
  compiled-in Strava/Garmin registry and core's Strava-shaped code exchange
  are gone.
- Worker request/reply responders (`cairn.tokens.<provider>.*`,
  `cairn.creds.<provider>.get`, `cairn.blobs.presign_*.<provider>`) take the
  provider from the subject and refuse accounts and blob keys of other
  providers. `cairn.creds.*.get` serves every credential provider, not only
  Garmin; its reply carries `client_id`/`client_secret` (`email`/`password`
  stay as aliases until 0.8).
- Every blob key a worker hands back (`presign_download`, `payload_ref`,
  `raw_blob_id`, attachments) must follow the documented layout under the
  worker's provider; others are refused.
- The webhook path token is the pool's worker key, `/webhooks/{worker_key}`
  (it always was; the route and docs now say so).
- Forwarded webhook events are deduplicated by body hash, not by second.

### Removed
- `docker/nats-auth-callout.conf` no longer carries the seedless placeholder
  nkey user that only the Strava worker <= 0.3.0 needed.
- The pre-0.5 provider-scoped job subjects `cairn.jobs.<job>.<provider>` are
  no longer granted; workers drain their pool subjects only.
- The `cairn.accounts.lookup_by_provider_ext` responder; workers use
  `cairn.accounts.lookup.<provider>.<worker_name>`.
- The `cairn_blob_handles` KV bucket: bootstrapped since the first design,
  never written or granted. Delete it by hand on existing deployments if you
  want it gone (`nats kv del cairn_blob_handles`).

## [0.6.3] — 2026-11-01

Web-UI-only patch; the 0.6.x workers stay compatible.

### Added
- A thin loading bar at the top of the page while a request or page change
  takes longer than 300 ms (the heatmap, long lists, uploads). Faster
  responses show nothing.
- The heatmap has a basemap switch (Dark / Light / Standard), remembered per
  browser. The build-time `VITE_MAP_STYLE_DARK_URL` and
  `VITE_MAP_STYLE_LIGHT_URL` override the variants; with only
  `VITE_MAP_STYLE_URL` set, they use that style instead of OpenFreeMap.
- The heatmap's track color is adjustable with a hue slider, starting at the
  default orange and remembered per browser.

### Changed
- The heatmap opens on a dark, low-detail basemap so the tracks stand out.

## [0.6.2] — 2026-10-31

Core-only patch; the 0.6.x workers stay compatible. Run
`cairn attachments backfill-variants` once after upgrading.

### Fixed
- The logout button signs out: a browser `POST /auth/logout` now redirects to
  `/login` (303) instead of answering 204 and leaving the page signed in.
  API clients still get 204.
- Strava webhooks reach the right account when several athletes share one
  Strava app. One push subscription covers every athlete of an app, and the
  first account it was recorded on received every event of the app; lookups
  now match subscription and athlete together, and a lookup that still fits
  several accounts answers `{"error":"ambiguous"}` (the worker drops the
  event, reconcile picks it up) instead of picking one.
- Segment efforts and leaderboards no longer show other athletes' private,
  admin-hidden or deleted efforts. Each row is checked against the visibility
  model, so another athlete's efforts appear only when their activity shares
  the `segments` category with the viewer (followers by default, not the
  public audience).
- The `followers` activity privacy is enforced: non-followers no longer see
  a followers-only activity's public summary (profile, club feed, projected
  view, map image, federation).
- Kudos and comments are refused on private, admin-hidden and deleted
  activities; deleted activities are no longer readable through the projected
  view or a share link.
- Non-owners get re-encoded photo variants only; the original upload, which
  can carry EXIF GPS, is owner-only. Small photos now get a medium variant
  too; run `cairn attachments backfill-variants` once to cover older ones.
- Follower and following lists respect blocks and non-public profiles.
- A share link now also opens the activity's map image and photos
  (`?share=<token>`).
- Federated posts carry only what the owner shares with the public audience
  (no map image unless `map` is public).
- A workout whose second source merges into an existing activity no longer
  runs its follow-ups, live events, federation and photo attachment against
  the dissolved singleton; the ingest result names the surviving activity.
- Ingest and re-clustering take a per-user lock, so concurrent imports on
  several instances cannot regroup one user's sources from stale snapshots.
- A panic in a result handler, follow-up, maintenance job or background
  loop is logged (loops restart) instead of crashing the server.
- Transient ingest failures retry with back-off (5 s, 15 s, 45 s, …) instead
  of five immediate redeliveries, so a short database outage no longer
  dead-letters imports.
- Terminated result/event messages are recorded in the dead-letter table
  with their reason; dead letters carry the payload when the stream still
  holds it.

### Changed
- Follow-ups of an import or edit (best efforts, segment matches, training
  load, PR notifications, federation) run from a durable event
  (`cairn.events.activity.changed`, consumer `activity-follow-ups`) when NATS
  is wired: uploads, manual entry and edits answer without waiting, derived
  data lands a moment later, failed follow-ups are retried with back-off and
  dead-lettered instead of only logged, and a client disconnect no longer
  cancels them.
- Hiding an unknown activity (`POST /api/admin/activities/{id}/hide`,
  Connect `SetActivityHidden`) answers 404 / NotFound instead of success.
- An upload with type/tag hints now also emits the `activity.updated` live
  event, like any other edit.
- Admins can no longer reactivate a soft-deleted user through the status
  API; user status changes follow one transition table.
- Ingest, re-merge after edits and source-from share one write path
  (`internal/usecase/pipeline`). Detaching or deleting a source, pinning a
  field and removing a connection now refresh training load (previously
  only the merge was recomputed).
- "Source data from another activity" is one transaction: a failure (e.g. a
  donor without a route) no longer leaves an orphaned derived source, and
  the borrowed route now gets best efforts, segment matches and training
  load.
- Detach and delete fail when the source can't be added to the denylist,
  instead of letting the next sync bring the activity back.
- The REST API moved out of the server's main package into
  `internal/adapter/primary/rest` (plus `activitypub`, `mcp` and `workerrpc`
  adapters); every handler goes through use cases. Paths, status codes and
  JSON shapes are unchanged; JSON request bodies are now capped at 1 MiB
  everywhere.
- Connecting a provider account that another cairn user already links is
  refused (`/connections?error=already_linked`): webhooks name only the
  athlete, so two holders could not be told apart.
- `POST /oauth/register` now sends `Content-Type: application/json`.
- `recompute_activity_merges` re-clusters each activity's time bucket before
  re-merging it, which repairs groupings a failed re-cluster left behind.

### Added
- Possible duplicates in the review queue: when one provider pool imports the
  same workout twice (a re-upload on Strava, a Garmin re-sync under a new id),
  the matcher still keeps them apart but now lists the pair as
  "Possible duplicate" with **Merge** and **Keep both**. REST review items
  carry `kind` (`merge` | `duplicate`) and `duplicate_of`;
  `POST /api/activities/{id}/reviewed` with `{"duplicate_of": "<id>"}` keeps
  both for good. Connect `ReviewItem` gains `kind` and `duplicate_of_id`.
  Migration 00074.

## [0.6.1] — 2026-10-30

Core-only patch; the 0.6.0 workers stay compatible. Instances without object
storage credentials must now set `CAIRN_STORAGE_DRIVER=none` to start.

### Changed
- Object storage is required by default. `CAIRN_STORAGE_DRIVER` (new, `s3`)
  refuses to start without `CAIRN_STORAGE_ACCESS_KEY_ID` /
  `CAIRN_STORAGE_SECRET_ACCESS_KEY` instead of silently coming up without a
  blob store, which since 0.5 made every claim-checked worker result
  dead-letter. `CAIRN_STORAGE_DRIVER=none` is the explicit opt-out for
  API-only or development instances: logged at Error on start, reported as
  Degraded by the health probe with the consequences spelled out.

## [0.6.0] — 2026-10-29

Needs no worker upgrade: the worker contract (`cairn.worker.v1`) is unchanged
since 0.5.0. Three new migrations (00071–00073) run on start. OAuth clients
that call `QueryMetricSeries` now need `training:read` instead of
`training:write`.

### Added
- `MetricsService` store RPCs: `GetLatestMetrics`, `QueryMetricSeries`
  (TimescaleDB buckets, avg/min/max/sum/last/first/count, capped by
  `max_points`), `UpsertMetric` (manual entry, natural-key dedup),
  `DeleteMetric`, `BulkUpsertMetrics` (≤1000 rows) and `GetUserContext`
  (stored measurements, athlete profile for the gaps, merge policies).
  `ListMetrics` honours every filter and pages in SQL. REST twins under
  `/api/metrics` (`GET`, `/latest`, `/series`, `/context`, `PUT`, `/bulk`,
  `DELETE /{id}`).
- `ExternalAccountService.DeleteExternalAccount` / `DELETE /api/accounts/{id}`:
  sources are detached, activities with other sources re-merge, orphans are
  soft-deleted only with `delete_exclusive_activities`, then the row goes
  (queue, import events, gear and mirrored segments cascade).
  `RotateWebhookToken` / `POST /api/accounts/{id}/webhook-token/rotate`
  replaces the per-account signing secret; subscriptions are worker-owned,
  so no re-registration job is queued.
- `NotificationService.ListNotificationPreferences` /
  `UpdateNotificationPreferences` on the same use-case as
  `/api/notifications/preferences` (email channel, resolved defaults).
- `StreamAdminEvents` now carries every type in the enum: worker degraded
  (release incompatible with the core), provider conflict (two sources of
  one provider kept apart by the recluster), auth flood and system health
  degraded (minute probe leaving "healthy").
- Password sign-in guard: every failure is audited (`auth.login_failed`);
  ten failures per identifier or twenty per address within ten minutes lock
  the key for ten minutes (`/login?error=too_many_attempts`) and raise the
  auth-flood admin event.
- Device authorization grant (RFC 8628): `POST /oauth/device_authorization`
  issues a code pair, the token endpoint accepts
  `urn:ietf:params:oauth:grant-type:device_code` with `authorization_pending`,
  `slow_down`, `access_denied` and `expired_token`, and the signed-in side
  approves on the new `/oauth/device` page or through
  `AuthService.LookupDeviceAuthorization` / `DecideDeviceAuthorization` under
  the new `devices:read` / `devices:write` scopes. An OAuth approver can grant
  at most its own scopes. Dynamically registered clients get the grant by
  default; `CAIRN_AUTH_OAUTH_DEVICE_CODE_TTL` (10m) and
  `CAIRN_AUTH_OAUTH_DEVICE_POLL_INTERVAL` (5s) tune it.
- `AuthService` account RPCs: `CreatePersonalAccessToken`,
  `ListPersonalAccessTokens`, `RevokePersonalAccessToken`, `ChangePassword`,
  `RequestPasswordReset`, `ConfirmPasswordReset`, `ListSessions`,
  `RevokeSession`, `ListLinkedIdentities`, `UnlinkOIDCIdentity` and
  `UpdateProfile`. REST gains the missing twins: `POST /auth/password/change`,
  `GET|DELETE /api/sessions[/{id}]`, `GET|DELETE /api/identities[/{id}]` and
  `PUT /api/profile`; `/api/pats` and `/auth/password/{forgot,reset}` now run
  on the same use cases (`internal/usecase/account`). A password change ends
  the user's other sessions, a reset ends all of them; the last sign-in
  method cannot be unlinked; email changes are refused on both surfaces.
- `ActivityService.StreamActivityEvents`: a per-user live feed of import,
  reimport, activity, source and PR events (30 s heartbeat), fed by the ingest
  router, uploads, source actions and the PR dispatcher.
- Custom best-effort windows (`ListCustomBestEfforts`, `CreateCustomBestEffort`,
  `DeleteCustomBestEffort`; REST `/api/records/custom`) with a backfill over
  the user's activities of that type.
- Source reimport previews (`PreviewSourceReimport`, `GetSourcePreview`,
  `CommitSourcePreview`; REST `/api/sources/{id}/preview…`): a re-parse lands
  in a preview row with a field-level diff before it touches the activity.
- Native segment authoring and discovery (`CreateSegment`, `UpdateSegment`,
  `DeleteSegment`, `ListSegments`, `SearchSegments`, `ListSegmentEfforts`,
  `GetSegmentLeaderboard`, `RematchSegment`; REST `/api/segments…`).
- Authorized apps: `ListAuthorizedApps` / `RevokeAuthorizedApp`, REST
  `GET|DELETE /api/oauth/apps[/{client_id}]` and a web settings section that
  revokes an OAuth client's grants and tokens.
- Passkey as a second factor: a per-user toggle (`SetPasskeySecondFactor`,
  `PUT /api/passkeys/second-factor`); a password login then returns a
  challenge that a passkey assertion satisfies (`Complete2FA` on Connect,
  `POST /auth/2fa/complete` on REST).
- `AdminService` is now a full twin of `/api/admin/*`: user management with
  an audit log (`ListAuditEntries`, `GetUser`, `CreateUser`, `UpdateUser`,
  `ChangeUserRole`, `SetUserStatus`, `DeleteUser`, `ResetUserPassword`,
  `RevokeUserCredentials`, `SetUserQuota`), instance settings, test email,
  invites, system health, import-queue jobs and dead letters, orphaned
  sources, worker fleet and enrollments, moderation reports and federation
  blocks, instance merge defaults, operator actions (geocode backfill, gear
  totals, NATS keys), webhook signing tokens (`ListWebhookSigningTokens`,
  `BulkRotateWebhookSigningTokens`), `StreamAdminEvents` (worker
  registered/offline/deregistered, dead-lettered jobs, user created or
  suspended) and `TriggerMaintenance` with `ListMaintenanceJobs` /
  `CancelMaintenanceJob`: rematch segments, recompute best efforts, merges or
  training load, purge soft-deleted activities older than 30 days and collect
  unreferenced raw-upload and attachment blobs, one in-process job at a time.
- CI publishes `buf.build/cairn/api` on release tags once `BUF_TOKEN` and the
  `BUF_PUSH` repository variable are set (the job is skipped until then).
- `SocialService` reads: `ListFollowingFeed`, `ListClubs`, `GetClub`,
  `ListClubMembers`, `ListClubFeed`, `GetProfile`, `GetProjectedActivity`,
  `GetSharedActivity` (public, the token is the authorization) and
  `ListReviewQueue`, the counterparts of `/api/feed/following`,
  `/api/clubs…`, `/api/profiles/{username}`,
  `/api/activities/{id}/projected`, `/api/shared/{token}` and
  `/api/review-queue`. Private clubs and closed profiles answer
  PermissionDenied, blocked or unknown ones NotFound, like REST.
- `NotificationService.CountUnreadNotifications` and `StreamNotifications`
  (server stream of new events with a 30 s heartbeat; fed by an in-process
  hub every notification producer publishes to).
- `ExternalAccountService` is mounted: `ListExternalAccounts` with the sync
  status of each account (imported/provider totals, watermark, discovering,
  rate limits and live budget, queue counts, pools, out-of-date sources),
  `ListAvailableProviders`, new `ListConnections`, `ListSyncHistory` and
  `ListQueueItems`, and the account toggles `UpdateExternalAccountConfig`
  (poll interval, label), `SetExternalAccountEnabled` (auto import) and
  `TriggerSync` (full discovery). Linking an account stays the browser OAuth
  flow on REST.
- `StatsService.GetStats`, `GetTrainingLoad`, `GetBestEffortHistory` and
  `GetHeatmap` (tracks as encoded polylines), the counterparts of
  `/api/stats`, `/api/analysis`, `/api/best-efforts/history` and
  `/api/activities/heatmap`.
- `SegmentService` is mounted: `ListMySegments` (the segments landing page),
  `GetSegment` (with the caller's efforts as `top_efforts`) and
  `ListMySegmentEfforts`. Native segment authoring and instance leaderboards
  stay planned (no REST counterpart yet either).
- `MetricsService` is mounted: `ListMetrics` (one key at a time),
  `ListHealthSeries` (`/api/health`), `ListAthleteMetrics`,
  `UpsertAthleteMetric` and `DeleteAthleteMetric` (`/api/athlete/metrics`).
- `SettingsService` is mounted over what core stores today: `GetSettings`,
  `UpdateSettings` (field mask `merge_policy_by_activity_type`) and
  `ResetSettingsSection` (merge policies), the counterparts of
  `/api/settings/merge-policy`.
- Per-activity detail RPCs on `ActivityService`: `ListLaps`,
  `GetActivityZones` (time in HR/power zones + aerobic decoupling),
  `ListActivitySegmentEfforts`, `ListSimilarActivities`, `GetMergedStream`,
  `ListKudos`, `ListComments`, `GetActivityManageInfo` (source insights and
  merge provenance) and `GetParsedSource`, the counterparts of the
  `/api/activities/{id}/…` detail routes. `ActivityLap` gains
  `start_offset_s` and `elevation_loss_m`. The zone computation, the
  same-route grouping, the manage insights and the re-parse eligibility
  rules moved into the domain; REST and Connect render the same results.
- `ActivityService.SearchActivities`: the faceted, filterable, sortable list
  behind the web feed (`ActivityFilter` with the full filter bar, facets,
  paging), the Connect counterpart of `GET /api/activities/feed`.
  `ActivitySort` gains `ELEVATION_DESC` and `SPEED_DESC`; `Activity` gains
  `gear_unset`.
- New `StatsService.GetOverview` (dashboard totals, per-sport breakdown,
  newest activities, this/last week with ranges) and `SocialService.ListHomeFeed`
  (own, following and federated rows, projected per the visibility model),
  the counterparts of `GET /api/overview` and `GET /api/feed/home`. Shared
  messages `Facet`, `Totals`, `UserCard`, `ProjectedActivity`, `FeedItem`.
  The REST handlers now render from the same use cases (`usecase/view`).
- Signed binary-content URLs. Photos, static course images and exports are
  handed out as short-lived `ContentUrl`s a client fetches with a plain GET:
  `ActivityService.ListAttachments` (original/medium/thumb + blurhash),
  `GetActivityMapImage`, `GetExportOptions`, `ExportActivity` (rendered on
  GET), and `Activity.map_image` + `map_image_etag` on every activity with a
  track. Stored objects are presigned on `CAIRN_STORAGE_PUBLIC_ENDPOINT` when
  set; otherwise, and always for rendered content, the URL points at the new
  `GET /content/{token}` route (HMAC-signed claims, 15 min). `PUT
  /content/{token}` is the upload counterpart `PresignActivityUpload` uses
  when no public endpoint exists, so the two-step upload works everywhere.
  REST `/api/activities/{id}/attachments` now also carries `urls` per
  variant and `blurhash`.
- Photo variants: uploads and worker-mirrored photos get a 320 px thumb and
  a 1280 px medium JPEG plus a blurhash (migration 00068; pure Go, cgo-free).
  `cairn attachments backfill-variants` derives them for existing photos.
- Cleartext HTTP/2 (h2c, prior knowledge) next to HTTP/1.1, so native Connect
  and gRPC clients multiplex and stream over one connection without a TLS
  proxy in front. Streaming RPCs are exempt from the server-wide
  `CAIRN_HTTP_WRITE_TIMEOUT`; unary calls keep it.
- `AuthService.GetInstanceInfo` (public): release, commit, build time,
  federation/OAuth flags, signup policy and the scope catalog, for a client's
  server picker. `AuthService.GetQuota` (same numbers as `GET /api/quota`),
  `Logout` (cookie session; `all_devices` revokes every session) and
  `Register` (invite-based, mirrors `POST /auth/invite/redeem`; no session is
  issued, the client signs in afterwards).
- OAuth 2.1 loopback redirects per RFC 8252 §7.3: a registered
  `http://127.0.0.1/...` or `http://[::1]/...` redirect matches any port, and
  the authorization code goes to the port the app actually bound. `localhost`
  and custom schemes still match exactly.
- Dynamic client registration stores `software_id` and `software_version`
  (migration 00067) and echoes them, so an authorized-apps view can name the
  application behind a client.
- Scope catalog completed: every family now has `:read` and `:write`
  (`profile:write`, `segments:write`, `training:write`, `gear:read/write`,
  `notifications:read/write`, `connections:read/write`). The read-only default
  grant includes the new read scopes. `docs/api-scopes.md` maps every RPC to
  its scope and each `rpc` carries a `// Scope:` comment.

### Changed
- Maintenance jobs are persisted (`maintenance_jobs`, migration 00073): a
  restart re-queues jobs still waiting and marks the one that was running
  failed with "interrupted by server restart"; `ListMaintenanceJobs` merges
  the live registry with the stored history. Blob garbage collection now
  covers every key family a source or attachment can reference (`raw/`,
  `attachments/`, `uploads/`, `users/`, `shared/`) plus `transfer/`.
- Connect scope derivation treats `Query*` RPCs as reads; `QueryMetricSeries`
  needs `training:read`.
- The REST read paths that still carried logic in `package main` (quota,
  map/photo/social visibility gates, follow and block lists, follow state,
  the admin user page, the notification preference matrix) now run on
  `internal/usecase` types shared with the Connect handlers.
- OAuth tokens are now checked per scope family on Connect: an
  `ActivityService` read needs `activities:read`, `GearService` needs
  `gear:*`, `NotificationService` `notifications:*`, and so on; session-bound
  RPCs (sessions, personal access tokens, `Logout`, `ChangePassword`,
  everything on `AdminService`) refuse OAuth tokens. Before, any read-only
  token could call every read RPC. Tokens issued before this release keep
  working for the families they hold; re-authorize to pick up new scopes.
  REST keeps the coarse read/write rule.
- Declared RPCs without backing code say so in their proto comment and keep
  returning `Unimplemented`: `StreamActivityEvents`, the source-preview trio,
  custom best efforts, `Complete2FA`; browser-only flows (`LoginPassword`,
  `StartOIDCLogin`, `StartOIDCLink`) point at their REST routes.
- Connect `ActivityService` now implements `ListActivitySources`,
  `DeleteActivity`, `DetachSource` (incl. `keep_as_new_activity` = split),
  `LinkSourceToActivity`, `ReimportSource` (`prefer_local_reparse` = re-parse
  from the archive), `ListRecords`, `PresignActivityUpload` and
  `UploadActivity`. They call the same use cases as the REST handlers
  (`/sources/{id}/detach|reimport`, `/split`, `/merge`, `/upload`,
  `/api/records`), so the two surfaces behave identically. Still
  unimplemented: `StreamActivityEvents`, the source-preview trio and custom
  best efforts.
- `DELETE /api/activities/{id}` soft-deletes an activity (every source
  detached and denylisted, remote followers told). Before, the only way was
  detaching the sources one by one.
- `PresignActivityUpload` + `UploadActivity` give native clients a two-step
  upload via object storage (`uploads/<user>/<id>.<ext>`, 15 min PUT URL);
  needs the S3 endpoint to be reachable by the client, which the REST
  multipart upload does not.

### Fixed
- `must_change_password` is now enforced: a password sign-in of a user whose
  password was set by an administrator (reset, created with an initial
  password, bootstrap admin) yields a challenge instead of a session and the
  login page asks for a new password first (`POST /auth/password/required`);
  the passkey second factor still follows when enabled. Passkey and OIDC
  sign-ins are unaffected since they do not use the password (migration
  00071 tags login challenges with their purpose).
- Connect streaming RPCs went through the session, scope and admin
  interceptors unauthenticated (the chain only wrapped unary calls). No
  streaming RPC was implemented, so nothing was exposed; the chain now covers
  every stream type.
- A v* tag now also publishes the GitHub release: the tag's CHANGELOG.md
  section as notes plus the image digest and verify commands, with an SPDX
  SBOM of that digest (syft) attached. Before, the release object was created
  by hand (and skipped for 0.5.x).

## [0.5.1] — 2026-10-25

Core-only patch; the 0.5.0 workers stay compatible.

### Fixed
- "Re-download all" on a full sync re-fetches activities that an earlier sync
  already imported. Before, the queue kept their finished rows and only
  activities never queued were fetched (923 discovered, 15 queued), so the
  Garmin gear backfill after 0.5.0 never ran.

## [0.5.0] — 2026-10-25

Upgrade order: Core first, then both workers to 0.5.0 (the contract changed:
jobs, results and the account lookup are now per worker pool, see
docs/adr/0006; a 0.4 worker keeps running against a 0.5 core but gets no
new jobs). Jobs queued before the upgrade are drained by the 0.5 workers.
Sources imported before 0.5 are flagged "newer parser available"; the new
"Re-parse N out of date" action on Connections brings them up to date
without provider quota. Garmin activities need a re-fetch to pick up gear.

### Added
- Provider versioning (docs/adr/0005): `worker_version` is the parser
  version `N.M` (dataset `N` = archive format, `M` = output revision; a
  legacy bare `N` reads as `N.0`). Re-parse goes to the newest live parser of
  the source's package and dataset and carries `min_parser_version`; ingest
  rejects results that would lower a source's version. `JobResult` gains
  `worker_release`, stamped on sources (migration 00064). Manifest updates
  flag older sources `update_available` with reason `newer_parser` (re-parse)
  or `newer_dataset` (re-fetch); `POST /api/accounts/{id}/reparse-out-of-date`
  re-parses them in bulk, and the Connections page shows the counts.
- Release compatibility: core publishes its release in the `cairn_core` KV
  bucket. Before 1.0 a worker needs the same major.minor; from 1.0 on the
  same major and a minor not above core's. Incompatible workers are flagged
  in admin and ignored for routing.
- Worker pools (docs/adr/0006): jobs on
  `cairn.jobs.<job>.<provider>.<worker_name>`, discovery, results and the
  webhook account lookup per pool; core checks each result against the pool
  named in the subject, the pool's registered package (`worker_pools`,
  migration 00066; a name is bound to one package for good) and the account's
  pool. Admins list and retire pools (`/api/admin/worker-pools`).
- One connection per pool per provider account (migration 00065). Accounts
  are assigned to a pool (automatically when the provider has one; a picker
  when it has several); owners may move a connection
  (`PUT /api/accounts/{id}/worker`, confirmation when the implementation
  changes, which flags the connection's activities `pool_changed`).
- Merge priority entries may name a pool, `<provider>.<worker_name>`; the
  matcher allows one source per pool, so two importers of one provider feed
  one activity. A gear record mapped on one connection maps the same provider
  gear id on the account's other connections.
- Rate budgets per provider app: the token reply carries `app_id`; budgets
  are read from `<provider>.<app>.<window>`.
- Gear: an unknown provider gear id on an activity becomes a pending
  decision (before, it waited for an `import_gear` run). Activities without
  gear show a "Gear?" prompt; "No gear" dismisses it. Payload `gear_unknown`
  keeps a source's previous gear on re-import.
- Shared header with navigation on the activity, edit and manage pages.

### Changed
- The permission template grants pool-scoped subjects; the pre-0.5
  provider-scoped job subjects stay subscribable through 0.5 (removed in
  0.6), results and lookups are pool-scoped only.
- Manage page shows dataset, parser and release per source and whether a
  newer parser or dataset is available; "Last reimported" is "Last parsed".
- A `parse_blob` failure with code `parser_too_old` keeps the source flagged
  for re-parse instead of failing it. Reconcile skips accounts without a
  pool quietly. Presence scans are cached for 5 seconds.

## [0.4.0] — 2026-10-21

Upgrade order: Core before the workers (job results now ignore unknown
fields, so a 0.4.0 worker on a 0.3.x Core would fail every import). Gear on
already imported Strava activities appears after a reparse of their sources;
Garmin activities need a reimport.

### Added
- Gear (docs/gear-v0.4.0.md): user-managed bikes and shoes with provider
  refs, per-type defaults and derived totals. `GearService` (list, get,
  create, update, delete, merge, link a provider record onto chosen gear,
  defaults, sync); `UpdateActivity` takes
  `gear_id` / `reset_gear`; `Activity` carries `gear_set_by` and `gear_name`;
  activities can be listed by gear (`gear_ids`, feed `?gear_id=`). Imported
  activities get their gear from the winning source's provider gear id
  (merge field group `gear`, pinnable); manual and uploaded activities get the
  type default once. GEAR worker events record provider gear by ref; a
  record Cairn has not seen stays pending and raises a "gear needs a
  decision" notification until the user creates gear from it
  (`CreateGearFromRef`), maps it onto existing gear (`LinkGearRef`) or leaves
  it (`ListPendingGearRefs`). Web: a Gear page (pending decisions, create,
  edit, retire, merge, delete, defaults per sport), gear pickers on the
  activity edit and manual-entry forms, the gear line on the activity page,
  a gear filter on the activities list, "Sync gear" per connected account;
  `import_gear` jobs are published on connect, on `POST
  /api/accounts/{id}/sync-gear` and with every reconcile when a live worker
  declares the Gear data type. Admin `POST /api/admin/gear/rebuild-totals`.
  Migration 00063.
- Worker contract (additive): `WORKER_EVENT_TYPE_GEAR` / `ImportedGear`
  events, the `import_gear` job (`cairn.jobs.import_gear.<provider>`, in the
  standard worker permission template and the conformance harness `--gear`
  flag), `cairn.v1.GearKind`, and `gear_external_id` / `gear_name` on
  `ActivitySourcePayload`.

### Changed
- Job results are decoded with unknown fields ignored, so a worker on a
  newer additive contract no longer fails every import on an older Core.
  Upgrade order from here on: Core before workers.

## [0.3.3] — 2026-10-19

### Added
- `make proto-breaking`, part of `make check`: `buf breaking` against the previous release tag, so a breaking change to the proto contract fails before the tag.

### Changed
- The project moved to the `opencairn-org` GitHub organization. The image is
  published as `ghcr.io/opencairn-org/cairn-core` (toolchain:
  `ghcr.io/opencairn-org/cairn-build-base`); the `ghcr.io/johnnycube`
  namespace keeps the tags published so far as a frozen mirror and receives
  no new versions, so image pins and Renovate rules should move. The Go
  module path is `github.com/opencairn-org/cairn-core`.

## [0.3.2] — 2026-10-15

### Changed
- Worker enrollments accept any well-formed provider type (lowercase letters,
  digits, `-`, `_`, at most 48 characters) instead of only the built-in
  providers, so a worker for a new provider can be enrolled without a core
  change. The admin still sets the provider; the format check keeps NATS
  wildcards and subject separators out of the worker's permissions. The
  admin UI suggests the known providers, and `providers` in
  `GET /api/admin/worker-enrollments` is a list of suggestions. Linking user
  accounts for a new provider still needs core support (OAuth connect and
  job dispatch use the built-in provider list).

## [0.3.1] — 2026-10-15

### Fixed
- Worker enrollment under NATS auth never worked: nats-server rejected every
  auth-callout reply (wrong audience, and a user JWT with `issuer_account`
  and no target account). Replies are now accepted and admitted workers get
  the standard permission template. The auth-callout is opt-in with the new
  settings `CAIRN_NATS_AUTH_CALLOUT=true` and `CAIRN_NATS_WORKER_ACCOUNT`
  (the nats.conf account core and workers share; startup fails if it is
  missing). `docker/nats-auth-callout.conf` is a working NATS config; the
  setup in the README, `docs/architecture.md` and the Kubernetes hardening
  notes was corrected to match.

### Security
- For worker enrollments without a provider (every enrollment created
  through the admin API or UI since v0.2.0), the auth-callout issued NATS
  credentials with empty publish and subscribe allow lists, which NATS treats
  as unrestricted. nats-server rejected those replies (see Fixed), so no
  worker was admitted with them. Such enrollments are now refused (reason
  `enrollment_missing_provider`, logged with the enrollment ID), and the
  credential issuer refuses to sign a token with an empty allow list.

### Changed
- `POST /api/admin/worker-enrollments` requires `provider`, one of the
  providers core knows (`garmin`, `strava`); a missing or unknown provider
  is answered with `400`. The admin UI has a provider selector, and
  `GET /api/admin/worker-enrollments` returns the accepted `providers`.
- Enrollments without a provider cannot be backfilled (core does not store
  the provider a worker reports): re-enroll those workers. The enrollment list
  marks them (API field `reenroll_required`, UI badge "re-enroll required").

## [0.3.0] — 2026-10-15

Supersedes v0.2.7, which was withdrawn; its changes are included here.

### Changed
- The Go server moved to connect-go v2 (`connectrpc.com/connect/v2`). The wire
  protocol is unchanged, so the web app and other Connect, gRPC and gRPC-Web
  clients keep working. Stubs are generated with `protoc-gen-connect-go` v2 from
  the build-base image. Connect requests are now capped at 4 MiB per message
  (previously unbounded).
- Renovate no longer automerges Go major-version updates; they are labelled
  `needs-migration` for a manual migration.
- Web UI: upgraded to SvelteKit 3 (`@sveltejs/kit` 3.1.0, `adapter-static`
  4.0.0, `adapter-node` 6.0.0). `svelte.config.js` is gone and its settings
  now live in `web/vite.config.ts`; `web/tsconfig.json` extends
  `$app/tsconfig`; the `$lib` and `$proto` aliases are replaced by the
  `#lib/*` subpath import in `web/package.json` (proto stubs are imported
  from `#lib/proto/...`). The embedded SPA and the dev workflow are unchanged.
- **Breaking:** configuration is read only from `CAIRN_`-prefixed variables.
  Previously a missing `CAIRN_*` variable fell back to the bare name, so host
  variables such as `URL`, `USERNAME`, `PASSWORD` or `SESSION_SECRET` could
  fill Cairn settings. Rename any unprefixed variables you relied on.
- **Breaking:** an empty `CAIRN_DATABASE_URL`, `CAIRN_AUTH_SESSION_SECRET` or
  `CAIRN_AUTH_MASTER_ENCRYPTION_KEY` now fails startup instead of being
  accepted. Setting an optional variable to an empty value still means empty
  (for example `CAIRN_NATS_URL=` keeps NATS disabled).
- `cairn config help` lists each variable with its type, default and whether
  it is required. Configuration loading moved from kelseyhightower/envconfig
  to sethvargo/go-envconfig v2.
- Out-of-range integer conversions saturate instead of wrapping (proto
  int32/int16, Postgres smallint/int), and upload and attachment endpoints
  cap the request body (64/32 MiB file limit plus 1 MiB framing): oversized
  bodies get `400` instead of being truncated.
- Build and CI: the repository is onboarded to fleetlint. `make check` is the
  single gate (proto drift, golangci-lint, ESLint/Prettier/svelte-check, race
  tests, Go unit + Postgres integration coverage gates, web coverage,
  govulncheck, licenses, gitleaks, both builds), run by `check.yml` inside the
  build-base image and as the gate before image publishing. Actions and base
  images are pinned by digest, toolchain downloads are checksum-verified, and
  CodeQL and a weekly mutation run were added. The web app is linted,
  formatted and strictly typed.
- Toolchain: Go 1.27.2 (go.mod toolchain and the build-base image), buf
  1.73.0, protoc-gen-go 1.36.12, protoc-gen-connect-go 1.21.0,
  protoc-gen-openapiv2 2.31.0; the committed stubs are regenerated.
- Dependency updates: connect-go 1.21.1, go-jose 4.1.6, goose 3.29.0,
  aws-sdk-go-v2 (S3 1.114.3), prometheus client_golang 1.25.0,
  golang.org/x/crypto 0.58.0, NATS 2.15.1 (dev compose), maplibre-gl 6.14.0,
  vite 8.3.4, paraglide-js 2.28.0, the routine Go and npm minor/patch bumps,
  and npm/compose/CI dependencies pinned to exact versions and digests. The
  deployment manifests reference cairn-core v0.2.6, cairn-provider-strava
  v0.2.5 and cairn-provider-garmin v0.2.2.

### Security
- The SSRF guard for federation fetches and webhook delivery now blocks every
  IANA special-purpose range: CGNAT `100.64.0.0/10` (including the
  `100.100.100.200` metadata endpoint), `192.0.0.0/24`, the documentation and
  benchmarking ranges, `240.0.0.0/4`, NAT64 (`64:ff9b::/96`,
  `64:ff9b:1::/48`), 6to4 `2002::/16`, Teredo and IPv4-mapped addresses.
  Webhook URL validation uses the same guard.
- Login redirects reject backslashes and control characters, which browsers
  turned into an off-site redirect (`/\evil.com`, `/<TAB>/evil.com`).

### Fixed
- The worker permission template now matches the provider contract, so
  workers under NATS auth are no longer refused: fetch_source consumers use
  the exact `cairn.jobs.fetch_source.<provider>` subject core publishes (the
  `.>` filter matched nothing), and the template adds `import_metrics` jobs and
  results, account-suffixed reconcile results, `fetch_source` sub-job
  enqueues, `cairn.creds.<provider>.get` and serving `cairn.discover.<provider>`.
- Publishing to a subject outside any JetStream stream that has a core NATS
  subscriber no longer waits five seconds for an ack and delivers the message
  twice on retry. The bus looks up whether a stream covers the subject,
  caches the answer and picks JetStream or core publish up front.
- Enrolled workers are granted the JetStream API subjects they use: stream
  lookup by subject, their own pull consumers on `CAIRN_JOBS` and
  `CAIRN_WEBHOOKS` (create filtered to their subjects, fetch, ack) and the
  presence, manifest and rate-limit KV buckets. Before, a worker admitted by
  the auth-callout could not pull jobs at all. Installations running NATS
  without auth are unaffected.
- `GetActivityStream` honours the requested channels (behaviour change: the
  subset is now enforced on the response). Requests for only `TIME` or the
  advanced cycling/running channels used to return every channel; a
  `TIME`-only request now returns just the timestamps.
- The Nominatim geocoder returns `ErrNoPlace` when a coordinate has no place,
  so the start-place backfill records it as resolved instead of relying on an
  empty name.

## [0.2.6] — 2026-09-29

### Changed
- Malformed JSON request bodies are rejected with `400` instead of being
  treated as empty. This applies to password-reset request/confirm, source
  detach/reparse and admin enrollment revoke/prolong. An empty body on the
  endpoints where the body is optional still works as before.
- `CAIRN_NATS_STREAM_RETENTION_DAYS` is removed. Nothing read it, so setting
  it had no effect.
- Dependency updates: nats.go 1.54.0, go-webauthn 0.18.2, aws-sdk-go-v2 (S3
  1.113.4), maplibre-gl 6.11.0 and the routine Go and npm minor/patch bumps.
  The deployment manifests reference cairn-provider-strava v0.2.4 and
  cairn-provider-garmin v0.2.2.

### Fixed
- Error paths that gave up silently now log: federation publish and delete,
  the import-queue processor, the result router, the follow list and the
  worker-presence scans. They log at Warn, or at Debug where the failure is
  expected.
- Privacy & sharing settings no longer ignore a failed load. Each fetch shows
  an inline error, and "Save visibility" stays disabled until the policy has
  loaded, so a failed fetch cannot be saved back as an empty policy.

## [0.2.5] — 2026-09-11

### Added
- Heatmap (`/heatmap`): every GPS track the filter matches, drawn as
  translucent lines so the routes you ride most burn brightest; click a track
  to open the activity. Backed by `GET /api/activities/heatmap`, which takes
  the same filter params as the feed and serves the tracks from the 30 s
  aggregates in one response (newest 5000 activities, flagged when truncated).
- The activity filter bar is now one shared component (`ActivityFilterBar`
  over an `ActivityFilter` model) used by both `/activities` and `/heatmap`,
  so the filter vocabulary is identical everywhere.
- Manage page: "Regenerate map snapshot" re-renders the static `map.png`
  (`POST /api/activities/{id}/map/regenerate`, owner-only) for when the track
  changed under the cache or a render failed.
- `scripts/dev-sample-data.py` seeds a dev instance with synthetic GPX
  activities (favourite loops + one-offs) through the normal upload path.

### Changed
- `CAIRN_FEDERATION_ENABLED=false` (the default) now keeps federation fully
  dormant: the dashboard feed no longer surfaces previously received remote
  activities, and the SPA hides the "Federated" feed filter. The flag is
  exposed to the UI via the new public `GET /api/instance/features`.

### Fixed
- Interactive maps were blank in production builds (no tiles, no route):
  MapLibre ≥6 resolves its web worker relative to `import.meta.url`, which is a
  hashed chunk path in the Vite bundle, so the worker 404'd and nothing was
  parsed. The worker is now pinned to a Vite-bundled asset. Dev mode was
  unaffected, which is why v0.2.4 shipped with it.
- `map.png` responses carry an ETag and a short private max-age instead of a
  day-long public one, so regenerated snapshots show up promptly.

## [0.2.4] — 2026-08-28

### Added
- Export options: `GET /api/activities/{id}/export` accepts
  `?exclude=gps,altitude,distance,speed,heart_rate,power,cadence,temperature,title`
  to strip data from the exported GPX/TCX/FIT file; the manage page exposes the
  same choices as checkboxes.

### Fixed
- Maps showed an "API KEY REQUIRED" watermark: CARTO started stamping its free
  Voyager raster tiles. The interactive map (activity page, privacy-zone picker)
  now defaults to OpenFreeMap's key-less Liberty vector style
  (`VITE_MAP_STYLE_URL` still overrides it). The server-rendered activity
  snapshot (`/api/activities/{id}/map.png`) fetches from the new
  `CAIRN_MAP_TILE_URL` (default: public OSM tiles; set `CAIRN_MAP_USER_AGENT`
  for policy-compliant identification) and its S3 cache key was bumped to v5 so
  watermarked snapshots are re-rendered.
- Scheduled reconcile re-imported the newest activity of every account on each
  tick: the worker window starts at watermark − 1 h, so the activity that *is*
  the watermark always fell inside it, and core never populated the workers'
  `known_ext_ids` skip-list. Core now sends the external IDs it already holds
  for the window; a lookup failure degrades to the old behaviour instead of
  blocking sync.

### Changed
- Dependencies: maplibre-gl 5 → 6.6, SvelteKit/Svelte/Vite/Paraglide minors,
  Go modules (AWS SDK, smithy-go, protobuf, x/crypto, nats.go), dev-stack NATS
  2.14.6 and Mailpit 1.31.

## [0.2.3] — 2026-07-29

### Added
- Activities page: year facet + year filter (sugar over the existing `from`/`to`
  range; the year list is deliberately unfiltered so it always offers every
  year with data) and proper paging instead of endless lists.

### Fixed
- Activities page no longer flickers when filters change.
- CI: images are signed keyless with cosign (Sigstore OIDC) and published with
  provenance attestations + SBOM; the Gitea mirror workflows were dropped.

## [0.2.2] — 2026-07-20

### Fixed
- GitHub Actions: the containerized test job now marks the checkout as a git
  `safe.directory`, fixing the "error obtaining VCS status" build failure that
  broke the v0.2.1 release pipeline. No code changes since 0.2.1 — this release
  exists to publish the images that release never produced.

## [0.2.1] — 2026-07-20

### Fixed
- NATS JetStream now binds an explicit `StorageClass` in the Kubernetes
  manifest. With no default StorageClass the claim stayed Pending and silently
  fell back to an `emptyDir`, losing all JetStream state (streams + KV) on every
  pod reschedule.
- Stale worker manifests are reaped once a worker has no live presence, and the
  `cairn_worker_manifests` KV bucket now carries a 15-minute TTL. Previously a
  decommissioned or replaced worker's manifest lingered indefinitely and
  replayed through the update-available scan on every server restart. Pairs with
  the Strava worker's periodic manifest re-publish ([cairn-provider-strava]
  ≥ v0.2.1); older workers are still cleaned up by the presence-driven reaper.

## [0.2.0] — 2026-07-16

**First public release.** A working, self-hosted multi-source activity
tracker: import → merge → analysis → web UI, plus a social layer and optional
federation. Single Go binary (API + embedded SPA) with separate provider
workers ([cairn-provider-strava], [cairn-provider-garmin]).

### Import & sources
- NATS/JetStream worker control plane + async job/result bus; provider workers
  fetch and push typed results that run through one ingest path.
- **Strava** worker (Go reference implementation) and **Garmin** worker
  (Python) — proving the model is provider- and language-agnostic. The
  normative provider contract is documented on the docs site
  (https://docs.opencairn.org/architecture/provider-contract), and
  `cmd/worker-conformance` verifies a running worker implements it (presence
  heartbeat, durable consumers, discover reply shape, reconcile round-trip).
- Worker results are **claim-checked through the blob store**: event-carrying
  results upload via presigned PUT and travel as a small envelope, so large
  activities (long rides, dense streams, many segment efforts) aren't capped
  by the NATS payload ceiling. Terminal worker failures and deterministic
  ingest errors fail the import-queue item immediately with the true reason.
- File upload (GPX/TCX/FIT) and **manual activity entry**, both fed through the
  same ingest → merge pipeline as worker imports.
- Resumable full-sync (diff-only-vs-redownload), reconciliation scheduler,
  per-account auto-import suspend, webhook ingress (generic forwarder).
- Raw-response archival to S3/MinIO + quota-free re-parse from the archive;
  archived-blob content-type + size recorded for the manage view.
- Stream ingest tolerates provider quirks such as duplicate sample timestamps
  (last sample wins, order preserved).

### Merge & editing
- Per-field-group multi-source merge with a user-configurable policy; identity
  dedup + fuzzy re-clustering (match + union-find) of same-workout sources.
- `preserveUserEdits` (title/description/tags/privacy/gear), per-field source
  pins, and a post-merge user **overlay** for classification (sport/discipline/
  flags/custom subtype) **and** summary metrics (distance/elevation/moving
  time) that survives re-import.
- **Source data from another activity** — derived source carrying selected
  field-groups + the donor's geo stream rebased in time, pinned via overrides.
- Full sport-type set; activity **attachments** (photos) as a first-class
  entity, Strava photos mirrored to S3, visibility-gated.

### Analysis
- Best-effort curves (power/HR/speed/pace/VAM, duration- and distance-windowed)
  with personal records.
- Segment matching (PostGIS bbox + corridor-walking) with per-user/per-instance
  leaderboard ranks.
- Training load (Banister CTL/ATL/TSB, per-user FTP/LTHR as-of each activity),
  time-in-zone (HR + power), per-activity TSS, laps.
- Activity export (GPX/TCX/FIT) generated from the merged stream.

### Web app (SvelteKit, embedded)
- Grouped sidebar navigation (main / Social / Account / Admin) with a mobile
  off-canvas drawer.
- Activities feed (facets/sort/pagination) with dynamic filters — date presets
  + custom range, tri-state classification flags (virtual/e-bike/commute/race),
  and numeric ranges (distance, duration, elevation gain, avg speed/HR/power)
  in the user's display units; rich activity detail (map ↔ stream cross-hair,
  elevation profile, zones, segment efforts, laps, photo gallery), full-screen
  map/stream pages, create/edit activity, per-activity manage page (provenance,
  re-fetch, re-parse-from-archive, detach, split, export).
- Segments landing, similar-routes + best-effort progression, analysis/stats,
  athlete physiology profile, connections, admin.

### Accounts, auth & social
- Password + WebAuthn/passkeys + OIDC; invites; personal access tokens; per-user
  provider OAuth configs (bring-your-own Strava app).
- Social layer: follow graph + following feed, public profiles, share links,
  kudos + comments, clubs, blocking, content reports + moderation queue,
  per-field visibility policy (audience × category) + privacy zones, per-user
  activity quotas, delegated-admin (moderator) role.
- Optional **ActivityPub federation** (off by default; per-user opt-in): remote
  follow, publishing public activities, federated kudos/comments, signed
  delivery queue, instance defederation, per-domain inbox rate-limiting.

### Notifications & ops
- In-app feed + email + signed outbound webhooks; per-type preferences,
  tz-aware quiet hours, per-event delivery audit.
- Prometheus `/metrics`, deep `/readyz`, HTTP rate limiting, master-key +
  NATS-account-key rotation, dead-letter capture/replay.

### Build & CI
- Single distroless prod image (`docker/Dockerfile.core`, embedded SPA) +
  worker images.
- Shared **build-base** toolchain image (Go + Node + buf + protoc + local
  plugins) so `buf generate` runs offline; the core/Strava images build
  `FROM build-base`.
- CI: per-image build + test workflows; images publish only from `main` and
  `v*` tags, MRs build/test as a gate without pushing.

## [0.1.0] — 2026-06-21

Initial development (internal pre-release iterations v0.1.0–v0.1.12).

[0.3.3]: https://github.com/opencairn-org/cairn-core/releases/tag/v0.3.3
[0.3.0]: https://github.com/johnnycube/cairn-core/releases/tag/v0.3.0
[0.2.6]: https://github.com/johnnycube/cairn-core/releases/tag/v0.2.6
[0.2.5]: https://github.com/johnnycube/cairn-core/releases/tag/v0.2.5
[0.2.4]: https://github.com/johnnycube/cairn-core/releases/tag/v0.2.4
[0.2.3]: https://github.com/johnnycube/cairn-core/releases/tag/v0.2.3
[0.2.2]: https://github.com/johnnycube/cairn-core/releases/tag/v0.2.2
[0.2.1]: https://github.com/johnnycube/cairn-core/releases/tag/v0.2.1
[0.2.0]: https://github.com/johnnycube/cairn-core/releases/tag/v0.2.0
[cairn-provider-strava]: https://github.com/johnnycube/cairn-provider-strava
[cairn-provider-garmin]: https://github.com/johnnycube/cairn-provider-garmin
