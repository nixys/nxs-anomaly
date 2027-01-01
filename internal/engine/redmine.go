package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/nixys/nxs-anomaly/internal/model"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

type redmineLedger interface {
	ClaimRedmine(context.Context, store.RedmineDispatch) (bool, error)
	FinishRedmine(context.Context, string, string, int64) error
	ReadRedmine(context.Context, string) (store.RedmineDispatch, error)
	BindTelegram(context.Context, store.TelegramAction) error
	TelegramReceipt(context.Context, string) (store.TelegramAction, error)
	TelegramBinding(context.Context, string, int64) (store.TelegramAction, error)
}

var redmineProfileName = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,47}$`)

// A team may select only its own operator-provisioned destinations. Only
// workers need the API key. No arbitrary environment lookup via the UI.
func manualRedmine(s map[string]any, team string) map[string]any {
	name := utils.StrVal(s, "redmine_profile")
	if !redmineProfileName.MatchString(name) {
		return nil
	}
	prefix := "NXS_ANOMALY_REDMINE_" + name + "_"
	if team == "" || os.Getenv(prefix+"TEAM_ID") != team {
		return nil
	}
	project := os.Getenv(prefix + "PROJECT")
	base := strings.TrimRight(os.Getenv(prefix+"URL"), "/")
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || strings.ContainsAny(base, "?#") || project == "" {
		return nil
	}
	return map[string]any{"url": base, "project": project, "tracker_type": "redmine", "token_env": prefix + "TOKEN"}
}

func redmineBase(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.Host = strings.ToLower(u.Host)
	if u.Scheme == "https" && u.Port() == "443" || u.Scheme == "http" && u.Port() == "80" {
		u.Host = strings.TrimSuffix(u.Host, ":"+u.Port())
	}
	return strings.TrimRight(u.String(), "/")
}

func redmineDestination(step map[string]any) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(redmineBase(utils.StrVal(step, "url"))+"\x00"+utils.StrVal(step, "project"))))
}

func issueMarker(group, episode, destination string) string {
	return fmt.Sprintf("nxs-%x", sha256.Sum256([]byte(group+"\x00"+episode+"\x00"+destination)))
}

func manualIssueText(g model.AlertGroup, service map[string]any, public string) (string, string) {
	l := g.Labels()
	rule := strings.TrimSpace(strDefault(utils.StrVal(l, "alertname"), g.Title()))
	for strings.HasPrefix(rule, "Monitoring Alert:") {
		rule = strings.TrimSpace(strings.TrimPrefix(rule, "Monitoring Alert:"))
	}
	env := strDefault(utils.StrVal(l, "environment"), utils.StrVal(l, "env"))
	sub := "Monitoring Alert: "
	if env != "" {
		sub += "[" + env + "] "
	}
	var b strings.Builder
	snapshot := g.Raw()
	fields := [][2]string{
		{"Проект", utils.StrVal(l, "project")},
		{"Сервис", utils.StrVal(service, "name")},
		{"Окружение", env},
		{"Объект", utils.StrVal(l, "instance")},
		{"Правило", rule},
		{"Приоритет", g.Severity()},
		{"Начало", strDefault(utils.StrVal(snapshot, "episode_started_at"), g.CreatedAt())},
		{"Группа", g.ID()},
		{"Эпизод", g.EpisodeID()},
		{"nxs-anomaly", AlertGroupURL(public, g.ID())},
		{"Ссылки", utils.StrVal(snapshot, "service_links")},
	}
	for _, f := range fields {
		if f[1] != "" {
			fmt.Fprintf(&b, "%s: %s\n", f[0], f[1])
		}
	}
	b.WriteString("\nВлияние и выполненные проверки:\nПоследние изменения:\nДействия и результат:\nСледующий шаг и передача L2:\nПроверка восстановления и подтверждённая причина:\n")
	return utils.TruncateRunes(sub+rule, 255), b.String()
}

func redmineClient(client *http.Client) *http.Client {
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

// Accept a single exact description line only from a complete, scoped result.
func findRedmine(ctx context.Context, c *http.Client, d store.RedmineDispatch, token string) int64 {
	q := url.Values{"project_id": {d.Project}, "status_id": {"*"}, "description": {"~" + d.Marker}, "limit": {"100"}, "subproject_id": {"!*"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.Base+"/issues.json?"+q.Encode(), nil)
	if err != nil || d.Project == "" {
		return 0
	}
	req.Header.Set("X-Redmine-API-Key", token)
	r, err := redmineClient(c).Do(req)
	if err != nil {
		return 0
	}
	defer r.Body.Close() //nolint:errcheck
	var v struct {
		Total  int `json:"total_count"`
		Issues []struct {
			ID          int64
			Description string
			Project     struct{ ID int64 }
		}
	}
	if r.StatusCode != 200 || json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&v) != nil || v.Total != len(v.Issues) {
		return 0
	}
	var found int64
	for _, issue := range v.Issues {
		if !strings.Contains("\n"+strings.ReplaceAll(issue.Description, "\r\n", "\n")+"\n", "\n"+d.Marker+"\n") {
			continue
		}
		if id, err := strconv.ParseInt(d.Project, 10, 64); err == nil && id != issue.Project.ID {
			return 0
		}
		if found != 0 || issue.ID <= 0 {
			return 0
		}
		found = issue.ID
	}
	return found
}

func (e *Engine) dispatchRedmine(ctx context.Context, p map[string]any, token string) (string, string, string) {
	d := store.RedmineDispatch{
		Marker:  utils.StrVal(p, "marker"),
		Group:   utils.StrVal(p, "alert_group_id"),
		Episode: utils.StrVal(p, "episode_id"), Base: redmineBase(utils.StrVal(p, "url")),
		Project:   utils.StrVal(p, "project"),
		Initiator: utils.StrVal(p, "initiator"),
	}
	if e.redmine == nil || d.Marker != issueMarker(d.Group, d.Episode, redmineDestination(p)) {
		return deliverySkipped, "invalid Redmine binding", ""
	}
	// A review must never reserve or create a ticket, even if a restore
	// removed the original reservation while the notification was queued.
	var first bool
	var err error
	if !utils.BoolVal(p, "reconcile_only", false) {
		first, err = e.redmine.ClaimRedmine(ctx, d)
		if err != nil {
			return "failed", "Redmine reservation unavailable", ""
		}
	}
	client := e.deliveryCfg.clientFor("issue")
	var status string
	var id int64
	if first {
		if token == "" && utils.StrVal(p, "token_env") != "" {
			status = "unavailable"
		} else {
			result, number, _ := createRedmineIssue(ctx, client, d.Base, token, d.Project, utils.StrVal(p, "subject"), utils.StrVal(p, "body"))
			status = result
			id, _ = strconv.ParseInt(number, 10, 64)
		}
	} else {
		old, err := e.redmine.ReadRedmine(ctx, d.Marker)
		if err != nil {
			return "failed", "Redmine lookup unavailable", ""
		}
		id, status = old.ID, old.Status
	}
	if status == "unknown" || status == "sending" {
		id = findRedmine(ctx, client, d, token)
		if status == "sending" && id == 0 {
			return "failed", "Redmine pending", ""
		}
		if id > 0 {
			status = "created"
		}
	}
	if err = e.redmine.FinishRedmine(ctx, d.Marker, status, id); err != nil {
		return "failed", "Redmine persistence unavailable", ""
	}
	if id > 0 {
		return "delivered", "", fmt.Sprintf("redmine_issue_%d", id)
	}
	return "failed", "Redmine " + status, ""
}
