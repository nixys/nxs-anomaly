# Grafana OnCall OSS preflight

The experimental Anomaly format `oncall-oss/v1` is a local JSON snapshot prepared from Grafana OnCall OSS API v1 resources. Use a stable alias for each organization in `source`. Keep external IDs. Names are display labels only.

| Object | Anomaly target | Rule |
|---|---|---|
| team | Team | Unique ID within the source |
| user | Team member | An absent contact yields missing_contact |
| schedule | Rotating schedule | IANA zone, local [start, end) window, participants in rotation order |
| override | Schedule override | Same-team user and schedule, absolute RFC3339 interval [start, end) |
| chain | Escalation chain | Steps in file order |
| step | NOTIFY_SCHEDULE or NOTIFY_USER | References a schedule or user. The next step provides backup |
| integration | Integration | Supports the webhook template |
| route | Integration route | References a same-team integration and chain |

## Check a file

Prepare the file manually or with the converter below. Convert API responses to the structure in the synthetic examples below. Use anonymized IDs of 1–80 ASCII letters, digits, underscores or hyphens, unique within each source, team and type. Include only contact availability. The checker ignores name.

```sh
go build -o /tmp/oncall-check ./cmd/oncall-check
/tmp/oncall-check < cmd/oncall-check/testdata/night.json
/tmp/oncall-check < cmd/oncall-check/testdata/conflicts.json
```

The command reads one JSON document up to 4 MiB from standard input. Exit 0 means structural checks passed, 1 indicates blocked objects (see Reason), and 2 indicates invalid format, invalid IDs or an I/O failure. Correct the source and retry. Expect 11 objects with zero blockers in the first example. The second blocks 5 of 8 objects, including the west route referencing an east integration.

## PostgreSQL migration

With no arguments the checker stays offline. For one team with managed Grafana OnCall resources use Python 3.11+ with timezone data. The converter handles continuous single-user rotations, user or schedule notifications and plain default-route webhooks. Convert complex shifts and templates manually. Terraform state contains secrets. Keep it out of logs.

```sh
umask 077
terraform show -json | python3 scripts/oncall-terraform.py grafana01 ops >snapshot.json
go build -o ./oncall-check ./cmd/oncall-check
./oncall-check <snapshot.json
```

Example mapping.json for night.json. Substitute existing team and member IDs with configured contacts. Supply Anchors for schedules missing an anchor. Set NXS_ANOMALY_DB_DSN securely, run server schema migrations and take a backup.

```json
{"Teams":{"ops":"team_1"},"Users":{"ops/u1":"usr_1","ops/u2":"usr_2","ops/u3":"usr_3"},"Anchors":{"ops/night":"2026-01-01T22:00:00+01:00"}}
```

```sh
./oncall-check plan mapping.json <snapshot.json >plan.json
jq . plan.json
PLAN=$(jq -er .plan_id plan.json)
./oncall-check apply mapping.json "$PLAN" <snapshot.json
```

Before apply compare 30 days of target coverage against original handoffs and overrides. Test delivery separately. Reapplying the same plan is idempotent. To revert before switching sources run the command below. Edits and dependencies block rollback. The source system, teams and accounts are preserved. Restrict access to all three files.

```sh
./oncall-check rollback mapping.json "$PLAN" <snapshot.json
```

## Export and compare

Provide ONCALL_TOKEN through a secret manager for one source team. Run the read-only export and inspect unsupported objects and mappings before any cutover.

```sh
umask 077
python3 scripts/oncall-export.py export https://oncall.example.org staging team >snapshot.json
unset ONCALL_TOKEN
./oncall-check <snapshot.json
./oncall-check plan mapping.json <snapshot.json >plan.json
python3 scripts/oncall-export.py compare snapshot.json plan.json mapping.json
```

Confirm shifts and routes manually before switching traffic. Keep the original snapshot, mapping and approved plan for rollback.
