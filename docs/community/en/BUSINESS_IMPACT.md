# Business impact and outage costs

If database downtime costs RUB 500 per minute, a ten-minute outage costs an estimated **RUB 5,000**. Three simultaneous alert groups still count as one outage when you assign their signals to the same business service.

## 1. Assign a financial manager

An administrator can choose either option under **Users**. The standalone **Financial manager** role (`manager`) has viewer-level operational access. Additional manager access (`finance: true`) preserves the existing role, such as `responder`. Both options allow users to generate, view and export financial reports and confirm loss. With `NXS_ANOMALY_TEAM_SCOPING=true` managers see only their own teams. Otherwise they see all teams. Only administrators change service rates and rules. Legacy team grants provide read-only access to financial reports.

Choose the currency in the service editor and the report filter. Each outage retains its original currency. Totals are separate for each currency with no conversion. RUB is the default.

Financial data requires a signed-in web session. Regular notifications omit amounts. Check that the team has a [monitoring integration](INTEGRATIONS.md) that sends both firing and recovery events.

## 2. Set rates and business hours

As an administrator, open **Business impact → Business services → Add service**. Enter a name such as “Store database”, select a team and enable **Track new outages**.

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

Open **Estimated losses** and choose the team and interval in your profile time zone. Check the start, recovery and amount. Click **Export CSV** for a management report. The file contains financial data.

If the estimate keeps increasing after an incident closes, check that monitoring sent a recovery for each signal with the same `fingerprint` or `dedupe_key`. Without these fields, preserve the grouping key and labels except for `status`. An ACK or manual group closure does not stop the calculation.

Settings are captured when the outage starts. Editing the rate or disabling new calculations leaves the open outage unchanged. Earlier alerts are not replayed. The [API](API.md) uses hundredths of the selected currency.

## Independent losses in Community

The report adds losses across services. If database and storefront alerts represent the same lost sales, configure both signals under one service with a single rate. Create separate services for stores with independent revenue.

## Priority and recovery checks

In the service editor, select P1–P4 business priority independently of monitoring severity. Leave it empty if unknown. Choose the estimate basis, such as revenue or idle staff, to explain what the rate represents. Set the recovery check delay in minutes. An open outage shows a warning after this delay. Zero disables the check.

## Confirm loss

1. Select the period in which service recovered and the currency at outage start. Check the boundaries in [Shift handover](HANDOVER.md).
2. Click **Confirm loss** on a recovered outage. Enter actual loss excluding additional costs, then enter recovery costs separately. Select a cause and explain the calculation.
3. Check the confirmed total. For example, RUB 4,000 in lost revenue and RUB 600 in recovery costs give RUB 4,600 confirmed. Keep the tariff estimate separate. Adding it to the confirmation double counts the loss.

An outage from 07:50 to 08:10 at RUB 500/min produces RUB 5,000 of estimated loss on each side of an 08:00 boundary. The confirmation for the whole outage appears only in the second report. Recovery at exactly 08:00 assigns the confirmation to the period ending at 08:00.
