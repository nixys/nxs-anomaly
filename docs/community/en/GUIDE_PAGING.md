# Paging and recovery drills

Use a dedicated test team with approved destinations. Keep settings consistent across replicas, store credentials in Secrets and restart processes that consume environment values. Check the [settings reference](SETUP.md) and [API](API.md).

## Identity and bootstrap

Before migration 0067 back up the database and verify that credential and web session user IDs reference existing users. The migration stops on orphan records. Bootstrap creates a missing administrator without rewriting existing accounts. For emergency recovery isolate one API, set the bootstrap username and password with `NXS_ANOMALY_BOOTSTRAP_ADMIN_RESET=true`, confirm the audit entry and remove the flag before restarting other replicas. Each reset promotes the account and invalidates sessions.

## Zabbix

Create a dedicated integration and chain per installation. Generate a media type with `python3 integrations/zabbix/media.py 7.0 >media.json` or select 6.0. Import and point it at `https://anomaly.example/integrations/v1/zabbix/KEY`. Test problem and recovery with the same event identity. For writeback supply `NXS_ANOMALY_ZABBIX_ACK` as a JSON object keyed by integration ID with url, token and optional legacyAuth for older servers. Verify the Zabbix event history after acknowledging the group. Keep writeback rights scoped to the intended hosts.

## Asterisk

Configure a random `NXS_ANOMALY_DTMF_SECRET` of at least 32 bytes. Originate carries NXS_TICKET. After playback the bundled dialplan waits ten seconds for digit 1. Custom PBXs post form fields ticket and digit to `/integrations/v1/dtmf`. Keep the ticket out of URLs and logs. Verify the group transition, then test a call with no input. Answering a call alone does not confirm the alert.

## SMS.RU

Set `NXS_ANOMALY_SMS_RU_KEY`, allow provider HTTPS egress and configure the sms channel with one number such as +79990000000. Messages identify the group without alert details. Code 103 confirms delivery. Receipt checks can continue for a day. SMS delivery does not acknowledge the alert. Reconcile uncertain outcomes with the provider before using another channel. Retain nxs_sms_dispatch during outstanding deliveries and billing periods. It records route, receipt, status, time and cost.

## Channel and replication diagnostics

The Readiness page requests `GET /api/v1/readiness?diagnostics=true` every 30 seconds. Only administrators without a team restriction receive the diagnostics. Contact checks resolve profile defaults, linked MAX accounts and outbound policy restrictions. A log-only contact cannot page a person.

The channel table compares API configuration with worker attempts recorded in PostgreSQL over the past 24 hours. Check for configuration drift if they disagree. Success is delivered attempts divided by delivered plus failed attempts. p95 uses measured durations of those attempts. Each retry counts separately. Both metrics exclude skips. For 401/403 check credentials and permissions. For 429 check provider limits. The check sends no messages. A dash indicates missing measurements.

The PostgreSQL snapshot shows connected, streaming and sync/quorum replicas, maximum WAL flush lag, maximum replay backlog in bytes and sessions waiting for SyncRep. Restricted statistics visibility hides some fields. Compare with the p95 of connection acquisition, work and commit phases during HTTP ingestion in Prometheus.

```promql
histogram_quantile(0.95, sum by (le, phase) (rate(nxs_anomaly_ingest_transaction_seconds_bucket[5m])))
```

## Readiness

An unrestricted administrator can inspect current responders. A successful mobile stream write in the last 90 seconds indicates recent connectivity only. Test a separate shift with `python3 scripts/paging-canary.py`. Set NXS_CANARY_URL, NXS_CANARY_READ_KEY, NXS_CANARY_BACKUP_URL and optionally NXS_CANARY_SECONDS (default 300). The script sends a real alert and uses the independent backup receiver if ACK is missing or reading fails. Exit codes 0, 1 and 2 mean acknowledged, backup sent and configuration or backup error. Resolve test groups after checking the timeline.

## MAX

Set NXS_ANOMALY_MAX_BOT_TOKEN on API and workers and NXS_ANOMALY_MAX_WEBHOOK_SECRET on API. Subscribe to message_callback at `/integrations/v1/chatops/max` with X-Max-Bot-Api-Secret. Link max_id to the user and check team access. Actions bind to recipient and episode. Use ✅ ACK, 🟢 Resolve, 🔕 Silence 30 min or 🔔 Resume.
