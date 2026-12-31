package engine

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/nixys/nxs-anomaly/internal/utils"
)

var dashboardSegment = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

func grafanaBase(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 512 || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || strings.ContainsAny(raw, "?#%\\") || strings.HasSuffix(u.Host, ":") {
		return nil, false
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return nil, false
		}
	}
	u.Path = strings.TrimSuffix(u.Path, "/")
	if u.Path != "" {
		for _, part := range strings.Split(strings.TrimPrefix(u.Path, "/"), "/") {
			if !dashboardSegment.MatchString(part) {
				return nil, false
			}
		}
	}
	return u, true
}

func dashboardInt(v any) bool {
	switch x := v.(type) {
	case float64:
		return x > 0 && x <= 2147483647 && x == float64(int(x))
	case int:
		return x > 0 && x <= 2147483647
	case int64:
		return x > 0 && x <= 2147483647
	}
	return false
}
func dashboardWindow(r map[string]any) (time.Duration, time.Duration, string) {
	window := [2]time.Duration{30 * time.Minute, 10 * time.Minute}
	for i, k := range []string{"time_before", "time_after"} {
		if raw, ok := r[k]; ok {
			s, _ := raw.(string)
			d, err := time.ParseDuration(s)
			if err != nil || d < 0 || d%time.Millisecond != 0 {
				return 0, 0, k
			}
			window[i] = d
		}
	}
	if window[0]+window[1] <= 0 {
		return 0, 0, "time_after"
	}
	return window[0], window[1], ""
}
func validateGrafana(raw any) error {
	if raw == nil {
		return nil
	}
	g, _ := raw.(map[string]any)
	if _, ok := grafanaBase(utils.StrVal(g, "base_url")); !ok {
		return errValidation("grafana.base_url: expected HTTP(S) installation URL")
	}
	if v, ok := g["org_id"]; ok && !dashboardInt(v) {
		return errValidation("grafana.org_id: positive integer required")
	}
	rules, ok := g["dashboards"].([]any)
	if (!ok && g["dashboards"] != nil) || len(rules) > 32 {
		return errValidation("grafana.dashboards: expected up to 32 rules")
	}
	for k := range g {
		if k != "base_url" && k != "org_id" && k != "dashboards" {
			return errValidation("unknown grafana field: " + k)
		}
	}
	for i, raw := range rules {
		r, _ := raw.(map[string]any)
		invalid := func(k string) error {
			return errValidation(fmt.Sprintf("grafana.dashboards[%d].%s: invalid or missing value", i, k))
		}
		for k := range r {
			switch k {
			case "catalog_id", "name", "dashboard_uid", "slug", "panel_id", "match", "variables", "time_before", "time_after":
			default:
				return invalid(k)
			}
		}
		if name, _ := r["name"].(string); strings.TrimSpace(name) == "" || len(name) > 128 {
			return invalid("name")
		}
		if raw, ok := r["catalog_id"]; ok {
			id, _ := raw.(string)
			if !enterpriseOps || !dashboardSegment.MatchString(id) {
				return invalid("catalog_id")
			}
			for _, key := range []string{"dashboard_uid", "slug", "panel_id"} {
				if _, present := r[key]; present {
					return invalid(key)
				}
			}
		} else {
			for _, k := range []string{"dashboard_uid", "slug"} {
				if s, _ := r[k].(string); !dashboardSegment.MatchString(s) {
					return invalid(k)
				}
			}
			if v, ok := r["panel_id"]; ok && !dashboardInt(v) {
				return invalid("panel_id")
			}
		}
		if _, _, k := dashboardWindow(r); k != "" {
			return invalid(k)
		}
		for _, k := range []string{"match", "variables"} {
			if _, ok := r[k]; !ok && k == "variables" {
				continue
			}
			fields, ok := r[k].(map[string]any)
			if !ok || len(fields) > 32 || (k == "match" && len(fields) == 0) {
				return invalid(k)
			}
			for key, v := range fields {
				s, _ := v.(string)
				if strings.TrimSpace(key) == "" || len(key) > 128 || s == "" || len(s) > 512 || (k == "variables" && (!dashboardSegment.MatchString(key) || len(s) > 128)) {
					return invalid(k)
				}
			}
		}
	}
	return nil
}

func grafanaPort(u *url.URL) string {
	if u.Port() != "" {
		return u.Port()
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}

func trustedDashboard(raw string, base *url.URL, org string) bool {
	if raw == "" || len(raw) > 2048 || strings.ContainsAny(raw, "#\\ <>\t\n\r") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Scheme != base.Scheme || !strings.EqualFold(base.Hostname(), u.Hostname()) || grafanaPort(u) != grafanaPort(base) || u.RawPath != "" || strings.HasSuffix(u.Host, ":") {
		return false
	}
	path, ok := strings.CutPrefix(u.Path, base.Path+"/d/")
	parts := strings.Split(path, "/")
	if !ok || len(parts) > 2 {
		return false
	}
	for _, part := range parts {
		if !dashboardSegment.MatchString(part) {
			return false
		}
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return false
	}
	for k, values := range q {
		switch k {
		case "orgId":
			if len(values) != 1 || (org != "" && values[0] != org) {
				return false
			}
		case "from", "to", "viewPanel", "panelId", "timezone", "theme", "refresh", "kiosk", "fullscreen", "editPanel", "time", "time.window", "tab":
		default:
			if !strings.HasPrefix(k, "var-") || !dashboardSegment.MatchString(k[4:]) {
				return false
			}
		}
		for _, value := range values {
			if strings.ContainsAny(value, "\x00\r\n") {
				return false
			}
		}
	}
	return true
}

func ruleLinks(base *url.URL, org string, r map[string]any, labels map[string]string, start time.Time) (string, string, string) {
	match, _ := r["match"].(map[string]any)
	if len(match) == 0 {
		return "", "", "empty match"
	}
	for k, v := range match {
		if labels[k] != v {
			return "", "", "match"
		}
	}
	uid, slug := utils.StrVal(r, "dashboard_uid"), utils.StrVal(r, "slug")
	if !dashboardSegment.MatchString(uid) || !dashboardSegment.MatchString(slug) {
		return "", "", "invalid path"
	}
	before, after, field := dashboardWindow(r)
	if field != "" {
		return "", "", field
	}
	q := url.Values{}
	if org != "" {
		q.Set("orgId", org)
	}
	q.Set("from", strconv.FormatInt(start.Add(-before).UnixMilli(), 10))
	q.Set("to", strconv.FormatInt(start.Add(after).UnixMilli(), 10))
	vars, _ := r["variables"].(map[string]any)
	for k, v := range vars {
		label, _ := v.(string)
		if labels[label] == "" || len(labels[label]) > 2048 || !dashboardSegment.MatchString(k) {
			return "", "", "missing or invalid variable"
		}
		q.Set("var-"+k, labels[label])
	}
	u := *base
	u.Path += "/d/" + uid + "/" + slug
	u.RawQuery = q.Encode()
	dash, panel := u.String(), ""
	if id := utils.StrVal(r, "panel_id"); id != "" {
		q.Set("viewPanel", id)
		u.RawQuery = q.Encode()
		panel = u.String()
	}
	if len(dash) > 2048 || len(panel) > 2048 {
		return "", "", "URL too long"
	}
	return dash, panel, ""
}

// dashboardLinks is shared by route preview and the first firing of an episode.
// Only field names and rule indexes may appear in rejection diagnostics.
func dashboardLinks(integration, payload map[string]any, labels map[string]string, now time.Time) map[string]any {
	result := map[string]any{}
	service, _ := integration["technical_service"].(map[string]any)
	book, reason := serviceRunbook(service, labels)
	if reason != "" {
		result["runbook_reason"] = reason
	}
	if step := manualRedmine(service, utils.StrVal(integration, "team_id")); step != nil {
		result["redmine_action"] = redmineDestination(step)
	}
	if book != "" {
		result["runbook_url"] = book
	}
	var skips []string
	finish := func(source, dash, panel string) map[string]any {
		if dash == panel {
			dash = ""
		}
		if dash != "" {
			result["dashboard_url"] = dash
		}
		if panel != "" {
			result["panel_url"] = panel
		}
		if source != "" {
			result["dashboard_source"] = source
		}
		if len(skips) > 0 {
			result["dashboard_skips"] = skips
		}
		text := serviceLinks(map[string]any{"runbook_url": book, "dashboard_url": dash})
		if panel != "" {
			text += "\nPanel: " + panel
		}
		if text != "" {
			result["service_links"] = text
		}
		return result
	}
	g, _ := integration["grafana"].(map[string]any)
	if base, ok := grafanaBase(utils.StrVal(g, "base_url")); ok {
		org := utils.StrVal(g, "org_id")
		for _, source := range []string{"grafana_alerting", "annotations"} {
			data := annotationsAny(payload[source])
			pick := func(key string) string {
				raw := utils.StrVal(data, key)
				if trustedDashboard(raw, base, org) {
					return raw
				}
				if raw != "" {
					skips = append(skips, source+"."+key+": untrusted")
				}
				return ""
			}
			panel, dash := pick("panel_url"), pick("dashboard_url")
			if panel != "" || dash != "" {
				return finish(source, dash, panel)
			}
		}
		start, err := utils.ParseDatetime(utils.StrVal(payload, "starts_at"))
		if err != nil || start.IsZero() {
			start = now
		}
		for i, item := range anyList(g["dashboards"]) {
			r, _ := item.(map[string]any)
			if key := utils.StrVal(r, "catalog_id"); key != "" {
				if !enterpriseOps {
					continue
				}
				target := annotationsAny(annotationsAny(integration["grafana_targets"])[key])
				r = copyMap(r)
				for _, k := range []string{"dashboard_uid", "slug", "panel_id"} {
					r[k] = target[k]
				}
			}
			dash, panel, reason := ruleLinks(base, org, r, labels, start)
			if reason != "" {
				skips = append(skips, fmt.Sprintf("dashboards[%d]: %s", i, reason))
				continue
			}
			result["dashboard_rule"] = r["name"]
			return finish("rule", dash, panel)
		}
	}
	if dash := utils.StrVal(service, "dashboard_url"); dash != "" {
		return finish("static", dash, "")
	}
	return finish("", "", "")
}
