-- Stable IDs are local to the financial team. A rename is a new revision.
CREATE TABLE nxs_contract_versions (
 team_id text NOT NULL,
 contract_id text NOT NULL,
 customer_id text NOT NULL,
 revision integer NOT NULL CHECK (revision>0),
 effective_month date NOT NULL,
 data jsonb NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(team_id,contract_id,revision)
);
CREATE INDEX nxs_contract_period ON nxs_contract_versions(team_id,contract_id,effective_month DESC,revision DESC);
