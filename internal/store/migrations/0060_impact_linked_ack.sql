-- A source may keep firing after an operator closes its original group.
CREATE OR REPLACE FUNCTION nxs_impact_capture_ack() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE nxs_impact_outages o
       SET first_ack_at = NEW.acknowledged_at
     WHERE o.id IN (SELECT outage_id FROM nxs_impact_signals WHERE group_id = NEW.id
                    UNION ALL
                    SELECT s.outage_id FROM nxs_impact_signal_episodes l
                    JOIN nxs_impact_signals s ON s.id=l.signal_id
                    WHERE l.group_id=NEW.id AND l.episode_id=NEW.data->>'episode_id')
       AND o.started_at <= NEW.acknowledged_at
       AND (o.ended_at IS NULL OR NEW.acknowledged_at < o.ended_at)
       AND (o.first_ack_at IS NULL OR o.first_ack_at > NEW.acknowledged_at);
    RETURN NEW;
END $$;
