-- nxs:no-transaction
-- The retry_due index omits rows without a next_retry_at. The backlog
-- gauge counts those rows too, including while a retry is being scheduled.
CREATE INDEX CONCURRENTLY IF NOT EXISTS nxs_anomaly_notifications_retry_count_idx
    ON nxs_anomaly_notifications (status)
    WHERE status = 'retry_scheduled';
