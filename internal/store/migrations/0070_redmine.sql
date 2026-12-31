-- Additive. Keep both ledgers on application rollback.
CREATE TABLE nxs_redmine_dispatch (
 marker text PRIMARY KEY, group_id text NOT NULL, episode text NOT NULL,
 base_url text NOT NULL, project text NOT NULL, initiator text NOT NULL,
 status text NOT NULL DEFAULT 'sending', issue_id bigint NOT NULL DEFAULT 0,
 created timestamptz NOT NULL DEFAULT now(), updated timestamptz NOT NULL DEFAULT now(),
 UNIQUE(group_id,episode,base_url,project)
);
CREATE TABLE nxs_telegram_actions (
 chat text NOT NULL, message bigint NOT NULL, action text NOT NULL,
 group_id text NOT NULL, episode text NOT NULL, destination text NOT NULL,
 recipient text NOT NULL, created timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(chat,message)
);
CREATE INDEX nxs_telegram_actions_by_action ON nxs_telegram_actions(action) WHERE action <> '';
