# Operations

Select a team in Operations. For shift cover choose a schedule, colleague and a future interval of up to 31 days entirely on your shift. The recipient accepts or declines. The requester can cancel. Acceptance rechecks coverage and creates an override.

In Alerts set the label key to project, the value to a project and the range to 12 hours. Leave the value blank to see up to 100 groups ranked by count. Click a group to drill down. The URL keeps the duration. Each request ends the window at the current server time. Existing links with from and to retain fixed boundaries.

Publish approved component updates only. Anyone with /api/status/{page} can read it. Use ?rss=1 for subscriptions and &component=cart for a component. Disabling a page also revokes its feed. Readers retain previously downloaded messages.

## Grafana and deployments

Add the following Grafana panel data link. Substitute domains, team, service, UID and panel number. Sign in, review and create a draft. Select incident and environment for correlation. Candidates match team, service and environment within two hours before the first event. Timing alone does not establish cause.

Send successful deployments from GitLab CI or [Argo CD Notifications](https://argo-cd.readthedocs.io/en/stable/operator-manual/notifications/services/webhook/). Use a separate editor key in protected variables or a Secret. Examples show the link, a GitLab job command with jq and curl, then data entries in argocd-notifications-cm. Set application annotation notifications.argoproj.io/subscribe.on-anomaly.anomaly to "".

```text
https://anomaly.example/operations?team_id=team_1&service=cart&title=Cart&dashboard=https%3A%2F%2Fgrafana.example%2Fd%2Fuid%2Fcart%3FviewPanel%3D7%26from%3D${__from}%26to%3D${__to}
```

```sh
jq -n --arg id "$CI_PROJECT_ID-$CI_JOB_ID" --arg version "$CI_COMMIT_SHA" --arg env "$CI_ENVIRONMENT_NAME" '{team_id:"team_1",kind:"deploy",action:"create",source:"gitlab",service:"cart",event_id:$id,version:$version,environment:$env}' |
  curl -fsS -H "X-API-Key: $ANOMALY_KEY" -H 'Content-Type: application/json' --data-binary @- https://anomaly.example/api/v1/operations
```

```yaml
service.webhook.anomaly: |
  url: https://anomaly.example/api/v1/operations
  headers:
  - name: Content-Type
    value: application/json
  - name: X-API-Key
    value: $anomaly-key
trigger.on-anomaly: |
  - when: app.status.operationState.phase == 'Succeeded'
    oncePer: app.status.operationState.finishedAt
    send: [deployment]
template.deployment: |
  webhook:
    anomaly:
      method: POST
      body: |
        {"team_id":"team_1","kind":"deploy","action":"create","source":"argocd","service":"cart","environment":"production","event_id":"{{.app.metadata.name}}-{{.app.status.operationState.finishedAt}}","at":"{{.app.status.operationState.finishedAt}}","version":"{{.app.status.sync.revision}}"}
```

## Status subscriptions

Configure SMTP on both API and worker, including `NXS_ANOMALY_SMTP_HOST` and sender. Use HTTPS. On the page request a code, then enter the address and emailed code. Codes expire in ten minutes, with a one-minute cooldown. Sessions last one day and replace the previous login for this page.

Enter one case-sensitive component or leave it blank for all updates. Click Subscribe / update. Each address has one filter per page. Only new posts are sent. Unsubscribe stops mail. Signing out keeps the subscription. The worker makes up to five SMTP attempts. Mail already handed to SMTP cannot be recalled.
