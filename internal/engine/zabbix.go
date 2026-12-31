package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"

	"github.com/nixys/nxs-anomaly/internal/model"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

var zabbixID = regexp.MustCompile("^[1-9][0-9]{0,19}$")

func (e *Engine) IngestZabbix(ctx context.Context, key string, body map[string]any) (map[string]any, error) {
	id := utils.StrVal(body, "event_id")
	value := utils.StrVal(body, "value")
	if !zabbixID.MatchString(id) || (value != "1" && value != "0") {
		return nil, errValidation("Zabbix requires event_id and value 1 or 0")
	}
	levels := []string{"unknown", "info", "warning", "warning", "error", "critical"}
	severity := utils.StrVal(body, "severity")
	if len(severity) != 1 || severity[0] < '0' || severity[0] > '5' {
		return nil, errValidation("Zabbix severity must be 0..5")
	}
	labels, err := utils.CoerceLabelMap(body["tags"])
	if err != nil {
		return nil, errValidation(err.Error())
	}
	if labels == nil {
		labels = map[string]string{}
	}
	labels["host"] = utils.StrVal(body, "host")
	labels["zabbix_event_id"] = id
	labels["zabbix_severity"] = severity
	status := "firing"
	if value == "0" {
		status = "resolved"
	}
	return e.IngestAlert(ctx, key, map[string]any{
		"title": utils.StrVal(body, "name"), "description": utils.StrVal(body, "description"),
		"source": "zabbix", "severity": levels[severity[0]-'0'], "labels": labelsAny(labels),
		"dedupe_key": "zabbix:" + id, "nxs_event_id": "zabbix:" + id + ":" + value, "status": status,
	})
}

// Operators bind an integration to a single installation. The ingress payload
// never selects a URL, API credential or write action.
type zabbixEndpoint struct {
	URL, Token string
	LegacyAuth bool
}

func zabbixFor(integration string) (zabbixEndpoint, bool) {
	var routes map[string]zabbixEndpoint
	raw := os.Getenv("NXS_ANOMALY_ZABBIX_ACK")
	if raw == "" || json.Unmarshal([]byte(raw), &routes) != nil {
		return zabbixEndpoint{}, false
	}
	z, ok := routes[integration]
	return z, ok && z.URL != "" && z.Token != ""
}

func queueZabbixAck(state *store.State, g model.AlertGroup, actor, ts string) {
	event, ok := strings.CutPrefix(g.DedupeKey(), "zabbix:")
	if !ok || !zabbixID.MatchString(event) {
		return
	}
	if _, enabled := zabbixFor(g.IntegrationID()); !enabled {
		return
	}
	n := buildNotification(g, "", "zabbix", event, "acknowledge", ts, "zabbix:"+g.ID()+":"+g.EpisodeID())
	n.ScheduleDelivery(map[string]any{"actor": actor})
	addNotification(state, n, nil)
}

func (e *Engine) deliverZabbixAck(ctx context.Context, n model.Notification) deliveryOutcome {
	z, ok := zabbixFor(n.IntegrationID())
	if !ok || !zabbixID.MatchString(n.Target()) {
		return skipped(skipNotConfigured, "Zabbix ACK route unavailable")
	}
	if out, blocked := e.deliveryCfg.Channels.checkOutboundPolicy("webhook", z.URL); blocked {
		return out
	}
	if err := checkWebhookURL(ctx, z.URL, e.deliveryCfg.ssrfGuardFor("webhook")); err != nil {
		return skipped(skipBlockedDestination, "Zabbix endpoint rejected")
	}
	body := map[string]any{"jsonrpc": "2.0", "method": "event.acknowledge", "id": 1, "params": map[string]any{
		"eventids": []string{n.Target()}, "action": 6, "message": "nxs-anomaly " + n.AlertGroupID() + " ACK " + utils.StrVal(n.Payload(), "actor"),
	}}
	if z.LegacyAuth {
		body["auth"] = z.Token
	}
	data, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, "POST", z.URL, bytes.NewReader(data))
	if err != nil {
		return skipped(skipNotConfigured, "invalid Zabbix URL")
	}
	req.Header.Set("Content-Type", "application/json-rpc")
	if !z.LegacyAuth {
		req.Header.Set("Authorization", "Bearer "+z.Token)
	}
	client := *e.deliveryCfg.clientFor("webhook")
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return failed("zabbix", "Zabbix ACK transport failure", 0, "")
	}
	defer func() { _ = resp.Body.Close() }()
	var reply struct {
		Result struct{ EventIDs []string }
		Error  json.RawMessage
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&reply) != nil || len(reply.Error) > 0 || len(reply.Result.EventIDs) != 1 || reply.Result.EventIDs[0] != n.Target() {
		return failed("zabbix", "Zabbix did not confirm event ACK", resp.StatusCode, "")
	}
	return delivered("zabbix", 200, "")
}
