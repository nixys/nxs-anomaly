CREATE TABLE nxs_provider_books (
 team_id text NOT NULL,
 currency text NOT NULL,
 period date NOT NULL,
 revision integer NOT NULL CHECK(revision>0),
 data jsonb NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(team_id,currency,period,revision)
);
