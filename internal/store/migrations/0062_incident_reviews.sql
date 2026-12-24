CREATE TABLE nxs_incident_reviews (
 incident_id text NOT NULL REFERENCES nxs_incidents(id),
 revision integer NOT NULL CHECK (revision > 0),
 data jsonb NOT NULL,
 PRIMARY KEY (incident_id,revision)
);
CREATE TABLE nxs_action_reminders (
 incident_id text NOT NULL REFERENCES nxs_incidents(id),
 task_id text NOT NULL,
 owner_id text NOT NULL,
 due_at timestamptz NOT NULL,
 threshold text NOT NULL,
 sent_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY (incident_id,task_id,owner_id,due_at,threshold)
);
