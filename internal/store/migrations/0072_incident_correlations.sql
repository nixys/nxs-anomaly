-- A decision links two cases without moving episodes or changing escalation.
-- Keep the revision on unlink to reject a replay of an old confirmation.
CREATE TABLE nxs_incident_correlations (
    team_id text NOT NULL,
    first_id text NOT NULL REFERENCES nxs_incidents(id) ON DELETE CASCADE,
    second_id text NOT NULL REFERENCES nxs_incidents(id) ON DELETE CASCADE,
    revision integer NOT NULL CHECK (revision > 0),
    decision text NOT NULL CHECK (decision IN ('accepted','rejected','unlinked')),
    evidence jsonb NOT NULL,
    PRIMARY KEY (team_id,first_id,second_id),
    CHECK (first_id COLLATE "C" < second_id COLLATE "C")
);
