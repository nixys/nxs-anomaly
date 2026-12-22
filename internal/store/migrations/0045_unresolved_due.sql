-- nxs:no-transaction
-- ListDueAlertGroups includes silenced groups. The older due index
-- excludes them and still serves the overdue gauge.
CREATE INDEX CONCURRENTLY IF NOT EXISTS nxs_anomaly_alert_groups_unresolved_due_idx
    ON nxs_anomaly_alert_groups (next_run_at)
    WHERE status <> 'resolved' AND next_run_at IS NOT NULL;
