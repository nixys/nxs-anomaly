# Runbooks and tickets from bots

In the integration overview, enable the technical service card. Set a static runbook, a template or a Redmine profile independently. Clear optional fields and save to disable them. Upgrading does not enable manual tickets. Existing CREATE_ISSUE steps still work independently. This example shows API fields and environment settings.

```yaml
technical_service:
  name: monitoring
  criticality: P2
  runbook_url: "https://git.example/ops/-/blob/main/projects/README.md"
  runbook_url_template: "https://git.example/ops/-/blob/main/projects/{project}/diagnostics/{alertname}.md"
  redmine_profile: OPS
```

```sh
NXS_ANOMALY_REDMINE_OPS_TEAM_ID=team_example
NXS_ANOMALY_REDMINE_OPS_URL=https://tracker.example/redmine
NXS_ANOMALY_REDMINE_OPS_PROJECT=42
```

Set all three variables on API and worker replicas. Supply the actual integration team ID. Profile names start with an uppercase ASCII letter followed by up to 47 uppercase letters, digits or underscores. Supply `NXS_ANOMALY_REDMINE_OPS_TOKEN` to workers through a Secret. Keep credentials out of the editor and URLs. Check the outbound channel and destination policy, proxy, read and create permissions and defaults for any additional required fields in Redmine.

## Before enabling templates

1. Compare project and alertname before and after the pipeline over 2–4 weeks with active rules. Verify source ownership and grouping including fingerprint, groupKey and dedupe_key. Use only a static index for mixed groups or untrusted labels.
2. Publish instructions first and test access with a responder account. Each placeholder occurs exactly once in the HTTP(S) path. Credentials, query and fragment are forbidden. Values must match `^[A-Za-z0-9_-]{1,128}$` with case preserved. Expanded URLs are limited to 2048 bytes.
3. Save, then as administrator open Grafana and preview a sample event. No Grafana installation is required. Invalid or missing labels show a reason and select the static fallback. Without a fallback the button disappears. Each source-triggered episode snapshots its URL. Repeats keep it.
4. Tap 🔍 Runbooks. Git checks access. On 404 open the index manually and check file name and case. The server never calls Git, runs checks or invokes an agent. Explicit template text stays intact.

## Manual tickets

Link your account for the selected messenger. Bind shared rooms to a team ChatOps channel with commands enabled. Responders need access to the group. Tap 📋 Create issue on the original current episode message. The button displays Creating… while a worker submits the ticket outside the transaction. It then shows the number and link. Tap again to refresh if the update was lost. ACK, Resolve and Silence remain independent. Where L2 handover is due after 15 minutes, waiting does not extend the deadline.

Use the same installation URL and project identifier for CREATE_ISSUE. A project slug and numeric ID count as separate destinations. Manual and automatic requests share one operation per group, episode and destination. The first request determines the content. The worker preserves custom step templates and appends an nxs- marker. Complete the manual ticket with impact, checks, changes, actions, results, L2 handover and recovery evidence.

Check permissions for 403, required fields for 422 and provider limits for 429. After a lost response or missing ID the worker looks for the marker in project issue descriptions. If no unique match can be established, open Review required and compare project, group, episode and log marker across all issue statuses. Avoid duplicate tickets during reconciliation. Automatic retries never send a second POST for a claimed operation.

## Upgrade and rollback

Reconcile legacy retries manually because they have no original marker. Review pending legacy issue deliveries and finish upgrading all replicas before activation. Migration 0070 adds nxs_redmine_dispatch and nxs_telegram_actions. They hold destination, chat, message and episode bindings, initiator, timestamps and result. Restrict access and back up both tables. Clear profile and template, keep the static URL and reconcile outstanding work before downgrading. Keep both tables. Older messages may retain links.

## Bot actions and synchronization

Telegram, MAX, Slack and Mattermost show 🔍 Runbooks when the episode has a runbook. Mattermost requests the URL and shows it privately to the responder. The other bots open the URL directly. 📋 Create issue requires a Redmine profile and a linked responder with access to the team. MAX uses private messages. Bind shared rooms to ChatOps and enable commands. All four bots and CREATE_ISSUE share one reservation per group, episode and Redmine destination.

After migration 0071, new alert actions include the episode. Legacy mutations without a verifiable episode are refused for groups with an episode. Use the latest message after reopening. Telegram bulk actions require confirmation within two minutes. Refresh the list if the group set or status changes.

The worker updates delivered messages using provider receipts. Telegram and MAX use their configured tokens. Grant the Slack and Mattermost bots permission to post and edit their own messages. Set the following worker variables through a Secret.

| Variable | Value |
|---|---|
| `NXS_ANOMALY_SLACK_BOT_TOKEN` | Slack token with chat:write |
| `NXS_ANOMALY_SLACK_BOT_ROOMS` | JSON such as `{"https://hooks.slack.com/services/EXAMPLE":"C123"}` |
| `NXS_ANOMALY_MATTERMOST_URL` | Server HTTPS base URL |
| `NXS_ANOMALY_MATTERMOST_BOT_TOKEN` | Mattermost bot token |
| `NXS_ANOMALY_MATTERMOST_BOT_ROOMS` | JSON such as `{"https://mm.example/hooks/EXAMPLE":"channel_id"}` |

Each JSON key is the resolved webhook URL and each value is the channel ID. Allow both webhook and API destinations in the outbound policy. Mattermost buttons also require the public application URL and action secret. Verify mappings with test alerts. Unmapped targets retain webhook delivery without background edits.

Watch worker logs for `chat_receipt_failed` and `chat_edit_failed`. Missing receipts prevent updates. After six failed edits the worker waits for the next state transition. The `nxs_chat_messages` table stores original text linked to the group. Include it in access controls and backups. The `tests/restore_drill.sh` recovery drill checks a binding and a queued edit in a disposable database. Never point it at production.

## Redmine reconciliation

An unrestricted administrator can open Redmine reconciliation in Notifications. The queue includes uncertain operations and sends pending for over two minutes. For failed or skipped notifications, request another lookup. The worker searches by the original marker without issuing a new create request. A unique match removes the item from the queue. Entries without the original notification are read-only. Requests are audited as `redmine.reconcile`.
