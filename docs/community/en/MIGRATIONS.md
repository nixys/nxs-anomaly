# Migrations

`nxs-anomaly` manages its PostgreSQL schema through SQL migrations embedded in
the binary.

## Where they live

The canonical path:

```text
internal/store/migrations/*.sql
```

The files are embedded at build time:

```go
//go:embed migrations/*.sql
var migrationsFS embed.FS
```

No other path is used for migrations.

## How they run

Migrations run automatically when the store is created:

```go
store.NewPostgreSQLStore(ctx)
```

In order:

1. connect to PostgreSQL;
2. take advisory lock `72544000`;
3. create `nxs_anomaly_schema_migrations` if it does not exist;
4. sort `migrations/*.sql` by file name;
5. for each file, check whether its version is recorded;
6. run each pending migration in its own transaction unless it starts with `-- nxs:no-transaction`.
7. record the applied version;
8. release the advisory lock.

Critical data updates use their own advisory lock keys inside the engine, so that
schema initialisation and domain operations never contend for one lock.

## The version table

```sql
CREATE TABLE IF NOT EXISTS nxs_anomaly_schema_migrations (
    version    TEXT PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
```

A version is the file name without its `.sql` extension:

```text
0001_initial_schema
0002_typed_columns
```

## The migrations

| Version | What it does |
|---|---|
| `0001_initial_schema` | The JSONB tables for every entity, and the first expression indexes. |
| `0002_typed_columns` | Typed columns for hot-path fields: users, teams, schedules, integrations, chatops, mobile, alerts, alert\_groups, notifications. |
| `0003_constraints_and_notification_retries` | Retry metadata (`retry_count`, `next_retry_at`, `last_error`), a unique index on idempotency\_key, deferred foreign keys. |
| `0004_alertmanager_channels_and_batches` | A `source_type` column, the `nxs_anomaly_notification_batches` table, batch columns on notifications. |
| `0005_delivery_attempts` | `nxs_anomaly_notification_delivery_attempts`, for auditing and debugging delivery. |
| `0006_duty_epic_templates` | On-duty flags on users, epic-tracking fields on alert\_groups. |
| `0007_notification_batches_group_idx` | Typed `alert_group_id`/`integration_id` on batches, and an index for archiving finished groups. |
| `0008_delivery_scheduled_idx` | A partial index for `status='delivery_scheduled'` — the worker's hot path. |
| `0009_alerts_archival_idx` | An `alert_group_id` index on alerts, for the cascading cleanup during archival. |
| `0010_validate_constraints` | `VALIDATE CONSTRAINT` for everything added `NOT VALID` earlier. |
| `0011_grafana_compat` | Tables for a Grafana plugin compatibility layer. **The layer has been removed**; the tables remain unused — see "Retired tables" below. |
| `0012_kafka_outbox` | Table `nxs_anomaly_kafka_outbox` plus a `created_at` index, for a transactional outbox (asynchronous alert export to Kafka, published FIFO by the worker cycle). The schema is identical in both editions — moving between them is meant to be an image swap — but the producer that fills this table is an enterprise feature; in this build the table exists and stays empty. |
| `0013_soft_delete_integrations` | A `deleted_at` column on integrations plus a partial index. Soft delete: a removed integration disappears from listing and ingest but stays in the database. |
| `0014_mobile_verification_tokens` | The `nxs_anomaly_mobile_verification_tokens` table plus an index on `expires_at`. QR verification tokens of the removed compatibility layer; since `0030`, hashes of phone pairing codes. |
| `0015_chatops_messages_created_at_idx` | An expression index on `((data->>'created_at'))` for chatops messages, which speeds up the TTL archival of old messages. |
| `0016_due_groups_idx_predicate` | Rebuilds `nxs_anomaly_alert_groups_due_idx` with the predicate `status NOT IN ('resolved','silenced')`, matching what the worker actually queries — the old `status='open'` predicate did not cover acknowledged groups. |
| `0017_notification_claim` | A partial index on `(status) WHERE status IN ('delivering','retrying')` for claim-then-deliver — safe delivery across several workers — and for the reaper that frees stuck claims. |
| `0018_audit_events` | `nxs_anomaly_audit_events`, an append-only trail of every mutating operation. A group's timeline (`data->'logs'`) will not do: it is capped by `maxGroupLogs`, rewritten on every write to the group, and covers only groups. Append-only is held by a trigger rather than by grants, because the service owns its schema and connects as the table's owner — so pruning requires deliberately disabling the trigger. |
| `0019_identity_sessions` | `nxs_anomaly_user_credentials` and `nxs_anomaly_web_sessions`. Credentials live outside `nxs_anomaly_users.data` on purpose: that JSONB is returned verbatim through the generic collection endpoints, so a password hash inside it would be one `GET /api/v1/users` away from disclosure. Sessions store the SHA-256 of a token rather than the token, so a database dump does not hand over live sessions. |
| `0020_integration_team` | A `team_id` column on integrations. The team boundary is drawn here: alerts and alert groups already carry `integration_id`, so "my team's groups" is a filter on that rather than a copy of `team_id` that would go stale when an integration is reassigned. `NULL` means unassigned and visible to everyone. |
| `0021_notification_integration` | An `integration_id` column on notifications, so delivery records scope by team too. The one place where denormalisation is right: a copy of `team_id` would go stale on reassignment, a copy of `integration_id` cannot, because an alert group does not move between integrations. Before this, notifications and delivery attempts — including the message text — were readable by any authenticated user. |
| `0022_audit_request_id` | A `request_id` column on audit events plus a partial index over non-empty values. Every request already carries `X-Request-ID` in the access log and in error responses; without it on the audit row, "what else happened in that same request" was answered by matching timestamps, which stops working exactly when it is needed — under load, and when one request produces several events. |
| `0023_notification_policy_runs` | `nxs_anomaly_notification_policy_runs` plus indexes on `next_step_at` (active runs) and on the (group, user) pair. A personal notification policy is a long-lived state machine — notify → wait → fall back — driven by the worker cycle, and keeping it in the database is what lets it survive a restart. Finished runs are bookkeeping rather than history: they are marked `done` and swept during archival. |
| `0024_login_rate_buckets` | `nxs_anomaly_rate_buckets` plus an index on `updated_at`. The sign-in token bucket lives in the database so the limit is cluster-wide rather than per pod — otherwise a password guess would get N attempts against N replicas. The rows are ephemeral and cleaned by the worker's retention sweep. See [SECURITY_PROFILE.md](SECURITY_PROFILE.md). |
| `0025_audit_trace_id` | A `trace_id` column on audit events plus a partial index. It sits beside `request_id` from 0022: a request id ties together what one request did, a trace id ties a chain across processes and time — ingest in an API pod and delivery in a worker cycle an hour later are different requests. See [TRACING.md](TRACING.md). |
| `0026_maintenance_windows` | `nxs_anomaly_maintenance_windows` plus an index on `ends_at`. Planned work: integrations listed in a window still record alerts inside its bounds but do not page — the group is created `silenced`, and the dead-man switch stays quiet for them. Expand-only, and nothing outside the feature reads the table, so rolling back to an earlier release simply stops looking at it. |
| `0027_retention_indexes` | Indexes for the retention sweep: a partial one on `updated_at` of terminal notifications, ones on `created_at` of delivery attempts and web sessions, and one on `actor_id` in the audit trail. The sweep asks the same question — "the oldest N rows past the cutoff" — every worker cycle; without indexes that is a sequential scan of the largest tables every few seconds, on exactly the installation where they are large because retention was just switched on. The actor index also serves pseudonymisation when a user is deleted. See [DATA_INVENTORY.md](DATA_INVENTORY.md). |
| `0028_oncall_quality_reports` | Persist on-call quality reports: team, period, generation time, format version and JSON digest; index on `(team_id, generated_at)`. |
| `0029_silence_expiry` | Make time-limited silences end: silenced groups with `silenced_until` get it as `next_run_at`, so the worker returns them to open. Before this, a silence or maintenance window never expired. |
| `0030_mobile_session_hardening` | Make mobile sessions a credential: an `expires_at` column, the token stored as SHA-256. Sessions issued before (48-bit plaintext tokens, no expiry) are revoked and their tokens erased. The `mobile_verification_tokens` table from 0014 is emptied and holds hashes of one-time phone pairing codes. |
| `0031_chatops_status_replies` | Shrink stored ChatOps `status` replies to the shape 1.9.2 writes: at most 50 groups as id/title/severity/status plus `open_count` and `truncated`. Earlier replies carried every open group whole, logs included — megabytes per call. Data only, touches only replies in the old shape; the freed space returns to PostgreSQL after vacuum. |
| `0032_alert_groups_chain_idx` | A partial index on `escalation_chain_id` of unresolved alert groups. A paired phone asks on every event-stream tick which open groups concern its person; that is now asked by the chains that name them, and this index keeps it a lookup. Index only; rolling back leaves it unused. |
| `0033_alert_groups_recent_unresolved_idx` | A partial index on `(last_received_at DESC, id)` of unresolved alert groups. A chat's `status` and `alerts` now count and page the open groups in the database, newest first, instead of loading them all; this index is their order. Index only. |
| `0034_list_default_order_idx` | Indexes in the exact default order of the alert, alert group and notification listings (time column `DESC NULLS LAST`, then `id DESC`). Without them every page sorted the whole table. |
| `0035_alerts_firing_idx` | A partial index on firing alerts in the listing's order. The alert list filtered to firing counts and pages from it instead of reading the table. |
| `0036_alert_groups_insights_idx` | A covering index on alert groups' `created_at` with status and severity included. The insights tiles and trend are answered from it instead of reading the table twice. |
| `0037_drop_alert_groups_status_json_idx` | Drops the unused expression index on `data->>'status'` of alert groups (`CONCURRENTLY`, no transaction). An index on an expression over `data` kept every group update from being a HOT update. |
| `0038_drop_alert_groups_next_run_json_idx` | Drops the unused expression index on `data->>'next_run_at'` of alert groups (`CONCURRENTLY`, no transaction); the typed due index answers that lookup. |
| `0039_delivery_cooldown` | Shared Telegram delivery cooldown in rate buckets (`blocked_until`). |
| `0040_telegram_events` | Stores the inbound MTProto event key and command result for replay. |
| `0041_business_impact` | Adds manager grants, service settings, rate snapshots, outage signals and maintenance history. |
| `0042_impact_ack` | Records the first outage acknowledgement, including retained group history. |
| `0043_handover` | Adds loss confirmations, threshold status, handover history and notification deduplication keys. |
| `0044_retry_count` | Adds a partial index for counting notifications in `retry_scheduled` status, including those without a retry time. |
| `0045_unresolved_due` | Speeds up the lookup of unresolved groups by `next_run_at`, including silenced groups. Both indexes use `CREATE INDEX CONCURRENTLY`. |
| `0046_impact_signal_episodes` | Links a signal to group episodes independently of group retention. |
| `0047_incidents` | Creates incident records and links to episodes. |
| `0048_episode_work` | Stores revisions of episode work and communication costs. |
| `0049_episode_quality` | Records signal quality assessments by episode. |
| `0050_incident_jobs` | Creates the incident automation queue. |
| `0051_service_dependencies` | Snapshots current service dependencies and starts tracking changes at migration time. |
| `0052_impact_customer_response` | Adds the customer response timestamp to outages. |
| `0053_contract_versions` | Stores contract versions by team. |
| `0054_contract_months` | Links monthly statement revisions to contract versions. |
| `0055_provider_books` | Stores monthly provider book revisions by team and currency. |
| `0056_order_samples` | Stores weekly order samples and retry state. |
| `0057_order_models` | Records order loss model revisions and impact review history. |
| `0058_infrastructure` | Stores infrastructure costs by team, cluster and interval. |
| `0059_max_account` | Enforces uniqueness of nonempty MAX account IDs. |
| `0060_impact_linked_ack` | Includes the earliest acknowledgement from a linked episode within the outage interval. |
| `0061_provider_cost_revisions` | Adds monthly cost revisions by team and currency without backfilling past periods. |
| `0062_incident_reviews` | Adds incident review revisions and action deadline reminders. |
| `0063_cluster_hours` | Indexes OpenCost allocations by cluster and hour to detect repeated imports. |
| `0064_backfill_runs` | Records backfill outcomes by team, cluster and currency. Keep the table during application rollback. |
| `0065_operations` | Stores deployments, status pages, updates and import digests in `nxs_operations`. Preserve the table on application rollback. |
| `0066_status_readers` | `nxs_status_readers`, `nxs_status_mail`. Code and session hashes, subscriptions and mail queue. Keep both tables on rollback. Protected pages remain hidden from older API versions. |
| `0067_validate_identity` | Validates credential and session foreign keys. Check for missing user references first. |
| `0068_sms` | SMS orders, receipts and costs in nxs_sms_dispatch with UTC monthly totals in nxs_sms_monthly. |
| `0069_mobile_presence` | Last recorded user stream activity in nxs_mobile_presence. |
| `0070_redmine` | Redmine dispatch and Telegram message bindings by episode. Retain both tables on rollback. |
| `0071_chat_messages` | Bot message receipts by episode and pending edits. Retain the table on rollback. |
| `0072_incident_correlations` | Versioned incident correlation decisions with evidence. Retain the table on rollback. |

## The connection to the store code

In `internal/store/store.go`, `EntityTables` maps collections to PostgreSQL tables. `TypedColumns` lists the typed columns in write order. The corresponding model in `internal/model` must return values in that same order from `TypedValues()`.

The domain entities, their relationships and their life cycles are described in
[DOMAIN_MODEL.md](DOMAIN_MODEL.md). Migrations must stay compatible with that
model: a table holds the whole JSONB document, and typed columns are an indexable
projection of the hot-path fields.

## Adding a migration

1. Create the next file in order:

```text
internal/store/migrations/0071_short_description.sql
```

2. Make the operations idempotent where you can:

```sql
ALTER TABLE nxs_anomaly_alert_groups
    ADD COLUMN IF NOT EXISTS example text;

CREATE INDEX IF NOT EXISTS nxs_anomaly_example_idx
    ON nxs_anomaly_alert_groups (example);
```

3. When changing typed columns, update `TypedColumns` and the model’s `TypedValues()` method.

4. Add or update the tests covering the new path through the schema.

5. Check:

```bash
go test ./...
tests/run_postgres_integration.sh
```

## Operational notes

- Migrations are automatic; there is no separate CLI to run them.
- Back the database up before a production upgrade.
- For a heavy migration — backfilling a large table — roll out a single instance
  first.
- Avoid blocking DDL in an ordinary migration. The preferred pattern is additive
  nullable column → backfill → index → validate.
- Add constraints over existing data `NOT VALID`, then validate in a separate
  migration, as `0010_validate_constraints` does.

### Non-blocking migrations (`CREATE INDEX CONCURRENTLY`)

Migrations normally run in a transaction. For `CREATE INDEX CONCURRENTLY`, disable the transaction with the marker on the first line of the file.

```sql
-- nxs:no-transaction
CREATE INDEX CONCURRENTLY IF NOT EXISTS nxs_anomaly_example_idx
    ON nxs_anomaly_alerts (example);
```

Such a migration runs **outside a transaction**, and therefore **must** be
idempotent (`IF NOT EXISTS`): if it fails it can be left partly applied and
unrecorded. After a failed `CONCURRENTLY`, PostgreSQL leaves an INVALID index
behind, which has to be dropped before retrying.

## Checking what has been applied

```sql
SELECT version, applied_at
FROM nxs_anomaly_schema_migrations
ORDER BY version;
```

The expected set of versions is asserted by the Go integration tests.

## Retired tables

Four tables remain in the schema after removal of the Grafana OnCall plugin compatibility API.

- `nxs_anomaly_grafana_plugins` (from `0001`);
- `nxs_anomaly_grafana_notification_policies`,
  `nxs_anomaly_grafana_channel_filters`, `nxs_anomaly_grafana_heartbeats`
  (from `0011`).

`nxs_anomaly_mobile_verification_tokens` (from `0014`) is in use again since
`0030`: it holds hashes of one-time phone pairing codes.

Before removing any of the four tables, check compatibility with every supported rollback target. See [Backup and restore](BACKUP_RESTORE.md).

[Diagnostics and manual Redmine tickets](GUIDE_DIAGNOSTICS.md) · `technical_service.runbook_url_template` · `technical_service.redmine_profile`
