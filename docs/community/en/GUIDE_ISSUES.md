# Issue trackers

## Jira Cloud, GitLab Issues, Yandex Tracker and YouTrack

Add a `CREATE_ISSUE` step in the escalation chain editor. Enter the HTTPS base URL without an API suffix, credentials, query or fragment. Set `token_env` to the name of a variable on the worker. Put the secret in that variable. Grant permission to create issues and configure defaults for any additional required fields. Allow the destination in the outbound policy.

| Tracker and `tracker_type` | `project` | Secret and settings |
|---|---|---|
| [Jira Cloud](https://developer.atlassian.com/cloud/jira/platform/rest/v3/api-group-issues/#api-rest-api-3-issue-post) · `jira` | Project key | `email:api_token` for Basic auth. Set `jira_issue_type` to the issue type name, default `Task`. |
| [GitLab Issues](https://docs.gitlab.com/api/issues/#create-an-issue) · `gitlab` | Numeric ID or unescaped `group/project` | Access token for the PRIVATE-TOKEN header |
| [Yandex Tracker](https://yandex.ru/support/tracker/en/api/issues/create-issue) · `yandex_tracker` | Queue key | OAuth token. Set exactly one of `yandex_org_id` for Yandex 360 and `yandex_cloud_org_id` for Identity Hub. |
| [YouTrack](https://www.jetbrains.com/help/youtrack/devportal/api-howto-create-issue.html) · `youtrack` | Internal project ID such as `0-42` | Permanent token for bearer auth |

```json
{"kind":"CREATE_ISSUE","tracker_type":"yandex_tracker","url":"https://api.tracker.yandex.net","project":"OPS","yandex_org_id":"123456","token_env":"TRACKER_OAUTH"}
```

Test with a separate queue. Verify the issue reference in the delivery attempt and the rendered subject and body in the tracker. Repeating the step within one episode uses the same notification key per tracker, base URL, organization and project. A new episode can create another issue. Yandex Tracker also receives this key in `unique` to prevent duplicate creation. HTTP 429 follows the retry policy. For a lost response, missing issue ID or other HTTP error, check the tracker before retrying manually (`issue_review_required`). A crash before saving the response can still cause duplicates. The Redmine reconciliation flow is separate.

Before upgrading, change any custom HTTP adapters using these four names to `generic`.

## Generic issue tracker endpoint

### Before you begin

Provide an HTTPS endpoint or adapter that accepts a POST with subject and body and creates a ticket in your tracker. Configure bearer authentication if the endpoint requires it. [Installation options](INSTALLATION.md).

### Connect and configure

1. Add a CREATE_ISSUE step with `tracker_type` generic.
2. Use the exact creation endpoint.
3. Store the raw bearer token in the environment variable named by token_env.
4. Bind the test chain to the integration.

```json
{"kind":"CREATE_ISSUE","tracker_type":"generic","url":"https://tickets.example.org/intake","token_env":"TRACKER_API_TOKEN"}
```

### Verify and troubleshoot

Trigger the step and verify both the adapter's HTTP response and the created ticket. A 2xx signals acceptance. For 400 inspect the adapter's mapping to the tracker's schema. Check for an existing ticket before manually retrying a timeout.

[Escalation and delivery configuration](CONFIGURATION.md) · [Integration catalogue](INTEGRATIONS.md)

[Diagnostics and manual Redmine tickets](GUIDE_DIAGNOSTICS.md) · `technical_service.runbook_url_template` · `technical_service.redmine_profile`
