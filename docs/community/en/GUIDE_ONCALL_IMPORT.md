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

An administrator prepares the file manually. Convert API responses to the structure in the synthetic examples below. Use anonymized IDs of 1–80 ASCII letters, digits, underscores or hyphens, unique within each source, team and type. Include only contact availability. The checker ignores name.

```sh
go build -o /tmp/oncall-check ./cmd/oncall-check
/tmp/oncall-check < cmd/oncall-check/testdata/night.json
/tmp/oncall-check < cmd/oncall-check/testdata/conflicts.json
```

The command reads one JSON document up to 4 MiB from standard input. Exit 0 means structural checks passed, 1 indicates blocked objects (see Reason), and 2 indicates invalid format, invalid IDs or an I/O failure. Correct the source and retry. Expect 11 objects with zero blockers in the first example. The second blocks 5 of 8 objects, including the west route referencing an east integration.

The checker runs with local user permissions and uses no database or network connections. Its report includes IDs. Restrict access and delete both files after review. Shift coverage, notification delivery and application of the plan are outside the scope of this check. Remove local files to roll back.
