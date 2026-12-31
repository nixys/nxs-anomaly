-- Existing FKs already protect new rows. Refuse an inconsistent upgrade
-- without deleting legacy credentials or sessions.
ALTER TABLE nxs_anomaly_user_credentials VALIDATE CONSTRAINT nxs_anomaly_user_credentials_user_fk;
ALTER TABLE nxs_anomaly_web_sessions VALIDATE CONSTRAINT nxs_anomaly_web_sessions_user_fk;
