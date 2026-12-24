-- A case is operational. Neither moving an episode nor closing a case
-- rewrites source signals, notifications, or financial reviews.
CREATE TABLE nxs_incidents (
    id text PRIMARY KEY,
    team_id text NOT NULL,
    revision integer NOT NULL CHECK (revision > 0),
    updated_at timestamptz NOT NULL,
    data jsonb NOT NULL
);
CREATE INDEX nxs_incidents_recent ON nxs_incidents(team_id,updated_at DESC,id);
CREATE TABLE nxs_incident_episodes (
    incident_id text NOT NULL REFERENCES nxs_incidents(id),
    group_id text NOT NULL,
    episode_id text NOT NULL,
    linked_at timestamptz NOT NULL,
    unlinked_at timestamptz,
    PRIMARY KEY (incident_id,group_id,episode_id)
);
CREATE UNIQUE INDEX nxs_incident_current ON nxs_incident_episodes(group_id,episode_id)
 WHERE unlinked_at IS NULL;
