-- Only editable bot posts have a receipt. A change during an edit must leave
-- another edit pending, even when two workers finish in reverse order.
CREATE TABLE nxs_chat_messages (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    group_id text NOT NULL REFERENCES nxs_anomaly_alert_groups(id) ON DELETE CASCADE,
    episode text NOT NULL, platform text NOT NULL, room text NOT NULL,
    message_id text NOT NULL, body text NOT NULL, recipient text NOT NULL,
    action text NOT NULL, marker text NOT NULL,
    due timestamptz, lease timestamptz, attempts integer NOT NULL DEFAULT 0,
    UNIQUE (platform,room,message_id)
);
CREATE INDEX nxs_chat_by_group ON nxs_chat_messages(group_id);
CREATE INDEX nxs_chat_by_marker ON nxs_chat_messages(marker) WHERE marker <> '';
CREATE INDEX nxs_chat_due ON nxs_chat_messages(due) WHERE due IS NOT NULL;

CREATE FUNCTION nxs_refresh_chat() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_TABLE_NAME = 'nxs_redmine_dispatch' THEN
   UPDATE nxs_chat_messages SET due=now(), attempts=0 WHERE marker=NEW.marker AND marker<>'';
 ELSE
   UPDATE nxs_chat_messages SET due=now(), attempts=0 WHERE group_id=NEW.id;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER nxs_chat_status AFTER UPDATE ON nxs_anomaly_alert_groups
 FOR EACH ROW WHEN (OLD.status IS DISTINCT FROM NEW.status OR OLD.data->>'episode_id' IS DISTINCT FROM NEW.data->>'episode_id')
 EXECUTE FUNCTION nxs_refresh_chat();
CREATE TRIGGER nxs_chat_issue AFTER UPDATE ON nxs_redmine_dispatch
 FOR EACH ROW WHEN (OLD.status IS DISTINCT FROM NEW.status OR OLD.issue_id IS DISTINCT FROM NEW.issue_id)
 EXECUTE FUNCTION nxs_refresh_chat();
