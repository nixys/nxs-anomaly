CREATE TABLE nxs_episode_quality (
 team_id text NOT NULL,
 group_id text NOT NULL,
 episode_id text NOT NULL,
 revision integer NOT NULL CHECK (revision>0),
 data jsonb NOT NULL,
 PRIMARY KEY (team_id,group_id,episode_id,revision)
);
