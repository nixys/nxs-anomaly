-- Keep revisions outside operational payloads and shared analytics.
CREATE TABLE nxs_episode_work (
    team_id text NOT NULL,
    entry_id text NOT NULL,
    revision integer NOT NULL CHECK (revision > 0),
    currency text NOT NULL,
    started_at timestamptz NOT NULL,
    ended_at timestamptz,
    data jsonb NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT now(),
    superseded_at timestamptz,
    PRIMARY KEY (team_id, entry_id, revision)
);
CREATE UNIQUE INDEX nxs_episode_work_head ON nxs_episode_work(team_id,entry_id) WHERE superseded_at IS NULL;
CREATE INDEX nxs_episode_work_period ON nxs_episode_work(team_id,currency,started_at) WHERE superseded_at IS NULL;
CREATE INDEX nxs_episode_work_history ON nxs_episode_work(team_id,(data->>'episode_id'),recorded_at,entry_id);
