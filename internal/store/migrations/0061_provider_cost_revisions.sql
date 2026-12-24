CREATE TABLE nxs_provider_cost_revisions (
 team_id text NOT NULL,
 currency text NOT NULL,
 period date NOT NULL CHECK (extract(day FROM period) = 1),
 revision integer NOT NULL CHECK (revision > 0),
 event_id text NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 data jsonb NOT NULL,
 PRIMARY KEY (team_id, currency, period, revision),
 UNIQUE (team_id, currency, period, event_id)
);
