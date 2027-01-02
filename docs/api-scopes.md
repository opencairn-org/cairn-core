# API scopes

OAuth 2.1 access tokens (`cairn_at_*`) and personal access tokens (`cairn_pat_*`)
carry a space-separated scope set and are held to it on **both** Connect and
REST. Cookie sessions are not scoped: they carry the user's full access. This
page is the contract for scoped tokens; every `rpc` in `api/proto/cairn/v1`
repeats its line as a `// Scope:` comment.

## Catalog

Every family has a read and a write scope. A read RPC accepts `family:read` or
`family:write`; a mutating RPC needs `family:write`.

| Family | Covers |
|---|---|
| `activities` | ActivityService: activities, sources, streams, uploads, records |
| `gear` | GearService |
| `notifications` | NotificationService: list, mark read, preferences, webhooks |
| `connections` | ExternalAccountService: provider connections, sync status |
| `segments` | SegmentService |
| `training` | MetricsService: training load, best-effort history, health and athlete metrics |
| `profile` | SettingsService and the AuthService profile/preferences RPCs |
| `social` | SocialService: home feed; follows, kudos, comments, clubs |
| `devices` | Approving another device's sign-in (RFC 8628): `AuthService.LookupDeviceAuthorization` / `DecideDeviceAuthorization` |

The default grant for a dynamically registered client is every `:read` scope
(`domain.ReadOnlyScopes`); `devices:*` is never part of a default and must be
asked for explicitly. `scopes_supported` in the authorization-server
metadata and `GetInstanceInfo.supported_scopes` list the catalog.

## Connect RPCs

Read or write is decided by the method name: a name that starts with `Get`,
`List`, `Search`, `Watch`, `Stream`, `Export`, `Resolve`, `Check`, `Count`,
`Lookup` or `Fetch` is a read, everything else is a write. New RPC names must
follow that rule.

| Policy | RPCs |
|---|---|
| none (public) | `AuthService.GetLoginMethods`, `GetInstanceInfo`, `LoginPassword`, `Complete2FA`, `Register`, `RequestPasswordReset`, `ConfirmPasswordReset`, `StartOIDCLogin` |
| any valid credential | `AuthService.GetCurrentUser`, `GetQuota` |
| cookie session only (OAuth tokens refused) | `AuthService.Logout`, `ChangePassword`, `ListSessions`, `RevokeSession`, `CreatePersonalAccessToken`, `ListPersonalAccessTokens`, `RevokePersonalAccessToken`, `ListAuthorizedApps`, `RevokeAuthorizedApp`, `SetPasskeySecondFactor`; every `AdminService` RPC |
| `profile:read` / `profile:write` | `AuthService.ListLinkedIdentities` / `UpdateProfile`, `UpdateUserPreferences`, `StartOIDCLink`, `UnlinkOIDCIdentity`; `SettingsService` |
| `activities:read` / `activities:write` | `ActivityService` reads / writes; `StatsService` (reads) |
| `gear:read` / `gear:write` | `GearService` reads / writes |
| `notifications:read` / `notifications:write` | `NotificationService` reads / writes |
| `connections:read` / `connections:write` | `ExternalAccountService` reads / writes |
| `segments:read` / `segments:write` | `SegmentService` reads / writes |
| `training:read` / `training:write` | `MetricsService` reads / writes |
| `social:read` / `social:write` | `SocialService` reads / writes |
| `devices:read` / `devices:write` | `AuthService.LookupDeviceAuthorization` / `DecideDeviceAuthorization`; an OAuth approver can grant at most its own scopes |

A service without a family is closed to OAuth tokens until it gets one.

## REST (`/api/*`)

REST enforces the same families as Connect (`internal/adapter/primary/rest/authz.go`,
checked for every route by `authz_test.go`). A cookie session has full access.
An OAuth or personal access token needs the route's family scope for the
request's method — `family:read` for `GET`/`HEAD`, `family:write` for a mutation
— and is **refused entirely** on the sensitive routes, which are cookie-session
only: `/api/sessions`, `/api/identities`, `/api/oauth/apps`, `/api/pats`,
`/api/passkeys`, `/auth/password/change` and all of `/api/admin/*`. (Before
v0.8.2, any `:write` scope unlocked every REST mutation and PATs were
unrestricted — a token granted one family could act across all of them and
reach the sensitive routes.)

## MCP tools

`list_activities`, `get_activity`, `activity_stats`, `personal_records` need
`activities:read`; `profile` needs `profile:read`.
