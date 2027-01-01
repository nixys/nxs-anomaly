# API reference

nxs-anomaly exposes two HTTP surfaces:

1. **Alert ingest** — supply the integration key in `/integrations/v1/<source>/{key}` or the `X-Auth-Key` header for `/v2/alert/pool`. Inbound ChatOps commands have separate authentication checks.
2. **The management API** — `/api/v1/*` (user session or scoped API key) — **the native
   contract**

Plus the operational endpoints: `/live`, `/health`, `/ready`, `/metrics`.

> **The machine-readable contract:** the native `/api/v1` surface is formalised in
> [`openapi.json`](../../openapi.json) (OpenAPI 3.1) — authentication schemes, the
> common error model (`{"error": "…"}`), the pagination envelope and field-level
> schemas for the main objects: identity, user, team, schedule, escalation chain,
> integration, alert group, alert, notification and delivery attempt. In those
> schemas `required` lists exactly the keys the engine writes unconditionally, so
> what is optional there really can be absent; all of them allow additional
> properties, because storage is JSONB.
>
> The frontend compiles against types generated from that file
> (`frontend/src/api/schema.d.ts`, `npm run openapi:types`): `src/api/types.ts` and
> `src/api/client.ts` reference the generated schemas rather than redeclaring them,
> so a change to the specification surfaces as a TypeScript error. `npm run
> openapi:check` fails if the committed generated file has drifted from the
> specification.
>
> `internal/server/openapi_contract_test.go` catches divergence in both directions:
> every documented route must dispatch (a panicking handler counts as a failure,
> not a success), every `/api/v1` route literal in the router must match a
> documented path segment by segment, every sub-resource routed by suffix
> (`…/timeline`, `…/duty-on`) must terminate a documented path, and every
> authorisation prefix in `auth.go` must lead somewhere documented. This prose
> reference remains the human-readable presentation of the same thing.

---

## Authentication

The management API (`/api/v1/*`) is closed by default. People use a web session
after signing in with a password; automation uses a scoped API key. With no
credentials configured, requests are rejected; open dev mode is enabled only
explicitly, with `NXS_ANOMALY_ALLOW_ANONYMOUS=true`.

An API key travels in either of two headers:

```
X-API-Key: <token>
Authorization: Bearer <token>
```

### User sessions

The current principal and its presentation settings:

| Method | Path | Purpose |
|---|---|---|
| GET | `/api/v1/auth/me` | The current principal, its permissions, teams, `locale` and `timezone`. For a service principal the last two are empty. |
| PUT | `/api/v1/auth/preferences` | Change your own `locale` and/or `timezone`. Available to any user role; this endpoint cannot change permissions or any other user field. |

Supported locales are `ru-RU`, `en-US` and the empty string ("follow the
browser"). The timezone is an IANA name (`Europe/Moscow`, `Asia/Novosibirsk`,
`UTC`); an unknown name returns 400. For example:

```bash
curl -X PUT "$API/api/v1/auth/preferences" \
  -H 'Content-Type: application/json' \
  -d '{"locale":"en-US","timezone":"Europe/Berlin"}'
```

People sign in as themselves; API keys are for automation. A session is an
HttpOnly cookie with `SameSite=Strict`: page scripts cannot read it, and it is
never returned in a response body.

| Method | Path | Access | Description |
|---|---|---|---|
| GET | `/api/v1/auth/methods` | unauthenticated | Which sign-in methods this installation offers. |
| POST | `/api/v1/auth/login` | unauthenticated | `{"login": "...", "password": "..."}` → a session cookie. Rate-limited per IP. |
| POST | `/api/v1/auth/logout` | unauthenticated | Revokes the presented session. |
| GET | `/api/v1/auth/me` | any | The current subject, its role and its effective permissions. |
| POST | `/api/v1/auth/password` | any | Change your own password (`current_password`, `new_password`). Signs you out everywhere, paired phones included. |
| GET | `/api/v1/auth/sessions` | any | Your own live sessions; your current one is marked `current`. |
| DELETE | `/api/v1/auth/sessions/{id}` | any | Revoke one of your own sessions. Somebody else's id gives `404`. |
| DELETE | `/api/v1/users/{id}/sessions` | admin | Sign a user out everywhere — web sessions and paired phones — without touching their password. |
| PUT | `/api/v1/users/{id}/password` | admin | Set another user's password. Signs them out everywhere, phones included. |
| DELETE | `/api/v1/users/{id}/password` | admin | Remove a user's password. Signs them out everywhere, phones included. |
| GET | `/api/v1/users/{id}/export` | admin | Everything the installation holds about a person. The password hash and token hashes are never exported; the existence of a password is reported. The audit sections are bounded by `audit_export_limit`, and that number is returned in the response. |
| POST | `/api/v1/users/{id}/erase` | admin | Erase a person's personal data. Credentials, sessions, devices and ChatOps channels are deleted; the user record, delivery addresses and `actor_name`/`request_ip` in the audit trail are pseudonymised; the audit events themselves are left alone. The response is a verification (`verified`, `residue`), not a promise; copies outside the database are listed in `out_of_scope`. Idempotent. |

Signing in requires **both** a password **and** a role. A user without a role is
an entry in a list: they can be paged, but they cannot sign in. Because session
lookup reads the user record on every request, removing a role or deleting a user
takes effect immediately, without waiting for the session to expire.

Passwords are stored as PBKDF2-HMAC-SHA256 (600,000 iterations, a per-user salt);
session tokens as SHA-256, so a database dump contains no usable sessions. The
minimum password length is 12 characters.

| Environment variable | Default | Description |
|---|---|---|
| `NXS_ANOMALY_BOOTSTRAP_ADMIN_USERNAME` | — | Creates an administrator only for a new login. |
| `NXS_ANOMALY_BOOTSTRAP_ADMIN_PASSWORD` | — | Initial password. Temporarily enable `NXS_ANOMALY_BOOTSTRAP_ADMIN_RESET=true` for recovery. This promotes the login, replaces the password and revokes sessions on each start. Disable it immediately after recovery. |
| `NXS_ANOMALY_SESSION_TTL_SECONDS` | `43200` | Absolute session lifetime (12 h). |
| `NXS_ANOMALY_SESSION_COOKIE_SECURE` | `true` | `false` is for local development over plain HTTP only. |
| `NXS_ANOMALY_AUDIT_RETENTION_DAYS` | `0` | Delete audit events older than N days. `0` keeps everything. |
| `NXS_ANOMALY_NOTIFICATION_RETENTION_DAYS` | `0` | Delete finished notifications older than N days. |
| `NXS_ANOMALY_DELIVERY_ATTEMPT_RETENTION_DAYS` | `0` | Delete delivery-attempt records older than N days. |
| `NXS_ANOMALY_WEB_SESSION_RETENTION_DAYS` | `0` | Delete web sessions older than N days. |
| `NXS_ANOMALY_BLOCKED_CHANNELS` | — | Forbidden delivery channels, comma-separated. |
| `NXS_ANOMALY_EGRESS_ALLOWLIST` | — | Permitted outbound delivery destinations: hosts and/or CIDRs. |
| `NXS_ANOMALY_MOBILE_STREAM_INTERVAL_SECONDS` | `10` | How often the phone's event stream re-reads: the latency between an alert and a phone ringing. |
| `NXS_ANOMALY_MOBILE_STREAM_MAX` | `200` | Concurrent event streams one replica serves; beyond it, 503 with Retry-After. |
| `NXS_ANOMALY_BLOCK_PRIVATE_WEBHOOKS_EXCEPT` | — | Private destinations the SSRF guard lets through: hosts, `.domain` suffixes and/or CIDRs. Loopback and link-local are never excepted. |

Every event carries its request's `request_id` — the same value is returned in the
`X-Request-ID` header and written to the access log — so "everything one request
did" is one query away: `GET /api/v1/audit?request_id=...`. Events written by the
worker do not carry it: there is no request behind them. The trail is also
browsable by administrators on the `/audit` page.

Audit retention is off by default: the value of the trail is its completeness, so
deleting from it is an explicit decision with a named horizon. When it is on, a
worker pass disables the table's append-only trigger inside a single transaction,
deletes the rows, re-enables the trigger and records how many rows went. This is a
deliberate narrow breach — no request path reaches it, and the service has always
owned its own schema — made because the alternative was unbounded growth with a
manual `ALTER` as the undocumented way to clean up.

The bootstrap variables are also the password-recovery path, which is why they are
applied on every start rather than only against an empty database. Remove them
once the break-glass account is no longer needed.

### Roles

An administrator can choose either option under **Users**. The standalone **Financial manager** role (`manager`) has viewer-level operational access. Additional manager access (`finance: true`) preserves the existing role, such as `responder`. Both options allow users to generate, view and export financial reports and confirm loss. With `NXS_ANOMALY_TEAM_SCOPING=true` managers see only their own teams. Otherwise they see all teams. Only administrators change service rates and rules. Legacy team grants provide read-only access to financial reports.

The matrix shows permissions for a signed-in user in the web UI and API. The last column shows a user with the base role `viewer` who is also a team lead. “Led teams only” means the teams where that user is assigned as lead. An alert group belongs to the team that owns its integration.

| Action | `viewer` | `responder` | `editor` | `admin` | `viewer` + team lead |
|---|---|---|---|---|---|
| View alert groups, integrations and schedules within scope | Yes | Yes | Yes | Yes | Yes |
| View the readiness report | Yes | Yes | Yes | Yes | Yes |
| Change own local password, language and time zone, manage own sessions and pair a phone | Yes | Yes | Yes | Yes | Yes |
| Acknowledge, unacknowledge, resolve, reopen and silence alert groups | No | Yes | Yes | Yes | Led teams only |
| Configure integrations, schedules and on-call overrides, ChatOps channels and maintenance windows | No | No | Yes | Yes | Led teams only |
| Change a team’s name and membership | No | No | Yes | Yes | Led teams only |
| Create and delete teams | No | No | Yes | Yes | No |
| Configure escalation chains | No | No | Yes | Yes | No |
| Link schedules from different teams in one step | No | No | No | Yes | No |
| Create users, change their roles and assign team leads | No | No | No | Yes | No |
| Register a mobile device or issue a mobile session for another user | No | No | No | Yes | No |
| Read the audit trail and export or erase a user’s personal data | No | No | No | Yes | No |
| Trigger escalation processing and debug routes | No | No | No | Yes | No |
| Acknowledge readiness blockers and report a backup | No | No | No | Yes | No |

With `NXS_ANOMALY_TEAM_SCOPING` enabled, access to team-owned resources also depends on which team owns them. Administrators can access resources across all teams. A lead assignment adds permissions to any base role and also applies when team scoping is disabled.

### Team leads {#teamleads}

Under **Teams**, an administrator selects a member as **Team lead** (`teamlead_id` in the API). A team can have at most one lead. A user can lead several teams. The assignment adds configuration and alert permissions for those teams to the user’s existing role, even when team scoping is disabled. Use a base role of `viewer` for someone who should edit only their own teams. Clearing the assignment or removing the member revokes the grant on the next request.

For example, Anna belongs to teams A and B. With the base role `viewer` and a lead assignment on A, she can edit team A’s integrations, schedules and ChatOps channels and acknowledge alerts from its integrations. Her access to team B and unowned resources follows her usual read scope. Global settings still require the appropriate base role.

An administrator can send `{"teamlead_id":"<user_id>"}` to `PUT /api/v1/teams/{id}`. An empty string clears the assignment. In the response to `GET /api/v1/auth/me`, `teamlead_ids` lists the teams with delegated permissions.

### Team scoping

`NXS_ANOMALY_TEAM_SCOPING=true` limits a signed-in user to the objects of their
teams plus the objects nobody owns. It is off by default.

The rule:

- an object **with no team is visible to everyone**, so turning the flag on
  changes nothing on an installation where teams were never assigned;
- an object owned by a team is visible to that team's members;
- someone in **no** team sees the unowned objects and nothing else. Removing a
  person from a team narrows what they see, never widens it;
- **administrators, API keys and the worker are not scoped.**

Integrations carry a `team_id` (migration 0020); schedules, ChatOps channels and
maintenance windows carry their own. Alerts and alert groups are scoped through
their integration rather than by copying `team_id` into every row, so a change
of an integration's owner takes effect at once, with no stale rows left behind.

A refusal is a `403`, and its message never names the owning team. Bulk actions
on alert groups filter rather than fail: forbidden ids come back in a
`forbidden` list next to `acknowledged`/`resolved`/`silenced`.

Notifications carry the `integration_id` of their alert group (migration 0021)
and are scoped through it. Delivery attempts inherit their notification's team,
so a scoped caller must pass `notification_id` — the unfiltered feed would be
every attempt in the installation and is refused with `400`; unscoped callers
still get the whole feed. History and insights count only the integrations the
caller may see, and the phone's dashboard and event stream follow the same rule
with the person's current membership. `GET /api/v1/readiness` reports
"Team boundaries are decided": a warning while scoping is off, and a blocker
naming the integrations and schedules without a team once it is on.

### API keys (automation)

| Environment variable | Format | Effect |
|---|---|---|
| `NXS_ANOMALY_API_KEY` | a single token | admin (full access) |
| `NXS_ANOMALY_API_KEYS` | `tok1:admin,tok2:viewer` | a role per token |

An entry in `NXS_ANOMALY_API_KEYS` without `:role` resolves to **`viewer`**, and
the server warns about it at startup (`api_keys_without_a_role`). It used to mean
admin: automation credentials are obliged to state what they may do, and
inheriting the widest role from a default is the direct opposite of that. An
unrecognised role degrades to `viewer` for the same reason: a mistake in
deployment configuration should narrow access, not widen it. The pre-reform name
`readonly` is still accepted and read as `viewer`.

`NXS_ANOMALY_API_KEY` is unaffected and stays admin: the entire point of that
variable is "the single admin key", and that is an explicit scope named in the
name itself.

**With no credentials configured, the management API rejects every request.**
`NXS_ANOMALY_ALLOW_ANONYMOUS=true` restores the old open behaviour for local
development; the server warns about it on every start.

If a request carries both a session cookie and an API key, the session wins — so
that the audit trail names a person rather than a shared key.

---

## Operational endpoints

| Method | Path | Description |
|---|---|---|
| GET | `/live` | Liveness — 200 while the process is serving HTTP; does not touch the database. For a k8s `livenessProbe`. |
| GET | `/health`, `/ready` | Readiness — pings the database. 503 when the database is unreachable. For a `readinessProbe`. |
| GET | `/metrics` | Prometheus metrics. |

The `/health` response:

```json
{
  "status": "ok",
  "db_ok": true,
  "version": "dev",
  "edition": "community",
  "uptime_seconds": 3600,
  "worker_cycles_completed": 720,
  "last_worker_cycle_at": "2026-06-07T12:00:00+00:00"
}
```

If the PostgreSQL check fails, the API returns HTTP 503 with `status: "degraded"` and `db_ok: false`. The API caches the check for five seconds. Search its logs for `health_db_ping_failed` to see the underlying error.

During shutdown the API returns HTTP 503 with `status: "draining"`. The `worker_cycles_completed` counter is local to the process. For a separate worker, check its own `GET /ready` endpoint on port 8081.

---

## Alert ingest

| Method | Path | Source format |
|---|---|---|
| POST | `/integrations/v1/webhook/{key}` | The universal nxs-anomaly alert |
| POST | `/integrations/v1/alertmanager/{key}` | Prometheus Alertmanager v4 |
| POST | `/integrations/v1/monium/{key}` | Yandex Monium event from Cloud Functions |
| POST | `/integrations/v1/slack/{key}` | Slack JSON, success returns HTTP 200 |
| POST | `/integrations/v1/pagerduty/{key}` | PagerDuty Events v2 |
| POST | `/integrations/v1/victorops/{key}` | VictorOps / Splunk On-Call |
| POST | `/integrations/v1/grafana-alerting/{key}` | The Grafana Alerting webhook |
| POST | `/integrations/v1/opensearch/{key}` | OpenSearch Alerting, a channel template |
| POST | `/integrations/v1/elasticsearch/{key}` | Kibana Rules, Elasticsearch Watcher |
| POST | `/v2/alert/pool` | The legacy NXS pool (authenticated by the `X-Auth-Key` header) |

The generic webhook accepts an optional `nxs_event_id` string of up to 256 bytes. Reuse it when retrying the same event. For the same integration, an ID whose alert is still stored returns `202` with `{"result":"duplicate"}` without processing the event again. Send distinct IDs for distinct events, even when they share a grouping key.

`{key}` is the integration's routing key. HMAC verification through
`X-Hub-Signature-256` or `X-Anomaly-Signature` is optional and applies to
`/integrations/v1/webhook/{key}` when the integration has a `webhook_secret`: the
header is the hex HMAC-SHA256 of the request body exactly as sent, with or without
a `sha256=` prefix. The other formats are not signed by their senders and are
authenticated by the key alone. Returns `202 Accepted` (or `200` for victorops
and the legacy pool), `404` for an unknown key, `400` on a validation error, `429`
when the rate limit is exceeded, and `503` with `Retry-After` when the sender
should come back: the database is unavailable, the transaction collided with
another, the integration already has 128 ingests queued on this replica, this
one waited for its turn until there was just time left to answer, or the integration's `webhook_secret` is an `env:`
reference this instance cannot resolve.

To close the replay window, the sender may add `X-Anomaly-Timestamp` (unix
seconds). The signature then covers `{timestamp}.{body}`, and a request whose
timestamp is more than 5 minutes away from the server clock is refused with
`400` — a captured request cannot be resent later. With
`NXS_ANOMALY_WEBHOOK_REQUIRE_TIMESTAMP=true` (chart: `extraConfig`)
a body-only signature is refused as well; by default it is still accepted.
A replay inside the window lands on the usual dedupe of the alert group.

Ingests of one integration are written one after another, so one integration
takes on the order of 25–100 alerts a second depending on the database. Each
replica sends at most two of an integration's ingests to the database at a time
and queues up to 128 more without holding a connection; past that it answers
`503` at once. An ingest waits for its turn until its answer is due (the
request's start plus `NXS_ANOMALY_HTTP_WRITE_TIMEOUT_SECONDS`, 30 s by
default) less a reserve for its own work — 2 s plus 100 ms per alert it
carries — and then gets `503` too, so the answer is never cut off by the write
timeout: a single alert waits up to about 28 s, an Alertmanager envelope of a
hundred alerts about 18 s. A storm on one integration therefore slows only that integration,
not the rest of the API, and a sender that retries on `503` (Alertmanager,
Grafana, most webhook clients) loses nothing.

---

## The management API (`/api/v1`)

For new alerts matched to a group, `episode_id` captures the episode at ingestion. Use `alert_group_id` and `episode_id` together. Reopening a group preserves earlier records. Historical alerts and recoveries without a group may omit the field.

An integration can include a `technical_service` object with `name`, `criticality` (P1–P4), and optional `runbook_url`, `runbook_url_template`, `redmine_profile` and `dashboard_url`. Use HTTP(S) links without credentials or secrets. The service inherits the integration ID and team. Business services still match via financial catalog rules. Route previews and text notifications for new groups include the links, even with custom templates. Supply the entire object on update, omit it to preserve the card, or send null to remove it.

Each schedule has one `duty_role`, defaulting to primary for existing schedules. Overrides inherit it. Use separate schedules for backup, coordinator or custom duties. Use 1–48 lowercase ASCII letters, digits, underscores or hyphens, starting with a letter. On-call, preview and coverage return the role. Optional duty_role on NOTIFY_SCHEDULE restricts both time branches. A mismatch triggers schedule_gap and appears as role_mismatch in coverage. Saving a mismatched step requires allow_uncovered. Omitting the restriction preserves existing recipients. Upgrade all workers before enabling role filters.

POST /api/v1/alert-groups/{id}/coordinator takes the current episode_id. Supply a team member’s user_id for manual assignment. Otherwise the route coordinator_role takes precedence over the technical service value, defaulting to coordinator in the integration team. If the selected duty has zero or multiple active candidates, assign a person explicitly. Assignment is logged, leaves ACK and permissions unchanged and expires on reopen.

### Team incidents

Open a group owned by a team and create a draft. To add another group, select the same incident on its page and attach its episode. The single-team handover also lists current incidents independently of the shift interval.

Use a web session and `GET /api/v1/incidents?team_id=TEAM`. Optional id selects one case. Offset pages through 50 results. Changes require responder access. Send team_id and action to `POST /api/v1/incidents`. For create, supply title, group_id and episode_id. Subsequent requests need id and the latest revision. Refresh on conflict.

- attach takes group_id and episode_id. Attaching across teams requires cross_team=true and access to all involved teams. Both histories retain this access boundary after a split. Each episode has one current owner.
- declare, mitigate, restore and close record lifecycle events. A declared incident can proceed directly to recovery. Close a draft or restored case.
- join and assign take a team member’s user_id. Send comments with action comment and a comment field.
- preview_split takes an episodes array of episode IDs. For split, submit the same selection and revision with the new draft title. Both timelines reference each other. Existing history, comments and participants stay on the original case.

Incident actions leave ACKs, source state, financial signals and charges unchanged.

### Incident reviews and actions

Every closed P1 needs an approved review or an explicit skip reason. Team handover shows pending reviews and overdue actions on the current page. New episodes capture technical service priority. Check older cases without a priority manually. Closing the case, restoring the signal and approving the review are independent.

Add `reviews=true` to GET. Supply id and review_revision to read history. All team restrictions survive a split. POST requires team_id, id, case revision and review_revision (initially 0). On HTTP 409 keep local text and reload both versions. The coordinator or lead saves review_draft with cause, impact, response and notes. Rebuilding replaces the timeline and preserves omitted text fields. A missing_* timestamp marks the check time. Earlier overrides without episode IDs may be missing.

After review_submit a different team member uses review_sign. A team lead or administrator with response permission uses review_approve or, before submission, review_skip with reason. Editing starts a new draft. For review_task supply task_action. Use assign with task_title, team member owner, service, rule or release link and RFC3339 assign_by and due including the offset. Include task_id when editing. Use complete with evidence or reopen. Deadlines use UTC calendar time including weekends.

Set `INCIDENT_REVIEW_REMINDERS=true` on workers for in-app reminders. The job alerts the owner at 24 hours and when overdue. Disabling it stops new reminders. Documents and manual deadline checks remain available in handover. Exact text matches on this page suggest similar causes for manual review. A shared service alone does not establish recurrence.

Standard list endpoints accept `?limit=` (default 100, maximum 1000) and
`?offset=`. A list response is `{"items": [...], "total": N, "limit": L,
"offset": O}`.

**Sorting.** `?sort=<column>&order=asc|desc`. By default, lists that are read
chronologically come back newest first: alert groups by `last_received_at`, alerts
by `received_at`, notifications by `created_at`; everything else by `id`. The
column is checked against the collection's own column list (its typed columns plus
`id`, `created_at`, `updated_at`), and an unknown name is a `400` rather than a
silently ignored parameter. The final sort key is always `id`: without that
tie-breaker an `OFFSET` page can show one row twice and omit another. `severity`
sorts by importance rather than alphabetically (`critical` > `error` > `warning` >
`info` > `debug`).

**Provisioned objects.** If an object has a `provisioned_by` (`"terraform"`, say),
its `PUT`/`PATCH`/`DELETE` answer `403` to everyone except a request from the same
provisioner — which means a request whose `User-Agent` contains `terraform`, or
one carrying the header `X-Nxs-Anomaly-Provisioner: <name>`. More in
[CONFIGURATION.md](CONFIGURATION.md).

### Users

| Method | Path |
|---|---|
| GET/POST | `/api/v1/users` |
| GET/PUT/PATCH/DELETE | `/api/v1/users/{id}` |
| POST | `/api/v1/users/{id}/duty-on`, `/api/v1/users/{id}/duty-off` |
| POST | `/api/v1/users/{id}/test-notification` — deliver one test notification through the real provider and return the verdict (`{status, provider_status, provider_code?, response?, error?, configured}`); the body is `{channel?}`, defaulting to the first step of the user's `default` policy, otherwise `log`. Admin only. |
| POST | `/api/v1/users/migrate-notification-policies` — build a `default` policy from the legacy `notification_targets` for every user that lacks one (idempotent). Admin only. |

**Personal notification policies.** A user may have
`notification_policies: { default?: Step[], important?: Step[] }`, where each
`Step` is `{ channel: telegram|email|webhook|call|log, target?: string,
wait_minutes: int }`. When a policy is set, paging walks the sequence — notify a
channel, wait, move to the next — instead of firing at every target at once, and
stops the moment the group is acknowledged or resolved. A `NOTIFY_USER` escalation
step can pick the policy through `notify_policy: "important"|"default"` (default
`default`). Users without a policy keep the old behaviour (all targets at once).

The practical configuration guide is in [CONFIGURATION.md](CONFIGURATION.md).

### Teams, schedules, escalation chains, integrations

| Method | Path |
|---|---|
| GET/POST | `/api/v1/teams`, `/api/v1/schedules`, `/api/v1/escalation-chains`, `/api/v1/integrations` |
| GET/PUT/DELETE | `…/{id}` |
| GET | `/api/v1/on-call` — who is on call right now across every enabled schedule: `items` (`user_id`, `name`, `username`, `schedule_id`, `schedule_name`, `source`) and `at`. Resolved from the schedules, not from the manual `on_duty` flag |
| GET | `/api/v1/schedules/{id}/on-call?at=<ISO>` — plus `source` and a `next` segment |
| GET | `/api/v1/schedules/{id}/preview?from=<ISO>&to=<ISO>` — intervals, gaps, overlaps, `unknown_users`, coverage (the next 4 weeks by default) |
| GET | `/api/v1/schedules/coverage` — a standing check across visible schedules: which have degraded, which chains page through them, and whether that has been acknowledged. |
| POST | `/api/v1/schedules/{id}/override` (synonym: `/overrides`) |
| PUT/PATCH/DELETE | `/api/v1/schedules/{id}/overrides/{overrideId}` |
| POST | `/api/v1/integrations/{id}/rotate-key` |

**Schedule selection by time.** In `POST /api/v1/escalation-chains` and `PUT /api/v1/escalation-chains/{id}`, send a `NOTIFY_SCHEDULE` step with `schedule_id` and an optional `time_window` object. Supplying `steps` on update replaces the full list, so include the remaining steps.

- `timezone` is an IANA time zone. Set `start` and `end` to distinct `HH:MM` values. The start is inclusive and the end exclusive.
- `days` lists weekdays from `mon` to `sun`. Use `[]` for every day. For overnight windows, specify the day the window starts.
- `outside_schedule_id` references a different existing schedule. Only administrators can link different teams (an editor gets `403` even when a member of both teams). Deleting either schedule returns `409` while the step references it.

Set `allow_uncovered` on the step to permit saving coverage gaps. ACK permissions stay unchanged. See the [TeamX and TeamS example](CONFIGURATION.md).

An integration's `webhook_secret` is never returned: responses carry
`webhook_secret_set` instead (an `env:` reference is shown as is). To change the
secret, send a new value; to remove it, send `null`. `key` and `routing_key` — the
permission to send alerts — are visible to `editor` and `admin` and masked for
other roles.

`DELETE` of a user, team, schedule or escalation chain answers `409` while
paging still depends on it — an escalation chain step, a rotation, a current or
future shift or override, an integration's route or notification policy. The
error names every dependent object; unlink them and delete again. Past shifts and
overrides do not block and are removed with the user.

### Maintenance windows

| Method | Path |
|---|---|
| GET/POST | `/api/v1/maintenance-windows` |
| GET/PUT/DELETE | `/api/v1/maintenance-windows/{id}` |

A window requires `name`, `starts_at`, `ends_at` and at least one integration. The
bounds are RFC 3339, with `starts_at < ends_at`. While a window is active, new
groups from the listed integrations are created `silenced` until it ends: the
alerts are stored, but paging and the `SourceSilent` heartbeat are suppressed. A
group that is already escalating does not fall silent retroactively. Overlapping
windows are allowed; the latest `ends_at` applies.

A window is an interval (`starts_at`, `ends_at`) during which the integrations
named in `integration_ids` count as under planned maintenance: alert groups they
open during that time are recorded in full but immediately moved to `silenced`
until the window ends, so the worker does not escalate them and nobody is woken.
A group that is already escalating is left alone — somebody has already been
raised for it.

Separately, a window disables the dead-man switch for those integrations: a source
switched off for planned work is a silent source, and without a window every
maintenance would raise `SourceSilent` exactly when there is nobody to answer it,
because the people are busy with that same work.

`integration_ids` must name at least one integration. "Empty means all" is
deliberately unsupported: one typo would silence the whole installation, and the
only symptom of that is that nobody gets woken.

A window with unparseable bounds suppresses nothing: a string nobody can read must
not quietly swallow alerting.

`DELETE` on an integration is a **soft delete** (`deleted_at` is set; the
integration drops out of lists and ingest but stays reachable by ID).

### Inbound ChatOps (signed)

| Method | Path | Authentication |
|---|---|---|
| POST | `/integrations/v1/chatops/slack` | The Slack signing secret (`X-Slack-Signature`, v0 HMAC-SHA256 over the raw body; requests older than 5 minutes are rejected) |
| POST | `/integrations/v1/chatops/telegram` | `X-Telegram-Bot-Api-Secret-Token`, compared in constant time |
| POST | `/integrations/v1/chatops/max` | `X-Max-Bot-Api-Secret` · `message_callback` |
| POST | `/integrations/v1/chatops/slack/interactive` | The same Slack signature; the body is form-encoded with JSON in the `payload` field |
| POST | `/integrations/v1/chatops/mattermost` | A secret in the button's `context.token`, compared in constant time (Mattermost does not sign its own callbacks) |

Both endpoints are rate-limited per client address, like any other public route.
Slack gets a `{"response_type":"ephemeral","text":…}` reply so that the person who
typed the command sees the result.

Not configured (`NXS_ANOMALY_SLACK_SIGNING_SECRET` /
`NXS_ANOMALY_TELEGRAM_WEBHOOK_SECRET`) → `501`; these endpoints never accept an
unsigned command. The channel is identified by `external_id` (Telegram also falls
back to `name` — that is where existing installations keep the chat id).

**A chat with no channel.** Personal notifications arrive in a direct message with
the bot, and the buttons under them come back with a chat id that is nobody's
ChatOps channel. A command from such a chat is executed **if the sender is
identified** by `telegram_id` — as them, under their role and their teams, without
a channel's team boundary, because there is none. An unidentified sender in an
unlinked chat is refused: they would fall back to the platform's service
principal, and allowing that principal to run commands from any chat would hand
the right to acknowledge alerts to anyone who adds the bot anywhere. For a
**shared** chat a channel is still required — it is both the delivery address and
that same team boundary.

**Who runs the command.** The sender's Telegram id is matched against users'
`telegram_id`. A user that is found acts as themselves: their role decides what is
allowed, their teams bound what is visible, and the audit entry names them. A
sender with no known user behind them runs the command as
`chatops:<platform>` with the responder role — a shared on-call chat remains a
working scenario. A known user whose role has been removed gets a `403`: falling
back to the service principal would restore permissions that were deliberately
taken away. Slack does not use identification — the service does not store its
user identifiers.

**What can be touched.** A group is available to a command if both boundaries let
it through: the actor's teams and the team the channel is bound to. The chat is
context: membership in two teams does not make the chat of one an entrance to the
other. Ownership comes from the group's integration; a group whose integration has
disappeared is refused. Integrations without a team stay available to everyone.

**Commands.** `status` (how many are open; through the API the reply also lists the 50
newest as `id`/`title`/`severity`/`status`, with `open_count` and `truncated`), `alerts [page]` (a list with a button
per group), `ack <id>`, `resolve <id>`, `duty on|off`, `duty take [schedule id]
[hours]`, `priority [username] <high|medium|low>`, `oncall <schedule id>`, `help`.
In webhook mode, Anomaly replies to a text command by returning a `sendMessage` method in the HTTP response. In MTProto mode, the adapter receives the internal API response and sends the reply to the same chat. [Telegram setup](GUIDE_TELEGRAM.md).

**The alert list.** `alerts` returns the open groups available to the caller,
newest first, 5 to a page. The page number rides in `callback_data` (`alerts:2`)
rather than in a server-side session: a list is read for a few seconds, and a
session would outlive the reason it exists. Pressing "Next" redraws the same
message through `editMessageText` instead of sending another copy of the list. A
page beyond the range is clamped to the last one — pages shrink while they are
being read, and a stale press should show the last page, not an error.

**On and off shift (`duty on|off`).** The schedule decides **who should** be on
call; the `on_duty` flag records **who confirmed it**. The command requires a
sender identified by `telegram_id`: the service principal of a shared chat is not
a person, and letting it check in would put the entire chat on duty.

A check-in expires on its own — at the end of the shift the person actually
covers, or after 12 hours if no schedule currently assigns them (a stand-in during
an incident). A fixed timeout would be either longer than the shift — and the flag
would outlive it, with `NOTIFY_DUTY_USERS` still waking whoever last remembered to
type "duty on" — or shorter, and would clear mid-shift. `on_duty` set through the
API or the web interface is untouched by this mechanism: that is a standing
assignment, not a shift confirmation.

**Taking duty in an emergency (`duty take [schedule id] [hours]`).** This writes a
**schedule override**, not a flag. The flag is invisible to the schedule engine,
so switching with it would leave `NOTIFY_SCHEDULE`, the coverage report and the
preview all still naming the person being replaced — two answers diverging exactly
when it matters. The default is 2 hours, the maximum 24: longer than that is a
change to the schedule, and its place is in the schedule where the team can see
it, not in a chat message nobody will scroll back to. If only one schedule is
available it is selected automatically (hunting for an id at night is the last
thing worth doing); if there are several, the bot lists the candidates and asks
for one. A check-in for the same window is set at the same time, so that it
expires together with the override.

**Priority (`priority [username] <high|medium|low>`).** This decides who
`NOTIFY_DUTY_USERS` reaches first among those on duty. Your own is responder
level, somebody else's is editor: arranging yourself in the queue is your own
business, deciding when a colleague's phone rings is not. Both commands obey the
same two boundaries as actions on groups.

The divergence is visible in the metrics: `nxs_anomaly_duty_on_call` and
`nxs_anomaly_duty_without_checkin`. A schedule can be fully covered on paper while
nobody has confirmed the shift — until now that situation was visible nowhere.

**Buttons.** A Telegram alert notification carries inline `Acknowledge` and
`Resolve` buttons with `callback_data` of the form `<action>:<group id>`. A press
arrives at the same endpoint as a `callback_query` and runs down the same path as
a typed command — the boundaries coincide by construction. The endpoint always
answers `200`: a refusal here is final rather than temporary, and a non-2xx would
make Telegram redeliver the press and run the command twice; the person gets the
verdict through `answerCallbackQuery`. If the `callback_data` does not fit
Telegram's 64-byte limit, no buttons are attached — the alert message matters more
than the shortcut attached to it.

After a button is used the message is rewritten: the verdict is appended to the
text and the keyboard is removed. Otherwise an acknowledged alert would go on
offering "Acknowledge" — the pop-up confirmation disappears in seconds, and what
stays on screen is a button implying the work is still waiting. A refused press
changes nothing and leaves the buttons in place.

A shift-start notification carries an "I am on duty" button (`duty:on`) — checking
in with a tap instead of typing a command.

**Buttons on all three platforms.** Slack gets `blocks` with buttons (the plain
`text` is kept alongside — that is what a lock-screen preview will show),
Mattermost gets `attachments` with `actions`. The actions on every platform come
from one table, so a button added on one cannot mean something else on another;
a test enforces that.

A press in Slack **replaces the message** (`replace_original`); in Mattermost it
updates the post and clears `attachments`. A refusal changes nothing and leaves
the buttons, so that the next person reading can act. In Slack and Mattermost the
command runs as the service principal: the service stores no user identifiers for
them, so there is nothing to identify a person by — the same limitation as a typed
command in Slack.

Mattermost buttons require `NXS_ANOMALY_PUBLIC_URL` and
`NXS_ANOMALY_MATTERMOST_ACTION_SECRET`: their callback goes to an absolute address
and carries no signature, so the secret in the button's context is the only thing
distinguishing a real press from an outside request. Without either one, the alert
goes out **without buttons**: a button leading somewhere nobody answers is worse
than no button.

| Method | Path | Description |
|---|---|---|
| POST | `/api/v1/users/{id}/test-push` | Sends a real push through the relay and returns the provider's verdict per device; `push_configured: false` if the relay is not configured. Admin only, like the other writes under `/users`. |

Reads mask fields that look like credentials: a device's `push_token` always, a
ChatOps channel's `webhook_url` and the values of the `headers` of a ChatOps
channel or a `TRIGGER_WEBHOOK` step for everyone who may not change
configuration, as is the inline `token` of a `CREATE_ISSUE` step; the header
values and the tracker token a notification carries — for everyone. Delivery
reads the same rows through the store and is unaffected.

### ChatOps and mobile clients

| Method | Path |
|---|---|
| GET/POST | `/api/v1/chatops/channels` |
| GET/PUT/DELETE | `/api/v1/chatops/channels/{id}` |
| GET | `/api/v1/chatops/messages` (paginated) |
| POST | `/api/v1/chatops/commands` |
| GET/POST | `/api/v1/mobile/devices` — POST registers a device for any user: admin only |
| POST | `/api/v1/mobile/sessions` — issues a session for any user's device: admin only (a person pairs their own phone below) |
| POST | `/api/v1/mobile/pairing` — a one-time code to sign a phone in |
| POST | `/api/v1/mobile/pairing/redeem` — exchange the code for a session (unauthenticated) |
| DELETE | `/api/v1/mobile/sessions/current` — sign the phone out |
| GET | `/api/v1/mobile/sessions` — the caller's own phones |
| DELETE | `/api/v1/mobile/sessions/{id}` — sign one of the caller's phones out (a lost one, say) |
| GET | `/api/v1/mobile/events` — the alert groups that concern the caller, as a live stream |
| GET | `/api/v1/mobile/dashboard` (a mobile session) — the groups that concern the caller as list rows, without `logs` and `alert_ids` (read the group for those) |
| POST | `/api/v1/mobile/alert-groups/{id}/acknowledge`, `/api/v1/mobile/alert-groups/{id}/resolve` (a mobile session) |

**The event stream** (`GET /api/v1/mobile/events`) is how a phone hears about an
alert in seconds without a push service. It is Server-Sent Events: the app keeps
it open, and on every tick (`NXS_ANOMALY_MOBILE_STREAM_INTERVAL_SECONDS`, 10 by
default) the server sends the whole set of groups that concern this person plus
which of them are `added` or `changed` since the previous tick. The first tick is
a `baseline` and announces nothing, so a phone reconnecting after a dead network
does not ring for what it already knows. A failed read sends an `error` event and
keeps the stream open — a restarting database must not send every phone into a
reconnect loop. SSE comments every 20 seconds keep proxies from closing an idle
connection, and the response carries `X-Accel-Buffering: no` because nginx would
otherwise hold events until its buffer filled. `NXS_ANOMALY_MOBILE_STREAM_MAX`
caps how many streams one replica serves. An API key gets 400: there is no
"concerns me" for one. The first event, `hello`, carries `interval_seconds` and
`can_respond` — whether this person may acknowledge and resolve, so a phone
offers those buttons only to someone whose tap would not be refused.

A credential that cannot be checked because the database does not answer gets
`503` with `Retry-After`, not `401`: an app treats 401 as signed out and forgets
its session, so a database restart used to sign out every paired phone.

**A mobile session** is a credential of its own: `Authorization: Bearer nxm_…`
or the `X-Mobile-Session` header. A phone is connected under Settings → Mobile
app: `POST /mobile/pairing`, made as the signed-in user, issues an
`XXXXX-XXXXX` code (one use, five minutes), which the app exchanges at
`POST /mobile/pairing/redeem` for a token. Redemption spends the same budget as
a password sign-in. The session acts as its user, with their teams, but with the
role capped at `responder`: a phone answers pages, it does not change
configuration. The app therefore calls the ordinary `/api/v1/alert-groups/*`
rather than mobile copies of them. Only the token's SHA-256 is stored; a session
unused for 30 days expires, and use extends it. An invalid mobile token is a
failed sign-in (401) even next to a valid cookie. A phone needs a user with a
role: one created without a role — as a notification recipient only, say —
signs in neither on the web nor from a phone, and its mobile session is 401 too.

A channel's `external_id` is what an inbound command names, so only one channel
per platform may carry it: a second one answers `409`. Commands from a shared
chat — a Telegram group, a Slack or Mattermost channel — run only when that chat
is bound to a channel here, whoever sends them; a one-to-one chat with the bot
needs no channel, because the person is the boundary.

### Alert groups

| Method | Path |
|---|---|
| GET | `/api/v1/alert-groups` |
| GET | `/api/v1/alert-groups/{id}` |
| GET | `/api/v1/alert-groups/{id}/timeline` |
| POST | `/api/v1/alert-groups/{id}/acknowledge`, `/api/v1/alert-groups/{id}/unacknowledge`, `/api/v1/alert-groups/{id}/resolve`, `/api/v1/alert-groups/{id}/unresolve` |
| POST | `/api/v1/alert-groups/{id}/silence` — body or `?duration_minutes=` (default 60; `0` or less means no end) |
| POST | `/api/v1/alert-groups/bulk-resolve`, `/api/v1/alert-groups/bulk-acknowledge`, `/api/v1/alert-groups/bulk-silence` |

The bulk endpoints take `{"group_ids": ["...", "..."]}`. `bulk-silence` also
accepts `duration_minutes` (in the body or as `?duration_minutes=`, default 60).
The responses carry `silenced`/`acknowledged`/`resolved`, `not_found` and
`skipped`.

A silence with a duration ends on its own: at `silenced_until` the worker returns
the group to `open` and runs its escalation chain again from the first step, as it
does when a maintenance window ends. `POST /api/v1/alert-groups/{id}/unacknowledge`
also runs the chain again from the first step. `POST /api/v1/alert-groups/{id}/unresolve`
reopens a resolved group: it returns to `open`, starts a new episode (the first
one's response times are not overwritten) and runs the chain from the first step
at once, without waiting for the poll interval.

### Alerts, notifications, history, debugging

Open **Alerts → Shift report**, enter both bounds in your profile time zone and download the CSV. List filters and access restrictions apply. For `GET /api/v1/alerts`, supply both `from` and `to` in RFC3339. Receipt time includes the start and excludes the end.

| Method | Path |
|---|---|
| GET | `/api/v1/alerts`, `/api/v1/notifications` |
| GET | `/api/v1/delivery-attempts?notification_id=<id>&limit=&offset=` (paginated like the other lists) |
| GET | `/api/v1/history?from=&to=&integration=&severity=&status=&channel=&user=&team=` |
| GET | `/api/v1/insights/summary?from=&to=&integration_id=` — what the Insights page draws: groups by status and level, notifications by state and a daily trend (`opened`, `resolved`, `delivered`, `failed`). The last 7 days by default, 92 at most |
| POST | `/api/v1/routes/simulate/{id}` — simulate a saved route by integration ID |
| POST | `/api/v1/routes/debug/{key}` — preview routing and notifications for a payload |
| POST | `/api/v1/escalations/run` — run a pass over due escalations by hand |

### Business impact

The API defaults `to` to the current time and caps future end times at now. The default `from` is 30 days before `to`.

[Configure alert costs](BUSINESS_IMPACT.md) covers rates, business hours, degradation and CSV export.

A signed-in web session is required. API keys, mobile sessions and anonymous access with authentication disabled cannot access financial data.

Choose the currency in the service editor and the report filter. Each outage retains its original currency. Totals are separate for each currency with no conversion. RUB is the default.

1. Add a service under **Business services**. Set rates per minute, an IANA time zone, working days and one shift. Select all days and equal times for 24/7 coverage. Overnight shifts belong to their starting weekday.
2. Add signals from integrations owned by the team. Enter exact labels one per line, for example `alertname=PostgreSQLDown` and `env=prod`. All labels in a rule must match. Overlapping signals use the highest active percentage. At 500 RUB/min, ten minutes at 50% cost an estimated 2,500 RUB.
3. Open **Estimated losses**, select times in your profile time zone and export CSV. Minutes and costs cover only the reporting interval. Costs add across services, so assign each revenue loss to a single service.

Tracking starts with the first matching event received after setup. Send recovery for every signal with the same `fingerprint` or `dedupe_key`. If neither is present, keep the grouping key and labels stable except for `status`. The app uses source timestamps (`starts_at`, `ends_at`) or receipt time. ACK, manual resolution and disabling new outages leave active estimates running. Missing recovery events leave the estimate open. Rates and rules are fixed at outage start. Maintenance excludes only the overlapping interval on covered integrations. Shared notifications contain no amounts.

| Method | Path |
|---|---|
| GET | `/api/v1/business-impact` returns the catalog and report. Optional filters include `currency`, `team_id`, `group_id`, `from`, `to` (RFC3339, exclusive end, up to 366 days). Filtering by group selects its entire service outage |
| POST | `/api/v1/business-impact` creates a service or updates by `id`. Amounts use hundredths of the selected currency, shift times use minutes since midnight, Monday is 1 |
| POST | `/api/v1/business-impact/managers` lets an administrator set `team_id`, `user_id` and `enabled` to grant or revoke legacy read-only access to team reports |

#### Shift handover and loss confirmation

[Shift handover](HANDOVER.md) requires a web session with team access. Financial access is optional for handover. Loss confirmation requires manager or administrator access.

| Method | Path |
|---|---|
| GET | `/api/v1/handovers?team_id=...&from=...&to=...` returns group episodes during the period and the latest 100 team entries. Supply both bounds in RFC3339, up to 366 days |
| GET | For aggregates replace `team_id` with `scope=all` (includes visible unassigned integrations) or `scope=unassigned` (only unassigned). History is empty. Only admins receive `overview` with `scope=all` |
| POST | `/api/v1/handovers` records `team_id`, `from`, `to`, `note` and `tasks` with `text` and `done`. Include `id` and current `revision` on edit. Respond permission required |
| POST | `/api/v1/business-impact/review` confirms loss for a recovered `outage_id`. Send `actual`, `recovery`, `penalty` in hundredths of the original currency, plus `cause` and `note` |

For a single authorized team, `load` groups shift counts by active integration, service and first alert rule of each episode. The shift is the selected [from, to) interval. Schedules are not recalculated. An incoming event is a stored non-recovery alert. This operational count includes tests. Exclude tests and source retries separately for pilot measurements.

In each row, `events` includes all signals, `test_events` counts the explicit JSON flag `nxs_test: true`, and `identified` counts non-test events with a nonempty `nxs_event_id`. Ingestion deduplicates retries of the same ID on the same generic webhook. The difference events − test_events − identified counts non-test signals without a confirmed ID. When nonzero, identified cannot represent the whole shift. The sender supplies the test flag. It never suppresses notifications.

Count each delivered notification ID once by update time, excluding recovery. Channels are telegram, slack, mattermost, max, email, call and mobile. Technical retries reuse the ID. Provider acceptance does not prove a human read the message. An interruption is the first delivery per recipient and episode across these channels within the shift. Deliveries missing an episode are reported separately. Night runs from 22:00 to 06:00 in the current profile zone with UTC fallback. Days start at local midnight.

For example, one episode with email and Telegram to one person and a call to another, an email retry and an unconfirmed send yields three deliveries and two interruptions. At 01:00 and 18:00 local time respectively, one is at night. A latest duplicate or false_positive label makes both confirmed noise. Without a label quality is unknown. A miss is an expected critical signal without the required page. A bad merge is a verified combination of unrelated failures. Both require separate review.

When editing a handover send `team_id`, `id`, the current `revision` and the complete `note` and `tasks` values. Limits are 5,000 bytes for the note and 500 bytes per task, up to 100 tasks. On conflict repeat GET.

For a loss review supply the required `actual` field and nonnegative amounts. Allowed `cause` values are `internal`, `provider`, `maintenance`, `handover`, `other` or an empty string. The `note` limit is 2,000 bytes.

Send `penalty: 0` in Community.

### Readiness

| Method | Path |
|---|---|
| GET | `/api/v1/readiness` — is this installation capable of waking anybody at all? |
| POST | `/api/v1/readiness/acknowledge` — accept the current blockers (admin) |
| POST | `/api/v1/backups/report` — record a completed backup (admin; see [BACKUP_RESTORE.md](BACKUP_RESTORE.md)) |
| GET | `/api/v1/capabilities` — the `edition`, and the features that depend on the edition or on configuration (`sso`, `team_scoping`, `analytics_stream`, `oncall_reports`), each `available`, `not_configured` (configure it and it works) or `unavailable_in_edition` (no setting will help), with a sentence in `detail` |

The report runs ten checks — database, worker, integrations, routing,
notification targets, schedule coverage, the team boundary, channel policy,
retention and backup age — and grades each `ok`, `warning` or `blocker`. A
**blocker** means alerts can arrive and wake nobody; a check that could not run is
reported as a blocker rather than as a success.

The two flags differ deliberately. `ready` is true only when nothing is in the
way. `production_ready` is the weaker claim used by the activation gate: true when
nothing is in the way **or** a named administrator has accepted exactly the
blockers listed. That acknowledgement stores a fingerprint of the blocker set, so
it stops applying the moment they change — it is a decision about known problems,
not a permanent way to switch a warning off.

Two inputs cannot be derived from domain state and are kept as installation
metadata: the worker heartbeat (written by the worker itself, so the answer does
not depend on whether the API and the worker run in one process or two) and the
last reported backup.

---

## The error format

Every error is `{"error": "message"}`. The codes: `400` validation, `401`
authentication required, `403` a write under read-only access, `404` not found,
`429` rate limit exceeded, `500` internal error, `503` database unavailable.

Every response carries an `X-Request-ID` header (passed in or generated) for
correlation with the structured logs.
## Paginated references and overview

List responses use `{items, total, limit, offset}`. Defaults are `limit=100`
and `offset=0`; limits are clamped to 1–1000. Empty pages return `items: []`.
Counts of large collections may be estimates (`total_estimated: true`) or lower
bounds (`total_lower_bound: true`); do not treat them as an exact last page.
For a complete traversal, continue until a page contains fewer than `limit` items.

Use `ids=id1,id2` to fetch a named set under the same role and team restrictions.
With this parameter the limit is capped at 500; split larger sets into batches.
An explicitly supplied list containing only commas and spaces returns no rows.

`q` is a case-insensitive literal substring search on these collections:

| Endpoint | Fields |
|---|---|
| `/api/v1/users` | `name`, `username`, `email` |
| `/api/v1/teams`, `/api/v1/schedules`, `/api/v1/escalation-chains` | `name` |
| `/api/v1/integrations`, `/api/v1/maintenance-windows` | `name` |

Whitespace is trimmed. An empty query does not filter; queries longer than 256
bytes and search on unsupported collections return 400. `%` and `_` are literal
characters, not wildcard operators. Search combines with `ids`, pagination and
ordinary scope restrictions.

```bash
curl "$API/api/v1/users?limit=50&offset=0&q=alice" -H "X-API-Key: $API_KEY"
curl "$API/api/v1/escalation-chains?limit=1&has_steps=true" -H "X-API-Key: $API_KEY"
```

`has_steps=true|false` is available only on escalation chains; any other value or
collection returns 400. It checks whether the chain has a non-empty steps array;
it does not guarantee successful delivery through that chain.

### Home overview

`GET /api/v1/overview` returns `open`, `acknowledged`, `failed`, `retrying` and
`integrations` as paginated sections, plus `on_call`. The first four correspond
to open/acknowledged groups and failed/retry-scheduled notifications. Limits are
10/1/1/1/8 respectively. Role and team scoping applies to every section.

A failed section fails the response, so partial data is not presented as fresh.
This is one HTTP response, not a transactionally consistent database snapshot.
The web overview polls it every 15 seconds; after refresh failure it keeps the
last successful data and displays a retry action. The OpenAPI `Overview` schema
is the field-level contract.

### Episode handling costs

`GET /api/v1/business-impact/work` requires financial report access for `team_id`, a `currency` and an RFC3339 window [from, to) in whole seconds up to 366 days. The `episodes` map includes episodes whose first retained firing falls in the window and episodes with expenses in the selected currency during that window. Repeats and recoveries alone do not add an episode to a later window. A missing cost row means unknown. Allocation precedes group filtering. Service names are captured at first entry. Rules use the first retained signal's alertname or route ID.

`POST /api/v1/business-impact/work` requires admin, manager or finance access within scope. Provide `team_id`, `group_id`, `episode_id`, `currency`, `source`, `id`, `start`. Supply `user_id`, `end`, `hourly` in hundredths per hour for labor, or `channel` in hundredths and a stable provider attempt ID for charges. Use revision zero for creation and the current `revision` for corrections. Replays with stale revisions fail. Each edit appends a version. Within a team, overlapping time for one person is shared equally across distinct episodes. Concurrent conflicting rates fail. Remainders rotate across sorted IDs from the Unix epoch. Labor, channel fees and downtime remain separate.

### Signal quality

In a web session use `GET /api/v1/alert-groups/{id}/quality?episode_id=EPISODE` for newest-first history. Responders can POST episode_id, revision (initially 0) and category from action, warning, duplicate, false_positive or unknown. Flags include flapping and configuration_error. Only action and warning allow manual first_useful attribution.

Work reports use duplicate and false_positive as confirmed noise. Noise and first-useful shares use reviewed episodes as their denominator. Coverage uses the whole sample. Night pages count distinct recipients per episode for delivered notifications from 22:00 to 06:00 UTC excluding resolutions. Recurrence counts episodes beyond the first in each group in the window. Costs cover recorded entries only.

### Incident rules

Upgrade all workers before enabling rules. Set technical_service.incident_rule.mode to preview (audit only) or draft. Choose either after_seconds since first receipt or step (one-based, on actual execution). ACK, silence, recovery and changes of episode, ownership or rule revision invalidate pending actions. Set incident_rule=null to disable.

With attach_if_unique, only one active case of this integration and team qualifies. Ambiguity requires manual selection. The suggest_category hint is separate from human reviews. Up to 20 team members in invite_user_ids are invited on the card without outbound messages. Enable drafts before setting declare_for_team_id to the owning team for new cases. Restore one of the last 20 replaced rules via technical_service.restore_rule_version. Restoring creates a fresh version. Transfers between teams clear old rule history.

POST /api/v1/routes/debug/{key} accepts incident_replay with up to 1000 deidentified examples containing open_seconds and optional reached_step, candidates, cancelled (before triggering), manual_category. The incident_preview.replay counts show skipped cases, decisions and agreement with reviews. Replay creates no incidents, notifications or charges. Preview does not suppress normal alert routing.

### SLA deadlines

Business services optionally snapshot objectives and priority at outage start. Changing targets or priority creates a new version. Supply timezone, days (1–7), start and end as minutes since midnight, holidays (YYYY-MM-DD), pause_maintenance and ack_minutes, response_minutes, recovery_minutes. Equal boundaries on all seven days give 24×7. Zero disables a target. Overlapping maintenance of service sources pauses time once if enabled. Deadlines do not project scheduled windows beyond the report cutoff.

Three independent clocks start at outage onset and stop on first ACK, confirmed customer response and recovery of the last signal respectively. POST /api/v1/business-impact/response accepts outage_id and responded_at in RFC3339. Loss reviewers can record the first response once without sending any message. Manually closing a card does not confirm recovery.

### Availability

POST /api/v1/business-impact/slo evaluates a service_id under its current objectives.target_ppm (999000 means 99.9%). Supply a past RFC3339 window from and to of at most 366 days. Without complete=true the status is unknown. Pass good and eligible for counts over the entire interval, or omit both to use retained signals. With weighted=true the highest concurrent degradation applies. Otherwise only full outages count. Pauses exclude both downtime and eligible time. Units are seconds or requests. Counter previews are not saved.

In objective_summary compliance is on_time / matured, based on deadlines reached. The completed sample determines p50 and p95.

### Incoming Slack

Choose integration type slack. POST JSON with text, attachments or textual blocks to `/integrations/v1/slack/{key}`. The response is HTTP 200 with ok. Reuse nxs_event_id or client_msg_id for retries. Without an ID each message is stored and normal grouping applies. Webhook limits and configured signature verification apply. Treat the key as a secret. Outbound Slack and ChatOps commands use separate routes.

### Yandex Monium

Choose monium. Forward the [Cloud Functions event](https://yandex.cloud/en/docs/monium/operations/alert/create-channel-function) as JSON to POST `/integrations/v1/monium/{key}`. Reuse nxs_event_id or eventId for retries of one delivery. Without it, normal grouping applies. The sub-alert key uses alertId and all stable labels. Put changing values in annotations. OK closes only that sub-alert. ALARM, WARN, WARNING, ERROR and NO_DATA keep it active.

### MAX ChatOps

Provide NXS_ANOMALY_MAX_BOT_TOKEN to worker and API and a separate NXS_ANOMALY_MAX_WEBHOOK_SECRET to API via secretKeyRef in worker.extraEnv and api.extraEnv. Create a [MAX subscription](https://dev.max.ru/docs-api/methods/POST/subscriptions) for message_callback at the HTTPS endpoint `/integrations/v1/chatops/max` using the same secret. Allow HTTPS to platform-api2.max.ru. The API verifies X-Max-Bot-Api-Secret. An empty secret disables inbound actions.

Have the user open a personal chat with the bot. An administrator verifies the numeric MAX user_id with the employee and sets MAX ID (max_id as a string). A single ID cannot be assigned twice. Choose max with an empty target, send a test and configure a backup channel. Personal episode buttons support ACK, Resolve, Silence 30 min and Resume. The current binding, role, team scope and episode are checked. Repeated callback IDs do not repeat actions. Bot events and ordinary messages are ignored. Chat comments are not imported. Clear max_id to unlink. To disable, remove the subscription, channel and secrets.

### Route checks before publication

An administrator with unrestricted team access can open **Integrations → Debug** or call `POST /api/v1/routes/simulate/{id}` with the integration ID. The following example compares the route selected by the event against a saved chain in the same team. Remove the candidate and failure flag for a single preview.

```json
{"at":"2026-10-25T00:44:00Z","until":"2026-10-25T01:46:00Z","event":{"labels":{"severity":"critical"}},"candidate_chain_id":"backup","fail_first":true}
```

Routing precedes enrichment. Samples start at `at` and advance by one minute before `until`. Use RFC3339 timestamps with offsets, UTC in the editor. Shorten the range if it exceeds 24 hours or 4096 trace events. Optional `status` accepts open, silenced, acknowledged or resolved. Input hashes identify configuration changes. They cannot restore old configuration. The preview models a new group, chain timers and personal policy fallbacks. It excludes transport retries, batching delays and additional mobile or chat fan-out. A simulated failure marks the first usable personal channel on the alternative. Existing fallback timers still apply. No adapter runs.

For training, set `ROUTE_DRILL_USER_IDS` to a comma-separated list of dedicated test user IDs. Use a training integration with a single saved plan. Omit interval, alternative and failure. Add `"training":{"confirm":true,"coordinator":"u1","executor":"u2","coordinator_ack_at":"2026-10-25T00:45:00Z"}` to the request. The server checks every recipient including reserves, rejects webhook and issue actions and requires different roles. Optional `executor_ack_at` and `stop_at` simulate readiness and cancellation. The first ACK leaves the reserve active until both roles are ready. No training events are persisted.

Shadow comparison is experimental. Set Helm `config.ROUTE_SHADOW_INTEGRATION_ID`, `config.ROUTE_SHADOW_CHAIN_ID` and `config.ROUTE_SHADOW_EVERY` (integer N ≥ 10) and restart API replicas. Every Nth accepted firing event compares the selected and proposed chains using the ingest reference cache. At most one probe runs at a time and at most one starts per second per process. Each side is limited to 256 events. No backlog or trace storage. Inspect `nxs_anomaly_route_shadow_total` by `result` (same, changed, dropped, error). On errors check the chain, team and limits. To disable, remove the shadow variables or training list and restart the API. No migration or worker change is required.

| Case | Expected outcome |
|---|---|
| P1, 10:59 UTC, 1 minute WAIT | Override at 11:00, reserve suppressed on ACK |
| P1, missing role | role_mismatch, next step remains eligible |
| P2, missing email | channel_no_target, log if no other target |
| P2, training | First ACK, then reserve at +5 minutes unless stopped or both ready |

### Service map and incident correlation

Open Service map from the menu or an incident. Select a team, find a service and select its node to see its dependencies and consumers. The map refreshes every 30 seconds while the tab is visible.

Set the technical service and its case-sensitive dependency names in the integration settings. For example, if Payments uses PostgreSQL, send `"technical_service":{"name":"Payments","criticality":"P1","depends_on":["PostgreSQL"]}`. The list accepts up to 32 names. An empty array clears it. The map also uses the episode label `depends_on`.

`GET /api/v1/incidents?team_id=TEAM&map=true` returns nodes, edges, incidents, relations and clusters. It includes current episodes of non-closed incidents scoped to one team. The request fails if any limit is exceeded (500 nodes, 2000 edges, 2000 integrations, 300 incidents, 1000 episodes).

Episodes must start within five minutes of each other and belong to different services. Conflicting nonempty values of `project`, `environment` (or `env`) or `correlation_id` exclude a pair. A dependency or matching `correlation_id` is required. The suggestion threshold is 40 out of 100 points.

- Matching `correlation_id` adds 50 points.
- A direct dependency adds 40, one intermediate service adds 25, a shared dependency adds 20. Only one applies.
- Start times within one minute add 20 points, otherwise 10. Matching cluster adds 10, matching namespace, project and environment add 5 each.

Use the score to prioritize investigation. Check logs to verify whether the upstream service caused the failure. Reject the pair if the causes are independent. Clusters include both suggested and accepted relations. Decisions leave ACK, SLA and notifications unchanged.

Send `team_id`, `id` (from `from`), `related_id` (from `to`), the relation's `token` and `action` to `POST /api/v1/incidents`. Actions are `correlation_accept`, `correlation_reject` and `correlation_unlink` (undo a decision). Include a reason in `comment` for rejection and undo. Suggestions can reappear after undo. On HTTP 409 refresh the map and review the pair again.

### Compare episodes

Select Compare episodes on an active incident. `GET /api/v1/incidents?team_id=TEAM&id=ID&pairs=true` returns up to 30 matching current episodes from the team within five minutes of the first group's creation. Rule `pair-v1` uses labels `correlation_id`, `service`, `depends_on` (one service name), `alertname` and `instance`. A shared key, dependency or matching service, rule and instance suggests 2 → 1. Conflicting keys or a shared service and rule alone keep 2 → 2. Delivery and ACK are unchanged.

POST team_id, id, revision, pair_version, group_id and episode_id with action `pair_accept` or `pair_reject`. Undo with `pair_undo` splits the episode into a separate draft. Rejection and undo require comment. Events retain decisions. Refresh after a revision or membership change.

## Grafana integration settings

Open the Grafana tab of an integration, enter the installation URL, add and order rules, preview a sample and save. Send this field at creation or via `PUT /api/v1/integrations/{id}`. Omitting it preserves the setting on update. Send `{"grafana":null}` to disable dynamic links.

```json
{
  "grafana": {
    "base_url": "https://grafana.example.org/grafana",
    "org_id": 1,
    "dashboards": [
      {
        "name": "Kubernetes Pod",
        "match": {"alertname": "KubePodCrashLooping"},
        "dashboard_uid": "k8s-pods",
        "slug": "kubernetes",
        "panel_id": 12,
        "variables": {"namespace": "namespace", "pod": "pod", "node": "instance"},
        "time_before": "30m",
        "time_after": "10m"
      }
    ]
  }
}
```

Use a provider build with Grafana support after 1.6.0. Save the example as `integration.json` and add the following argument to the Terraform `anomaly_integration` resource or a module `integrations` entry. To clear it use `grafana = jsonencode(null)`.

```hcl
grafana = jsonencode(jsondecode(file("${path.module}/integration.json")).grafana)
```

[Diagnostics and manual Redmine tickets](GUIDE_DIAGNOSTICS.md) · `technical_service.runbook_url_template` · `technical_service.redmine_profile`
