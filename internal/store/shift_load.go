package store

import (
	"context"
	"time"
)

type ShiftLoad struct {
	Identified    int    `json:"identified"`
	TestEvents    int    `json:"test_events"`
	Integration   string `json:"integration"`
	Service       string `json:"service"`
	Rule          string `json:"rule"`
	Events        int    `json:"events"`
	Delivered     int    `json:"delivered"`
	Interruptions int    `json:"interruptions"`
	Night         int    `json:"night"`
	Reviewed      int    `json:"reviewed"`
	Noise         int    `json:"noise"`
	Unknown       int    `json:"unknown"`
}

// ShiftLoad attributes each episode to its first alert, including carry-over deliveries.
// Only aggregate counts leave the store. A retry updates the same notification.
func (s *pgStore) ShiftLoad(ctx context.Context, team string, from, to time.Time) ([]ShiftLoad, error) {
	rows, err := s.pool.Query(ctx, `
 WITH integrations AS (
 SELECT id,coalesce(data#>>'{technical_service,name}',name,'') service
 FROM nxs_anomaly_integrations WHERE team_id=$1 AND deleted_at IS NULL
 ), facts AS (
 SELECT a.integration_id iid,a.alert_group_id gid,nullif(a.data->>'episode_id','') ep,
 count(*) events,
 count(*) filter(where nullif(btrim(a.data#>>'{payload,nxs_event_id}'),'') IS NOT NULL
 AND (a.data#>'{payload,nxs_test}') IS DISTINCT FROM 'true'::jsonb) identified,
 count(*) filter(where a.data#>'{payload,nxs_test}'='true'::jsonb) tests,0 delivered,0 interruptions,0 night
 FROM nxs_anomaly_alerts a JOIN integrations i ON i.id=a.integration_id
 WHERE a.received_at >= $2 AND a.received_at < $3 AND a.status NOT IN ('ok','resolved','closed')
 GROUP BY 1,2,3
 UNION ALL
 SELECT g.integration_id,n.alert_group_id,nullif(n.data->>'episode_id',''),
 0,0,0,count(*),CASE WHEN nullif(n.user_id,'') IS NULL THEN 0 ELSE 1 END,
 CASE WHEN nullif(n.user_id,'') IS NOT NULL AND extract(hour FROM min(n.updated_at)
 AT TIME ZONE coalesce(z.name,'UTC')) NOT BETWEEN 6 AND 21 THEN 1 ELSE 0 END
 FROM nxs_anomaly_notifications n JOIN nxs_anomaly_alert_groups g ON g.id=n.alert_group_id
 JOIN integrations i ON i.id=g.integration_id
 LEFT JOIN nxs_anomaly_users u ON u.id=n.user_id
 LEFT JOIN pg_timezone_names z ON z.name=u.data->>'timezone'
 WHERE n.updated_at >= $2 AND n.updated_at < $3 AND n.status='delivered'
 AND coalesce(n.data->>'reason','')<>'alert resolved'
 AND n.channel IN ('telegram','slack','mattermost','max','email','call','mobile')
 GROUP BY 1,2,3,n.user_id,z.name
 ), episodes AS (
 SELECT iid,gid,ep,sum(events) events,sum(identified) identified,sum(tests) tests,sum(delivered) delivered,sum(interruptions) hits,sum(night) night
 FROM facts GROUP BY 1,2,3
 )
 SELECT e.iid,i.service,coalesce(a.rule,''),sum(events),sum(identified),sum(tests),sum(delivered),
 sum(CASE WHEN ep IS NULL THEN 0 ELSE hits END),sum(CASE WHEN ep IS NULL THEN 0 ELSE night END),
 sum(CASE WHEN q.label IN ('action','warning','duplicate','false_positive') THEN hits ELSE 0 END),
 sum(CASE WHEN q.label IN ('duplicate','false_positive') THEN hits ELSE 0 END),
 sum(CASE WHEN ep IS NULL THEN delivered ELSE 0 END)
 FROM episodes e JOIN integrations i ON i.id=e.iid
 LEFT JOIN LATERAL (
 SELECT coalesce(nullif(data#>>'{labels,alertname}',''),route_id) rule
 FROM nxs_anomaly_alerts WHERE alert_group_id=e.gid AND integration_id=e.iid
 AND data->>'episode_id'=e.ep AND status NOT IN ('ok','resolved','closed') ORDER BY received_at,id LIMIT 1
 ) a ON true
 LEFT JOIN LATERAL (
 SELECT data->>'category' label FROM nxs_episode_quality WHERE team_id=$1 AND group_id=e.gid AND episode_id=e.ep
 ORDER BY revision DESC LIMIT 1
 ) q ON true GROUP BY 1,2,3 ORDER BY 1,2,3`, team, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []ShiftLoad{}
	for rows.Next() {
		var r ShiftLoad
		if err = rows.Scan(&r.Integration, &r.Service, &r.Rule, &r.Events, &r.Identified, &r.TestEvents, &r.Delivered, &r.Interruptions, &r.Night, &r.Reviewed, &r.Noise, &r.Unknown); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}
