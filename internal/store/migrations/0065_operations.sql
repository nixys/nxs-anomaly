CREATE TABLE nxs_operations (
 team_id text NOT NULL,
 kind text NOT NULL,
 id text NOT NULL,
 actor text NOT NULL,
 at timestamptz NOT NULL,
 data jsonb NOT NULL,
 PRIMARY KEY (team_id,kind,id)
);
CREATE INDEX nxs_operations_recent ON nxs_operations(team_id,kind,at DESC);
CREATE UNIQUE INDEX nxs_status_access ON nxs_operations(id) WHERE kind='page';
CREATE INDEX nxs_status_posts ON nxs_operations(team_id,(data->>'page'),at DESC) WHERE kind='post';
