# Shift handover

## Alert time zone

Open **Alert time zone** in Alerts, Alert groups or the group detail view. Search by name, for example Asia/Novosibirsk, or choose UTC. Alert, acknowledgement and timeline timestamps use the offset applicable on the event date. Durations stay the same.

This browser remembers the choice per account. **Default** restores the profile zone or browser fallback. Enter handover intervals in the profile zone shown on the form. Changing the display does not affect schedules, delivery rules or other users.

## Choose an export

| Task | Where to go in the web UI | What the CSV contains |
|---|---|---|
| Inspect monitoring events | **Alerts → Shift report** | Alerts by receipt time, including messages and labels. Status, severity and integration filters from the list apply |
| Find outstanding incidents | **Alerts → Shift handover** | Group episodes in the selected scope, including incidents already open at the start. Alert list filters do not apply |
| Reconcile losses | [Business impact](BUSINESS_IMPACT.md) | Estimates for one currency and period. Requires financial access |

Enter times in your profile time zone. The start is inclusive and the end exclusive. For a Monday 20:00 to Tuesday 08:00 shift, select two different dates. An alert received at exactly 08:00 belongs to the next export. A group opened at 19:50 and closed at 20:15 without new alerts appears in the handover even if the event export is empty.

## Select the report scope

**All accessible teams** is the default. It includes accessible teams and unassigned integrations. The CSV includes the team for each episode. Administrators see integration, received alert and open episode counts per team. Click a row label to inspect the same period.

**No team** includes only visible unassigned integrations. Both aggregate views support reading and export. Select **One team** to access notes, tasks and history.

A warning appears when the selected team has no integrations. Open **Integrations → select an integration → Overview**, choose the owning team and save. Clearing the field makes the integration visible to everyone with read access. Moving an integration requires edit rights on both sides. Use Terraform for Terraform-managed integrations. Rebuilt historical reports use the current team.

## Finish a shift

1. Sign in to the web UI, open **Shift handover**, choose a team and an interval of up to 366 days. Check the dates and time zone.
2. Compare the alert count with incident episodes. A reopened group can contribute multiple episodes. **Carried in** counts incidents already open at the start. Check that carried in + new = closed + still open.
3. Review episodes without ACK and those still open. MTTA and MTTR show mean seconds from episode start to first ACK and resolution respectively. Each average excludes episodes missing that event. A carried incident includes time before the shift.
4. Record what you checked in the notes. Enter one task per line, for example “Alex to check replica lag at 08:30”. Click **Save handover**. Writing requires respond permission, available to responder, editor and admin.
5. Download the CSV if you need a file. Notes and tasks stay in team history. Authorized users can see a separate financial summary. The handover CSV omits its amounts. Review free text and labels before sharing files outside the team.

## Start a shift

Open **Recent team handovers**, locate the interval and review the tasks. Mark items complete as you work. If two people edit at once, refresh and check the latest changes. History shows up to 100 recent team entries regardless of the period selected.

Compare P1–P4 business priority with technical severity in the group list. If **Check recovery** appears, verify service health and the recovery signal. Resolving a group manually leaves the outage estimate running.

The summary includes integrations that currently belong to the selected team and have not been deleted. Once old alerts and logs expire, rebuilding a summary can produce incomplete results. Save the CSV at handover time if you need a snapshot. See [Operations](OPERATIONS.md) for delivery checks.
