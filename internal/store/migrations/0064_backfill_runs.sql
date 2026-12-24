CREATE TABLE nxs_backfill_runs (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 finished_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 team_id text NOT NULL,
 cluster_id text NOT NULL,
 currency text NOT NULL,
 price_source text NOT NULL,
 starts_at timestamptz NOT NULL,
 ends_at timestamptz NOT NULL CHECK (ends_at > starts_at),
 requests integer NOT NULL CHECK (requests > 0),
 remaining integer NOT NULL CHECK (remaining >= 0),
 reason text NOT NULL CHECK (reason IN ('cancelled','request_limit','unconfirmed','incomplete','complete'))
);
CREATE INDEX nxs_backfill_runs_history ON nxs_backfill_runs (team_id,cluster_id,currency,id DESC);
