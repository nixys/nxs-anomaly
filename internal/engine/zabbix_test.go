package engine

import (
	"context"
	"encoding/json"
	"github.com/nixys/nxs-anomaly/internal/model"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestZabbixJSONRPC(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		confirmed := false
		api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var v struct {
				Method, Auth string
				Params       struct {
					Action   int
					EventIDs []string
					Message  string
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
				t.Error(err)
				return
			}
			if v.Method != "event.acknowledge" || v.Params.Action != 6 || len(v.Params.EventIDs) != 1 || v.Params.EventIDs[0] != "99" || v.Params.Message != "nxs-anomaly g ACK alice" {
				t.Error(v)
			}
			if (v.Auth == "token") != legacy || (r.Header.Get("Authorization") == "Bearer token") == legacy {
				t.Error("wrong credential mode")
			}
			if !confirmed {
				_, _ = w.Write([]byte(`{"error":{"code":-1}}`))
				return
			}
			_, _ = w.Write([]byte(`{"result":{"eventids":["99"]}}`))
		}))
		cfg, _ := json.Marshal(map[string]zabbixEndpoint{"int": {api.URL, "token", legacy}})
		t.Setenv("NXS_ANOMALY_ZABBIX_ACK", string(cfg))
		e := &Engine{deliveryCfg: DeliveryConfig{HTTPClient: api.Client()}}
		n := model.NewNotification("g", "int", "", "zabbix", "99", "acknowledge", "", "key")
		n.ScheduleDelivery(map[string]any{"actor": "alice"})
		if r := e.deliverZabbixAck(context.Background(), n); r.Status != "failed" {
			t.Error(r)
		}
		confirmed = true
		if r := e.deliverZabbixAck(context.Background(), n); r.Status != "delivered" {
			t.Error(r)
		}
		api.Close()
	}
}
