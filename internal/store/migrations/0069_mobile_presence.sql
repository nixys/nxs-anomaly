CREATE TABLE nxs_mobile_presence (
 user_id text PRIMARY KEY REFERENCES nxs_anomaly_users(id) ON DELETE CASCADE,
 seen timestamptz NOT NULL DEFAULT now()
);
