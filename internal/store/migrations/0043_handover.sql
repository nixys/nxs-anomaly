-- Monetary adjustments are per outage, never copied to operational records.
ALTER TABLE nxs_impact_outages ADD COLUMN review jsonb;
CREATE TABLE nxs_handovers (
    id text PRIMARY KEY,
    team_id text NOT NULL REFERENCES nxs_anomaly_teams(id) ON DELETE CASCADE,
    schedule_id text NOT NULL,
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL,
    data jsonb NOT NULL,
    revision integer NOT NULL DEFAULT 1
);
CREATE INDEX nxs_handovers_recent ON nxs_handovers(team_id, ends_at DESC);
CREATE TABLE nxs_impact_dispatch (
    event_key text PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE nxs_impact_outages ADD COLUMN threshold_reached boolean NOT NULL DEFAULT false;
