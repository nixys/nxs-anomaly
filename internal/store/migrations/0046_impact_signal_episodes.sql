-- The same active source signal may outlive several operational episodes.
-- Keep these links independent of group retention and of the priced intervals.
CREATE TABLE nxs_impact_signal_episodes (
    signal_id bigint NOT NULL REFERENCES nxs_impact_signals(id) ON DELETE CASCADE,
    group_id text NOT NULL,
    episode_id text NOT NULL,
    PRIMARY KEY (signal_id, group_id, episode_id)
);
CREATE INDEX nxs_impact_episode_lookup ON nxs_impact_signal_episodes(group_id, episode_id);
