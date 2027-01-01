# Feature guide

[Shift cover, alerts, incidents and status pages](GUIDE_OPERATIONS.md)

Check the edition and available capabilities with `GET /api/v1/capabilities`. The user’s role and team membership also determine access. Use the documentation from the tag matching your image. Unreleased entries in the changelog describe the development branch.

## Investigation and on-call readiness

| Task | Where to verify the result |
|---|---|
| Find a shared dependency | Select a node on the [service map](UI.md) and review the [correlation evidence](API.md). |
| Create a ticket | Use [Create issue in chat](GUIDE_DIAGNOSTICS.md) for Redmine or an [escalation step](GUIDE_ISSUES.md) for your tracker. |
| Verify a route | Compare delivery plans in the integration. Check for gaps in recipient coverage and send a test alert to a test team. |
| Prepare for a shift | Check [delivery quality and replication](GUIDE_PAGING.md), then review the [restore drill](BACKUP_RESTORE.md) report. |


## From installation to the first notification

| Task | Steps and verification |
|---|---|
| Deploy | Choose an [installation method](INSTALLATION.md), configure [PostgreSQL](GUIDE_POSTGRES.md) and [start the API and worker](DEPLOY.md). Check `/ready` and process a test event. |
| Grant access | Create users and teams during [setup](SETUP.md). Check [permissions, sessions and keys](API.md) with a regular account. Restrict access to [secrets and network destinations](SECURITY_PROFILE.md). |
| Assign responders | Set up [rotations and escalation chains](CONFIGURATION.md). Check shift boundaries, overrides, primary and backup roles. When moving from Grafana OnCall OSS, [validate a local snapshot](GUIDE_ONCALL_IMPORT.md) before applying a migration plan. |
| Connect monitoring | Choose the sender’s format from the [catalogue](INTEGRATIONS.md). Assign a technical service, priority P1–P4, runbook and dashboard. Retry with the same event ID and then verify recovery. |
| Configure escalation | Check [grouping, routes and timers](ALERT_PROCESSING.md), personal channels, fallback and maintenance windows. Compare group history with delivery attempts. |
| Respond | Follow the [first steps](FIRST_STEPS.md). Acknowledge in the [web panel](UI.md), [mobile client](GUIDE_MOBILE.md) or a supported chat. Silence temporarily or resolve after recovery. |
| Automate | Use [REST](GUIDE_REST.md), [Terraform](GUIDE_TERRAFORM.md), [outbound webhooks](GUIDE_OUTBOUND.md) or an [issue tracker](GUIDE_ISSUES.md). Check permissions and retry behavior. |

## Test a route change

1. In integration debugging, provide realistic labels without secrets. Check the selected chain, roles and available channels. For incident rules, start with `incident_replay` and preview mode.
2. In the experimental simulator, compare the saved chain against an alternative in the same team before and after a shift boundary. Repeat with the first channel failing. If the backup is missing, check role, override and contact settings.
3. Use a dedicated integration and allowlisted test accounts for drills. For sampled comparisons on live traffic, check `nxs_anomaly_route_shadow_total` including dropped probes and errors. See the [API](API.md) for parameters and limits. Verify actual delivery separately with a test recipient.

## From signal to review

1. Open a group, check the current [episode](DOMAIN_MODEL.md), assign a coordinator and rate signal quality. Create a draft incident or attach the episode to an existing one.
2. Compare timing, labels and dependencies. The comparison suggests up to 30 candidates from the same team within five minutes either side of the first group’s creation. Rejecting or undoing requires a comment. Undo moves the episode into a separate draft.
3. Record declaration, mitigation, recovery and closure. Check source state and group acknowledgement separately. List open incidents, owners and deadlines at [handover](HANDOVER.md).
4. Review each closed P1 or document why it was skipped. Check the timeline and describe cause, impact and response. After submission another team member signs. A lead or administrator with response permission approves.
5. Export the required revision as Markdown. Assign an action owner and deadlines, then attach evidence on completion. Reopen the action if the fix fails. Enable `INCIDENT_REVIEW_REMINDERS=true` on workers for reminders 24 hours before the deadline and when overdue. On HTTP 409 keep local text and reload both incident and review versions.

## Verify the outcome

- Compare events, deliveries, interruptions and noise reviews in the [shift report](UI.md). Verify calendars, rates, availability and deadlines in the [loss report](BUSINESS_IMPACT.md). Track labor and communication expenses separately from outage losses.
- For a missed page, follow the [delivery checklist](OPERATIONS.md) and inspect [dead letters](GUIDE_DEAD_LETTER.md), [metrics](GUIDE_PROMETHEUS.md), [alert rules](ALERTING_RULES.md) and [traces](TRACING.md).
- Before upgrades check the [data inventory](DATA_INVENTORY.md), [backup and recovery](BACKUP_RESTORE.md), [migrations](MIGRATIONS.md), [regressions](TESTING.md) and [load](CAPACITY.md).

## Paging and automation

[Diagnostics and manual Redmine tickets](GUIDE_DIAGNOSTICS.md) · [Telegram](GUIDE_TELEGRAM.md) · [Slack](GUIDE_SLACK.md) · [Mattermost](GUIDE_MATTERMOST.md) · [MAX, SMS, Zabbix, Asterisk](GUIDE_PAGING.md) · [Grafana](GUIDE_GRAFANA.md) · [OnCall](GUIDE_ONCALL_IMPORT.md)
