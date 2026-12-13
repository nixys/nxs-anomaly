-- Keep the earliest ACK across the groups of a service outage. The operational
-- timestamp is mutable (repeat ACK, unacknowledge, reopen, group retention).
ALTER TABLE nxs_impact_outages ADD COLUMN first_ack_at timestamptz;
CREATE INDEX nxs_impact_signal_group ON nxs_impact_signals(group_id, outage_id);

CREATE FUNCTION nxs_impact_capture_ack() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE nxs_impact_outages o
       SET first_ack_at = NEW.acknowledged_at
     WHERE o.id IN (SELECT outage_id FROM nxs_impact_signals WHERE group_id = NEW.id)
       AND o.started_at <= NEW.acknowledged_at
       AND (o.ended_at IS NULL OR NEW.acknowledged_at < o.ended_at)
       AND (o.first_ack_at IS NULL OR o.first_ack_at > NEW.acknowledged_at);
    RETURN NEW;
END $$;
CREATE TRIGGER nxs_impact_ack AFTER UPDATE OF acknowledged_at ON nxs_anomaly_alert_groups
    FOR EACH ROW WHEN (NEW.acknowledged_at IS NOT NULL AND OLD.acknowledged_at IS DISTINCT FROM NEW.acknowledged_at)
    EXECUTE FUNCTION nxs_impact_capture_ack();

-- For existing outages use the earliest retained evidence. An absent ACK
-- stays unknown, including when both the group and its timeline have expired.
WITH retained AS (
    SELECT s.outage_id, min(a.ack) AS first_ack
      FROM nxs_impact_signals s
      JOIN nxs_impact_outages o ON o.id=s.outage_id
      JOIN nxs_anomaly_alert_groups g ON g.id=s.group_id
      CROSS JOIN LATERAL (
          SELECT g.acknowledged_at AS ack
          UNION ALL
          SELECT (entry->>'created_at')::timestamptz
            FROM jsonb_array_elements(g.data->'logs') entry
           WHERE entry->>'type'='acknowledged'
      ) a
     WHERE a.ack >= o.started_at AND (o.ended_at IS NULL OR a.ack < o.ended_at)
     GROUP BY s.outage_id
)
UPDATE nxs_impact_outages o SET first_ack_at=r.first_ack
  FROM retained r WHERE o.id=r.outage_id;
