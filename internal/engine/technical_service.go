package engine

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/nixys/nxs-anomaly/internal/utils"
)

// The integration owns the service card. Its ID and team are authoritative.
// Financial service matching remains in the separate impact catalog.
func setTechnicalService(integration, payload map[string]any) error {
	previous, _ := integration["technical_service"].(map[string]any)
	old, _ := previous["incident_rule"].(map[string]any)
	if err := parseTechnicalService(integration, payload); err != nil {
		return err
	}
	current, _ := integration["technical_service"].(map[string]any)
	rule, _ := current["incident_rule"].(map[string]any)
	if old != nil && utils.StrVal(old, "version") != utils.StrVal(rule, "version") {
		history, _ := integration["incident_rule_history"].([]any)
		history = append([]any{old}, history...)
		integration["incident_rule_history"] = history[:min(len(history), 20)]
	}
	return nil
}

func parseTechnicalService(integration, payload map[string]any) error {
	raw, present := payload["technical_service"]
	if !present {
		return nil
	}
	if raw == nil {
		delete(integration, "technical_service")
		return nil
	}
	data, ok := raw.(map[string]any)
	name, _ := data["name"].(string)
	tier, _ := data["criticality"].(string)
	name = strings.TrimSpace(name)
	if !ok || name == "" || len(name) > 200 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return errValidation("technical service name required (max 200 bytes)")
	}
	switch tier {
	case "P1", "P2", "P3", "P4":
	default:
		return errValidation("invalid technical service criticality")
	}
	svc := map[string]any{"name": name, "criticality": tier}
	for _, k := range []string{"runbook_url", "dashboard_url"} {
		v, exists := data[k]
		if !exists || v == "" {
			continue
		}
		link, ok := v.(string)
		u, err := url.Parse(link)
		if !ok || len(link) > 2048 || err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || strings.ContainsAny(link, "<>\\\"") || strings.IndexFunc(link, unicode.IsSpace) >= 0 {
			return errValidation("invalid technical service " + k)
		}
		svc[k] = link
	}
	if raw, ok := data["runbook_url_template"]; ok && raw != "" {
		pattern, valid := raw.(string)
		if _, reason := diagnosticURL(pattern, nil); !valid || reason != "" {
			return errValidation("runbook_url_template: " + reason)
		}
		svc["runbook_url_template"] = pattern
	}
	if raw, ok := data["redmine_profile"]; ok && raw != "" {
		name, valid := raw.(string)
		if !valid || !redmineProfileName.MatchString(name) {
			return errValidation("redmine_profile must be an uppercase profile name")
		}
		svc["redmine_profile"] = name
	}
	if err := setCoordinatorRole(svc, data); err != nil {
		return err
	}
	previous, _ := integration["technical_service"].(map[string]any)
	deps, present := data["depends_on"]
	if !present {
		deps = previous["depends_on"]
	}
	if deps != nil {
		var names []string
		encoded, err := json.Marshal(deps)
		if err != nil || json.Unmarshal(encoded, &names) != nil || len(names) > 32 {
			return errValidation("depends_on must list at most 32 service names")
		}
		seen := map[string]bool{name: true}
		for i, item := range names {
			item = strings.TrimSpace(item)
			if item == "" || len(item) > 200 || strings.IndexFunc(item, unicode.IsControl) >= 0 || seen[item] {
				return errValidation("invalid, duplicate or self-referencing service dependency")
			}
			names[i] = item
			seen[item] = true
		}
		if len(names) != 0 {
			svc["depends_on"] = names
		}
	}
	rawRule, present := data["incident_rule"]
	if utils.StrVal(data, "restore_rule_version") != "" {
		rawRule = map[string]any{}
		present = true
	}
	if raw := rawRule; !present {
		if old := previous["incident_rule"]; old != nil {
			svc["incident_rule"] = old
		}
	} else if raw != nil {
		if version := utils.StrVal(data, "restore_rule_version"); version != "" {
			history, _ := integration["incident_rule_history"].([]any)
			raw = nil
			for _, item := range history {
				old, _ := item.(map[string]any)
				if utils.StrVal(old, "version") == version {
					raw = old
					break
				}
			}
			if raw == nil {
				return errValidation("unknown historical rule")
			}
		}
		var q struct {
			Declare  string   `json:"declare_for_team_id"`
			Attach   bool     `json:"attach_if_unique"`
			Category string   `json:"suggest_category"`
			Invite   []string `json:"invite_user_ids"`
			After    *int     `json:"after_seconds"`
			Step     *int     `json:"step"`
			Mode     string   `json:"mode"`
		}
		b, err := json.Marshal(raw)
		if err != nil || json.Unmarshal(b, &q) != nil || (q.After == nil) == (q.Step == nil) || q.After != nil && (*q.After < 0 || *q.After > 2592000) || q.Step != nil && (*q.Step < 1 || *q.Step > 1000) || q.Mode != "draft" && q.Mode != "preview" || utils.StrVal(integration, "team_id") == "" {
			return errValidation("invalid incident rule")
		}
		if len(q.Invite) > 20 || !slices.Contains([]string{"", "action", "warning", "false_positive", "duplicate", "unknown"}, q.Category) {
			return errValidation("invalid invite list or suggested category")
		}
		slices.Sort(q.Invite)
		q.Invite = slices.Compact(q.Invite)
		rule := map[string]any{"mode": q.Mode}
		if q.Attach {
			rule["attach_if_unique"] = true
		}
		if q.Category != "" {
			rule["suggest_category"] = q.Category
		}
		if len(q.Invite) > 0 {
			rule["invite_user_ids"] = toAnySlice(q.Invite)
		}
		if q.After != nil {
			rule["after_seconds"] = *q.After
		} else {
			rule["step"] = *q.Step
		}
		old, _ := previous["incident_rule"].(map[string]any)
		if q.Declare != "" {
			if q.Mode != "draft" || q.Declare != utils.StrVal(integration, "team_id") || utils.StrVal(old, "mode") != "draft" {
				return errValidation("enable draft mode first for this team")
			}
			rule["declare_for_team_id"] = q.Declare
		}
		if utils.StrVal(old, "declare_for_team_id") == q.Declare && utils.BoolVal(old, "attach_if_unique", false) == q.Attach && utils.StrVal(old, "suggest_category") == q.Category && slices.Equal(anyToStringSlice(old["invite_user_ids"]), q.Invite) && utils.StrVal(old, "mode") == q.Mode && ((q.Step != nil && utils.IntVal(old, "step") == *q.Step) || (q.After != nil && old["after_seconds"] != nil && utils.IntVal(old, "after_seconds") == *q.After)) {
			rule["version"] = old["version"]
		} else {
			rule["version"] = utils.MakeID("rule")
		}
		svc["incident_rule"] = rule
	}
	integration["technical_service"] = svc
	return nil
}

func serviceLinks(service any) string {
	data, _ := service.(map[string]any)
	var text string
	if link := utils.StrVal(data, "runbook_url"); link != "" {
		text += "\nRunbook: " + link
	}
	if link := utils.StrVal(data, "dashboard_url"); link != "" {
		text += "\nDashboard: " + link
	}
	return text
}
