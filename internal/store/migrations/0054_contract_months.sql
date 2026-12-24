CREATE TABLE nxs_contract_months (
 team_id text NOT NULL,
 contract_id text NOT NULL,
 period date NOT NULL,
 revision integer NOT NULL CHECK(revision>0),
 contract_revision integer NOT NULL,
 event_id text NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 data jsonb NOT NULL,
 PRIMARY KEY(team_id,contract_id,period,revision),
 UNIQUE(team_id,contract_id,period,event_id),
 FOREIGN KEY(team_id,contract_id,contract_revision) REFERENCES nxs_contract_versions(team_id,contract_id,revision)
);
