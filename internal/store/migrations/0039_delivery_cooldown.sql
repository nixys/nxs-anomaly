-- Reuse the cluster-wide bucket lock for outbound delivery. Login buckets
-- leave this NULL and retain their existing behaviour.
ALTER TABLE nxs_anomaly_rate_buckets
    ADD COLUMN IF NOT EXISTS blocked_until timestamptz;
