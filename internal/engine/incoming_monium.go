package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
)

// Monium sends one event per sub-alert. The same alertId can be shared by
// multiple resources, so neither the display name nor the parent ID alone
// can identify which active group an OK event is allowed to close.
func (e *Engine) IngestMonium(ctx context.Context, key string, body map[string]any) (map[string]any, error) {
	var event struct {
		AlertID     string
		AlertName   string
		AlertStatus string
		Labels      map[string]string
		Annotations map[string]string
	}
	raw, err := json.Marshal(body)
	if err != nil || json.Unmarshal(raw, &event) != nil || strings.TrimSpace(event.AlertID) == "" || len(event.AlertID) > 256 {
		return nil, errValidation("invalid Monium event")
	}
	status, severity := "firing", "warning"
	switch strings.ToUpper(strings.TrimSpace(event.AlertStatus)) {
	case "OK":
		status = "resolved"
	case "ALARM":
		severity = "critical"
	case "ERROR":
		severity = "error"
	case "WARN", "WARNING", "NO_DATA", "NO DATA", "NODATA":
	default:
		return nil, errValidation("unknown Monium alertStatus")
	}
	labels := event.Labels
	if labels == nil {
		labels = map[string]string{}
	}
	// Marshal sorts label keys. A name or severity change does not change identity.
	identity, err := json.Marshal([]any{event.AlertID, labels})
	if err != nil {
		return nil, errValidation("invalid labels")
	}
	fingerprint := fmt.Sprintf("monium-%x", sha256.Sum256(identity))
	title := strDefault(event.AlertName, event.AlertID)
	labels["monium_alert_id"] = event.AlertID
	if labels["alertname"] == "" {
		labels["alertname"] = title
	}
	p := map[string]any{"title": title, "message": strDefault(event.Annotations["description"], title), "status": status, "severity": severity, "labels": labelsAny(labels), "annotations": labelsAny(event.Annotations), "source": "monium", "fingerprint": fingerprint, "dedupe_key": fingerprint}
	for _, k := range []string{"nxs_event_id", "eventId"} {
		if v, ok := body[k]; ok {
			p["nxs_event_id"] = v
			break
		}
	}
	return e.IngestAlert(ctx, key, p)
}
