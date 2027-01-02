package store

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

func TestServiceMapNames(t *testing.T) {
	if serviceMapName("  API ") != "API" || serviceMapName("api\nhidden") != "" {
		t.Fatal("invalid map node normalization")
	}
}

func TestServiceMapPostgres(t *testing.T) {
	s := newRateLimitTestStore(t)
	team := utils.MakeID("map")
	ctx := authz.NewContext(t.Context(), authz.Actor{Kind: authz.KindUser, TeamScoped: true, TeamIDs: []string{team}})
	if _, _, _, err := s.ServiceMap(ctx, team+"-other"); err == nil {
		t.Fatal("cross-team map")
	}
	exec := func(query string) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, query, team); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		exec("DELETE FROM nxs_incident_episodes WHERE starts_with(incident_id,$1)")
		exec("DELETE FROM nxs_incidents WHERE starts_with(id,$1)")
		exec("DELETE FROM nxs_impact_services WHERE starts_with(id,$1)")
		exec("DELETE FROM nxs_anomaly_integrations WHERE starts_with(id,$1)")
	}()
	exec(`INSERT INTO nxs_anomaly_integrations(id,team_id,name,data,deleted_at) VALUES
	 ($1||'a',$1,'alerts','{"technical_service":{"name":"api","depends_on":["db","db","api"]}}',NULL),
	 ($1||'b',$1,'alerts','{"technical_service":{"name":"db"}}',NULL),
	 ($1||'c',$1,'alerts','{}',NULL),
	 ($1||'d',$1,'alerts','{"technical_service":{"name":"removed"}}',now()),
	 ($1||'e',$1||'-other','alerts','{"technical_service":{"name":"another-team"}}',NULL)`)
	exec(`INSERT INTO nxs_impact_services(id,team_id,config) VALUES
	 ($1||'db',$1,jsonb_build_object('name','db','enabled',true,'depends_on',jsonb_build_array($1||'x',$1||'y'))),
	 ($1||'x',$1,'{"name":"storage","enabled":true,"depends_on":null}'),
	 ($1||'y',$1,'{"name":"private","enabled":true}')`)
	exec(`INSERT INTO nxs_anomaly_alert_groups(id,integration_id,status,created_at,data)
	 SELECT $1||n,$1||CASE WHEN n=1 THEN 'a' ELSE 'c' END,'open','2020-01-01',
	 jsonb_build_object('episode_id','ep'||n,'episode_started_at',CASE WHEN n=1 THEN '2027-01-01T10:00:00Z' END,
	 'labels',jsonb_build_object('service',CASE WHEN n=2 THEN 'storage' ELSE 'ignored' END,
	 'env','production','project','shop','depends_on',CASE WHEN n=1 THEN 'db' ELSE 'rack' END))
	 FROM generate_series(1,6) n`)
	exec(`INSERT INTO nxs_anomaly_alerts(id,integration_id,alert_group_id,received_at,data) VALUES
	 ($1||'old',$1||'c',$1||'2','2021-01-01','{"episode_id":"old"}'),
	 ($1||'new',$1||'c',$1||'2','2027-01-01T10:00:03Z','{"episode_id":"ep2"}')`)
	exec(`INSERT INTO nxs_incidents(id,team_id,revision,updated_at,data)
	 SELECT $1||n,$1,1,now(),jsonb_build_object('title','example','status',CASE WHEN n=3 THEN 'closed' ELSE 'draft' END,
	 'required_teams',CASE WHEN n=4 THEN '["other"]'::jsonb ELSE 'null'::jsonb END)
	 FROM generate_series(1,6) n`)
	exec(`INSERT INTO nxs_incident_episodes(incident_id,group_id,episode_id,linked_at,unlinked_at)
	 SELECT $1||n,$1||n,CASE WHEN n=5 THEN 'stale' ELSE 'ep'||n END,now(),CASE WHEN n=6 THEN now() END FROM generate_series(1,6) n`)

	nodes, edges, signals, err := s.ServiceMap(ctx, team)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 4 || nodes[0].Name != "api" || len(nodes[0].Integrations) != 1 || !slices.Equal(nodes[0].Incidents, []string{team + "1"}) ||
		nodes[1].Name != "db" || nodes[2].Name != "rack" ||
		nodes[2].Incidents == nil || nodes[2].Integrations == nil || nodes[3].Name != "storage" {
		t.Fatalf("unexpected services: %+v", nodes)
	}
	want := []ServiceEdge{{"api", "db", "configured"}, {"db", "storage", "impact"}, {"storage", "rack", "label"}}
	if !slices.Equal(edges, want) {
		t.Fatalf("edges: %+v", edges)
	}
	if len(signals) != 2 || signals[0].Started.Year() != 2027 || signals[1].Started.Sub(signals[0].Started) != 3*time.Second ||
		signals[1].DependsOn != "rack" || signals[0].Environment != "production" || signals[1].Project != "shop" {
		t.Fatalf("signals: %+v", signals)
	}
	exec(`DELETE FROM nxs_anomaly_alerts WHERE id=$1||'new'`)
	_, _, signals, err = s.ServiceMap(ctx, team)
	if err != nil || len(signals) != 2 || !signals[1].Started.IsZero() {
		t.Fatalf("group creation must not substitute for missing episode time: %+v, %v", signals, err)
	}
	exec(`INSERT INTO nxs_anomaly_integrations(id,team_id,data)
	 SELECT $1||'extra'||n,$1,jsonb_build_object('technical_service',jsonb_build_object('name','extra'||n))
	 FROM generate_series(1,501) n`)
	if _, _, _, err = s.ServiceMap(ctx, team); !errors.Is(err, ErrServiceMapLimit) {
		t.Fatalf("expected limit, got %v", err)
	}
}

func TestServiceMapActiveGroups(t *testing.T) {
	s := newRateLimitTestStore(t)
	team := utils.MakeID("map")
	ctx := authz.NewContext(t.Context(), authz.Actor{Kind: authz.KindUser, TeamScoped: true, TeamIDs: []string{team}})
	exec := func(query string) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, query, team); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		exec("DELETE FROM nxs_anomaly_alert_groups WHERE starts_with(id,$1)")
		exec("DELETE FROM nxs_anomaly_integrations WHERE starts_with(id,$1)")
	}()
	exec(`INSERT INTO nxs_anomaly_integrations(id,team_id,data,deleted_at)
	 SELECT $1||n,CASE WHEN n=3 THEN $1||'other' ELSE $1 END,
	 '{"technical_service":{"name":"pool"}}',CASE WHEN n=4 THEN now() END FROM generate_series(1,4) n`)
	exec(`INSERT INTO nxs_anomaly_alert_groups(id,integration_id,status,severity,data)
	 SELECT $1||n,$1||n,CASE n WHEN 1 THEN 'acknowledged' ELSE 'open' END,
	 CASE WHEN n=2 THEN 'warning' ELSE 'critical' END,
	 '{"labels":{"alertname":"Probe","cluster":"prod","namespace":"ops","service":"web","job":"http"}}'
	 FROM generate_series(1,4) n`)
	exec(`INSERT INTO nxs_anomaly_alert_groups(id,integration_id,status,severity,data)
	 SELECT $1||n,$1||'2',CASE WHEN n=5 THEN 'resolved' ELSE 'open' END,'info','{}' FROM generate_series(5,55) n`)
	nodes, edges, signals, err := s.ServiceMap(ctx, team)
	if err != nil || len(nodes) != 1 || len(edges)+len(signals) != 0 {
		t.Fatalf("standalone service: %+v %v", nodes, err)
	}
	a := nodes[0].Active
	want := ServiceAlertGroup{
		ID: team + "1", Title: "Probe", Status: "acknowledged", Severity: "critical",
		Cluster: "prod", Namespace: "ops", Service: "web", Job: "http",
	}
	if a == nil || a.Count != 52 || len(a.Groups) != 50 || a.Groups[0] != want || a.Groups[1].ID != team+"2" {
		t.Fatalf("active groups: %+v", a)
	}
	exec("UPDATE nxs_anomaly_alert_groups SET status='resolved' WHERE starts_with(id,$1)")
	nodes, _, _, err = s.ServiceMap(ctx, team)
	if err != nil || len(nodes) != 1 || nodes[0].Active == nil || nodes[0].Active.Count != 0 || nodes[0].Active.Groups == nil {
		t.Fatalf("resolved service: %+v %v", nodes, err)
	}
}
