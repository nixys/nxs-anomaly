-- Deliberately separate from generic collections and alert/notification payloads.
CREATE TABLE nxs_impact_managers (
    team_id text REFERENCES nxs_anomaly_teams(id) ON DELETE CASCADE,
    user_id text REFERENCES nxs_anomaly_users(id) ON DELETE CASCADE,
    PRIMARY KEY (team_id, user_id)
);
CREATE TABLE nxs_impact_services (
    id text PRIMARY KEY,
    team_id text NOT NULL,
    config jsonb NOT NULL
);
CREATE INDEX nxs_impact_services_team ON nxs_impact_services(team_id);

-- A snapshot pins both the calendar and the signal rules for an outage.
CREATE TABLE nxs_impact_outages (
    id text PRIMARY KEY,
    service_id text NOT NULL REFERENCES nxs_impact_services(id),
    config jsonb NOT NULL,
    started_at timestamptz NOT NULL,
    ended_at timestamptz
);
CREATE UNIQUE INDEX nxs_impact_one_open ON nxs_impact_outages(service_id) WHERE ended_at IS NULL;
CREATE INDEX nxs_impact_history ON nxs_impact_outages(service_id, ended_at);
CREATE TABLE nxs_impact_signals (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    outage_id text NOT NULL REFERENCES nxs_impact_outages(id),
    integration_id text NOT NULL,
    signal_key text NOT NULL,
    group_id text NOT NULL,
    percent integer NOT NULL CHECK (percent BETWEEN 1 AND 100),
    started_at timestamptz NOT NULL,
    ended_at timestamptz
);
CREATE INDEX nxs_impact_signals_outage ON nxs_impact_signals(outage_id);
CREATE INDEX nxs_impact_replays ON nxs_impact_signals(integration_id, signal_key, ended_at) WHERE ended_at IS NOT NULL;
CREATE UNIQUE INDEX nxs_impact_active ON nxs_impact_signals(integration_id, signal_key, outage_id)
    WHERE ended_at IS NULL;

-- Preserve elapsed maintenance when a window is shortened or removed.
CREATE TABLE nxs_impact_maintenance (
    integration_ids jsonb NOT NULL,
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL
);
CREATE FUNCTION nxs_impact_keep_maintenance() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.starts_at < now() AND OLD.ends_at IS NOT NULL THEN
        INSERT INTO nxs_impact_maintenance VALUES
            (OLD.data->'integration_ids', OLD.starts_at, least(OLD.ends_at,now()));
    END IF;
    RETURN OLD;
END $$;
CREATE TRIGGER nxs_impact_keep_window AFTER UPDATE OR DELETE ON nxs_anomaly_maintenance_windows
    FOR EACH ROW EXECUTE FUNCTION nxs_impact_keep_maintenance();
