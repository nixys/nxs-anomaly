-- No phone numbers, message bodies or credentials in the dispatch ledger.
CREATE TABLE nxs_sms_dispatch (
 notification text PRIMARY KEY, created timestamptz NOT NULL DEFAULT now(),
 route smallint NOT NULL DEFAULT 0, receipt text NOT NULL DEFAULT '',
 status text NOT NULL DEFAULT 'reserved', cost numeric(14,4) NOT NULL DEFAULT 0
);
CREATE INDEX nxs_sms_created ON nxs_sms_dispatch(created);
CREATE VIEW nxs_sms_monthly AS SELECT date_trunc('month',created AT TIME ZONE 'UTC') AS month_utc,
 route,status,count(*) AS messages,sum(cost) AS rubles FROM nxs_sms_dispatch GROUP BY 1,2,3;
