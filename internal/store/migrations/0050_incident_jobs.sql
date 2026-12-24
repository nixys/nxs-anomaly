-- Job readiness is committed with the original group/step, including when
-- the first matching step is reached inside the ingest transaction.
CREATE TABLE nxs_incident_jobs (
 action_key text PRIMARY KEY,
 group_id text NOT NULL,
 episode_id text NOT NULL,
 team_id text NOT NULL,
 rule_version text NOT NULL,
 due_at timestamptz NOT NULL,
 outcome text,
 finished_at timestamptz,
 incident_id text
);
CREATE INDEX nxs_incident_jobs_due ON nxs_incident_jobs(due_at,action_key) WHERE outcome IS NULL;
CREATE FUNCTION nxs_enqueue_incident_job() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE j jsonb := NEW.data->'incident_job';
BEGIN
 IF TG_OP='UPDATE' AND OLD.data->'incident_job'=j THEN RETURN NEW; END IF;
 INSERT INTO nxs_incident_jobs(action_key,group_id,episode_id,team_id,rule_version,due_at)
 VALUES(j->>'key',NEW.id,NEW.data->>'episode_id',j->>'team_id',j->>'version',(j->>'due_at')::timestamptz)
 ON CONFLICT DO NOTHING;
 RETURN NEW;
END $$;
CREATE TRIGGER nxs_enqueue_incident_job AFTER INSERT OR UPDATE OF data ON nxs_anomaly_alert_groups
 FOR EACH ROW WHEN (NEW.data#>>'{incident_job,due_at}' IS NOT NULL)
 EXECUTE FUNCTION nxs_enqueue_incident_job();
