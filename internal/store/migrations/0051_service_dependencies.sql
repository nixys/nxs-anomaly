-- Existing links are only known from installation of this migration.
CREATE TABLE nxs_impact_topology (
 revision bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 service_id text NOT NULL,
 team_id text NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 name text NOT NULL,
 customer text NOT NULL,
 enabled boolean NOT NULL,
 parents jsonb NOT NULL
);
CREATE INDEX nxs_impact_topology_time ON nxs_impact_topology(service_id,recorded_at DESC,revision DESC);
INSERT INTO nxs_impact_topology(service_id,team_id,name,customer,enabled,parents)
 SELECT id,team_id,config->>'name',COALESCE(config->>'customer',''),(config->>'enabled')::boolean,
 COALESCE(config->'depends_on','[]'::jsonb) FROM nxs_impact_services;
