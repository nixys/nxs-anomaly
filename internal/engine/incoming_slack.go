package engine

import (
	"context"
	"strings"
)

func (e *Engine) IngestSlack(ctx context.Context, key string, body map[string]any) (map[string]any, error) {
	var lines []string
	var collect func(any, int)
	collect = func(v any, depth int) {
		if depth > 8 || len(lines) >= 128 {
			return
		}
		switch x := v.(type) {
		case string:
			if s := strings.TrimSpace(x); s != "" {
				lines = append(lines, s)
			}
		case []any:
			for _, item := range x {
				collect(item, depth+1)
			}
		case map[string]any:
			before := len(lines)
			for _, k := range []string{"pretext", "title", "text", "value", "fields", "blocks", "elements", "attachments"} {
				collect(x[k], depth+1)
			}
			if before == len(lines) {
				collect(x["fallback"], depth+1)
			}
		}
	}
	collect(body, 0)
	if len(lines) == 0 {
		return nil, errValidation("Slack text or message blocks required")
	}
	title, _, _ := strings.Cut(lines[0], "\n")
	if runes := []rune(title); len(runes) > 200 {
		title = string(runes[:200])
	}
	p := map[string]any{"title": title, "message": strings.Join(lines, "\n"), "source": "slack", "labels": map[string]any{"alertname": title, "source": "slack"}}
	for _, k := range []string{"nxs_event_id", "client_msg_id"} {
		if v, ok := body[k]; ok {
			p["nxs_event_id"] = v
			break
		}
	}
	return e.IngestAlert(ctx, key, p)
}
