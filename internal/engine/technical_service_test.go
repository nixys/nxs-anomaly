package engine

import (
	"strings"
	"testing"

	"github.com/nixys/nxs-anomaly/internal/model"
)

func TestTechnicalServiceLinks(t *testing.T) {
	ms := ingestStore()
	e := crudEngine(ms)
	const link = "https://docs.example.org/checkout"
	svc := map[string]any{"name": "Checkout", "criticality": "P1", "runbook_url": link}
	set := func(value any) error {
		_, err := e.UpdateIntegration(adminCtx(), "int-1", map[string]any{"technical_service": value})
		return err
	}
	if err := set(svc); err != nil {
		t.Fatal(err)
	}
	for _, url := range []string{"javascript:alert(1)", "https://user:pass@host/", "https://host/x\nspoof", "//relative", "https://host/<tag>"} {
		if err := set(map[string]any{"name": "Bad", "criticality": "P1", "runbook_url": url}); err == nil {
			t.Fatal(url)
		}
	}
	preview, err := e.DebugRoute(adminCtx(), "key-1", map[string]any{"title": "Down"})
	if err != nil || !strings.Contains(preview["message_preview"].(string), link) {
		t.Fatal(preview, err)
	}
	group := model.WrapAlertGroup(ingestOne(t, e, "Down"))
	if err = set(nil); err != nil {
		t.Fatal(err)
	}
	text := renderNotificationText(nil, notificationPayload(group, nil, "page"), "{{ title }}")
	if !strings.Contains(text, link) {
		t.Fatal(text)
	}
	next := model.WrapAlertGroup(ingestOne(t, e, "Other"))
	if strings.Contains(renderNotificationText(nil, notificationPayload(next, nil, "page"), ""), link) {
		t.Fatal("removed link leaked")
	}
}
