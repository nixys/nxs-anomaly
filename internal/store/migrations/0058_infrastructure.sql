CREATE TABLE nxs_infrastructure (
 team_id text NOT NULL,
 cluster_id text NOT NULL,
 starts_at timestamptz NOT NULL,
 currency text NOT NULL,
 data jsonb NOT NULL,
 imported_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(team_id,cluster_id,starts_at)
);
