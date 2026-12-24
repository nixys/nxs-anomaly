CREATE TABLE nxs_order_models (
 outage_id text NOT NULL REFERENCES nxs_impact_outages(id) ON DELETE CASCADE,
 ended_at timestamptz NOT NULL,
 revision integer NOT NULL,
 data jsonb NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(outage_id,ended_at,revision)
);
CREATE TABLE nxs_impact_review_history (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 outage_id text NOT NULL REFERENCES nxs_impact_outages(id) ON DELETE CASCADE,
 data jsonb NOT NULL
);
CREATE INDEX nxs_review_history_outage ON nxs_impact_review_history(outage_id,id);
CREATE FUNCTION nxs_keep_review() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.review IS NOT NULL AND OLD.review IS DISTINCT FROM NEW.review THEN
  INSERT INTO nxs_impact_review_history(outage_id,data) VALUES(OLD.id,OLD.review);
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER nxs_keep_review BEFORE UPDATE OF review ON nxs_impact_outages FOR EACH ROW EXECUTE FUNCTION nxs_keep_review();
