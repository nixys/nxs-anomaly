# Web panel and mobile client

The web panel calls the management API under `/api/v1` through the frontend
reverse proxy. Configure the upstream API and authentication before exposing it;
the frontend container does not replace server-side authorisation.

## Declaring an incident

1. In the alert group, verify the team and current episode. Enter a title, select **Create draft**, then **Declare**. Check for **Declared**. Acknowledging the alert and declaring the incident are separate actions.
2. Select **Mark mitigated** when impact decreases. After recovery select **Record recovery**, then **Close**. Check the original signal separately. Closing the incident does not resolve the alert.
3. For automatic declaration, upgrade all workers first. Save `{"mode":"draft","step":1}` as the integration's `technical_service.incident_rule`. Verify a draft on a test episode. In a second save, add `declare_for_team_id` to that rule with the owning team's ID. Enabling both stages when creating the integration returns HTTP 400.
4. On a fresh episode, wait for the first escalation step to run. Check for a single declared incident. If none appears, check for ACK, suppression, recovery and rule changes. Remove `declare_for_team_id` to return to drafts or set `incident_rule: null` to disable the rule. See the [API guide](API.md).

## Service map

Select a configured technical service on the map. The dot shows the highest severity among open and acknowledged alert groups. The count includes all such groups, even before an incident exists. The panel lists up to 50 groups by severity, most recent first within each level. Choose `cluster`, `namespace`, `service` or `job` to group the displayed entries. Select an alert title to open its group.

1. Configure two integrations in one test team with technical services named `Payments` and `PostgreSQL`. Add PostgreSQL to the dependencies of Payments. Names are case-sensitive.
2. Create two separate incidents and attach the current episode of each service to its incident. For this test, start the episodes within one minute of each other in the same environment.
3. Open Service map from the menu or an incident. Find Payments and select its node. Check that PostgreSQL appears as a dependency. Pan and zoom to navigate large maps.
4. Review the interval and evidence. A direct dependency and start times within one minute give 60 points before label matches. Use the score to prioritize investigation. Verify the cause using logs and metrics from both services.
5. Choose Link incidents or Reject. Give a reason for rejection. Unlink and Undo rejection return the pair for reassessment. Read-only viewers cannot record decisions.

Clusters can include unconfirmed suggestions. A rejection also prevents grouping the pair through a third service. Each incident keeps its own escalation. If a suggestion is missing, check the team, current episodes, start times and [correlation rules](API.md). Refresh before retrying if another operator changed the data.


## Home overview

Home polls `/api/v1/overview` every 15 seconds. Open and acknowledged incident
counts, failed and retrying deliveries, integrations and on-call entries are
loaded together. A refresh error keeps the last successful snapshot visible and
shows a retry action. The snapshot may be stale until that retry succeeds.
It is a single HTTP result, not a database transaction across all sections.

## Reference lists and forms

Users, teams, schedules, integrations, escalation chains and maintenance windows
request 50 rows per page. Search runs on the server and covers the collection,
not only the visible page. User search includes name, username and email;
other reference collections search their name. An approximate count is marked
with `≈`; continue to the next page while it is available.

Reference selects search remotely, debounce typing by 250 ms and show the first
50 matches. Refine the search to find a value outside that result. Selected
values are fetched by their IDs independently of the search, so changing a
query does not remove an existing selection. Failed loads are shown in the form.

Tables scroll horizontally inside their container on small screens. Page
headers and setup cards stack their controls rather than compress their labels.
Keyboard focus remains visible; both application themes are supported.

## Navigation and handover

Use the button at the bottom of the collapsed sidebar to expand it. In **Alerts**, choose **Shift report** for an event CSV or **Shift handover** for incidents and tasks. See the [walkthrough](HANDOVER.md).

## Business impact

[Rates and loss confirmation](BUSINESS_IMPACT.md) covers roles, currencies, working hours, degradation and interval reports.

## Respond to your first incident

Open the alert groups list, select an open group and check its integration, original labels and event time. Follow the selected chain to its notification step in the timeline. Find the intended recipient's attempt in history to verify delivery.

- Select **Acknowledge** to take ownership. The group becomes acknowledged and escalation stops.
- For known noise, select **Silence** and a duration. Check when suppression ends.
- After recovery, select **Resolve**. Verify the closed status and timeline entry.

## Sessions

The web and mobile query caches are cleared on sign-out, revoked credentials
(401) and entry into a new session. A temporary server failure (503) preserves
cached data. If the API is unreachable during identity checking, retry the
connection from the displayed recovery state.

## Mobile behaviour

Pair the phone with the server using its pairing flow. Tokens are kept in the
native keychain. A delayed 401 from an old client cannot revoke a newly paired
session. Do not share pairing codes or tokens in issue reports.

The Mine screen marks groups seen only when its tab is focused and the app is
active. Polling stops on an unfocused Mine tab. Background notification delivery
also depends on Android permissions, battery restrictions and transport setup.

List refresh and next-page errors keep existing rows visible and offer Retry.
An error loading the next page does not silently retry on every scroll event.
Group details show a loading indicator on first load. If a later refresh fails,
the cached group remains visible and its actions are disabled until recovery;
this avoids acting on a status the client could not verify.

Read queries carry cancellation signals. The mobile HTTP client uses native XHR,
keeps its native timeout and detaches abort listeners after completion.

## Validation boundaries

The local Docker acceptance suite covers real PostgreSQL/API/frontend flows,
roles, routing, incident actions, references and browser viewport widths.
Jest covers mobile state transitions and XHR cancellation. Native TalkBack,
large system fonts, notifications and background/foreground transitions still
need acceptance on an Android device or accelerated emulator before release.

See [API](API.md), [configuration](CONFIGURATION.md) and [testing](TESTING.md).

## Alert time and shift load

Use the time zone selector in Alerts, Alert groups or the group detail view. Select UTC to match logs. For example, 20:30 UTC on June 7 appears as 03:30 on June 8 in `Asia/Novosibirsk`. Select the default option to follow your profile again. This browser remembers the choice per account when local storage is available.

Enter [handover](HANDOVER.md) bounds in the profile zone shown on the form. The interval includes the start and excludes the end. Use two dates for an overnight shift. Schedules and overrides retain their own settings.

In the single-team report, compare integrations, services and rules. Two successful deliveries for the same episode to one person on different personal channels count as two deliveries and one interruption. The first delivery in the interval determines whether the interruption occurred at night, from 22:00 to 06:00 in the recipient’s zone with UTC as fallback. Recovery notifications are excluded. Check test events (`nxs_test: true`) and ordinary events with a nonempty `nxs_event_id` separately. A missing quality review does not establish noise.

[Diagnostics and manual Redmine tickets](GUIDE_DIAGNOSTICS.md) · `technical_service.runbook_url_template` · `technical_service.redmine_profile`
