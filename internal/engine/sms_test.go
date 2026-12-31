package engine

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/model"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/storetest"
)

type fakeSMS struct {
	*storetest.Store
	item store.SMSDispatch
	cost float64
}

func (f *fakeSMS) ReserveSMS(context.Context, string, store.SMSLimits) (store.SMSDispatch, error) {
	if f.item.Status == "" {
		f.item = store.SMSDispatch{Status: "reserved", Created: time.Now()}
		return store.SMSDispatch{Status: "new"}, nil
	}
	return f.item, nil
}
func (f *fakeSMS) RecordSMS(_ context.Context, _ string, r store.SMSDispatch, c float64) error {
	r.Created = f.item.Created
	f.item = r
	f.cost = c
	return nil
}
func TestSMSReceiptAndReplay(t *testing.T) {
	t.Setenv("NXS_ANOMALY_SMS_RU_KEY", "fake")
	f := &fakeSMS{Store: storetest.New()}
	e := New(f)
	orders := 0
	e.deliveryCfg.HTTPClient = &http.Client{Transport: diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.Form.Get("api_id") != "fake" || r.URL.RawQuery != "" {
			t.Fatal("unsafe or missing credentials")
		}
		reply := `{"status_code":100,"sms":{"id":{"status_code":103,"cost":2.5}}}`
		if r.URL.Path == "/sms/send" {
			orders++
			reply = `{"status_code":100,"sms":{"79990000000":{"status_code":100,"sms_id":"id"}}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})}
	n := model.NewNotification("g", "int", "usr", "sms", "+79990000000", "page", "2026-01-01T00:00:00Z", "key")
	ctx := context.Background()
	if r := e.deliverSMS(ctx, n); r.DeferredUntil.IsZero() {
		t.Fatalf("accepted SMS must wait for receipt: %+v", r)
	}
	for range 2 {
		if r := e.deliverSMS(ctx, n); r.Status != "delivered" {
			t.Fatal(r)
		}
	}
	if orders != 1 || f.cost != 2.5 {
		t.Fatal(orders, f.cost)
	}
	f.item.Status = "reserved"
	if e.deliverSMS(ctx, n).Status != "failed" || orders != 1 {
		t.Fatal("unsafe retry")
	}
}
func TestContactChannelsIgnoreLogAndUnavailable(t *testing.T) {
	u := map[string]any{"phone": "+79990000000", "notification_targets": []any{map[string]any{"type": "log", "target": "local"}, map[string]any{"type": "sms"}, map[string]any{"type": "email", "target": "a@example.net"}}}
	t.Setenv("NXS_ANOMALY_SMS_RU_KEY", "test")
	if got := contactChannels(u, DeliveryConfig{}); len(got) != 1 || got[0] != "sms" {
		t.Fatal(got)
	}
}
