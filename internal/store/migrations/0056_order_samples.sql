CREATE TABLE nxs_order_samples (
 outage_id text NOT NULL REFERENCES nxs_impact_outages(id) ON DELETE CASCADE,
 ended_at timestamptz NOT NULL,
 week integer NOT NULL CHECK(week BETWEEN 0 AND 6),
 attempts integer NOT NULL,
 retry_at timestamptz NOT NULL,
 evidence jsonb,
 PRIMARY KEY(outage_id,ended_at,week)
);
CREATE INDEX nxs_order_closed ON nxs_impact_outages(ended_at) WHERE config->>'order_unit' IN ('counter','per_second');
