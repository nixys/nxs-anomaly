# Configure alert costs

If database downtime costs RUB 500 per minute, a ten-minute outage costs an estimated **RUB 5,000**. Three simultaneous alert groups still count as one outage when you assign their signals to the same business service.

## 1. Assign a financial manager

As an administrator, open **Business impact → Financial managers**, select the team and user, then click **Grant access**. Use the Viewer base role for a manager who should edit rates without permission to edit integrations. Refresh the page after the grant.

Managers see their assigned teams. Administrators see all teams. Financial data requires a signed-in web session. Regular notifications omit amounts. Check that the team has a [monitoring integration](INTEGRATIONS.md) that sends both firing and recovery events.

## 2. Set rates and business hours

Open **Business impact → Business services → Add service**. Enter a name such as “Store database”, select a team and enable **Track new outages**.

| Field | Example | How it works |
|---|---|---|
| RUB/min during business hours | 500 | Rate for a complete outage |
| RUB/min outside business hours | 0 | The default excludes off-hours losses. Set a separate rate if overnight downtime also costs money |
| Time zone | `Asia/Novosibirsk` | Determines local shift times |
| Working days | Monday to Friday | Select the starting day for overnight shifts |
| Shift start and shift end | 09:00–18:00 | For 24/7 service, select all seven days and use equal start and end times |

A Monday outage from 17:55 to 18:05 includes five business minutes. The estimate is RUB 2,500 at a zero off-hours rate or RUB 3,000 at an off-hours rate of RUB 100/min.

## 3. Choose signals

Under **Signals**, select the team's integration. Copy the exact labels from the monitoring event, one pair per line. All specified pairs must match.

```text
alertname=PostgreSQLDown
env=prod
```

Set **Degradation, %** to 100. Click **Add signal** to track partial degradation. For example, set 50% for `alertname=ReplicationLag` and `env=prod`. Save the service.

The highest active percentage applies. If both signals fire for four minutes and only replication lag remains for another six minutes, the estimate is **4 × 500 + 6 × 250 = RUB 3,500**. Maintenance windows exclude only the overlapping time for covered integrations. Other integrations can still contribute to the estimate.

## 4. Check the report

Open **Estimated losses** and choose the team and dates in the browser's time zone. Check the start, recovery and amount. Click **Export CSV** for a management report. The file contains financial data.

If the estimate keeps increasing after an incident closes, check that monitoring sent a recovery for each signal with the same `fingerprint` or `dedupe_key`. Without these fields, preserve the grouping key and labels except for `status`. An ACK or manual group closure does not stop the calculation.

Settings are captured when the outage starts. Editing the rate or disabling new calculations leaves the open outage unchanged. Earlier alerts are not replayed. The UI uses rubles and the [API](API.md) uses kopecks.

## Independent losses in Community

The report adds losses across services. If database and storefront alerts represent the same lost sales, configure both signals under one service with a single rate. Create separate services for stores with independent revenue.
