package engine

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

func safeDashboard(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || !strings.HasPrefix(u.Path, "/d/") || len(raw) > 2048 {
		return "", errValidation("expected HTTPS Grafana dashboard URL")
	}
	q := u.Query()
	kept := url.Values{}
	for _, k := range []string{"from", "to", "viewPanel", "orgId"} {
		if v := q.Get(k); v != "" {
			if _, err := strconv.ParseUint(v, 10, 64); err != nil {
				return "", errValidation("use numeric Grafana time range and panel")
			}
			kept.Set(k, v)
		}
	}
	u.RawQuery = kept.Encode()
	u.Fragment = ""
	return u.String(), nil
}

func (e *Engine) PublicStatus(ctx context.Context, id, component string) ([]store.Operation, error) {
	rows, _, err := e.ReadStatus(ctx, id, component, "")
	return rows, err
}

func (e *Engine) Operations(ctx context.Context, p map[string]any) (any, error) {
	a := authz.FromContext(ctx)
	get := func(k string) string { return strings.TrimSpace(utils.StrVal(p, k)) }
	team, kind, action := get("team_id"), get("kind"), get("action")
	db, ok := e.ops, e.ops != nil
	if !ok || team == "" || !a.MayAccessTeam(team) || a.Mobile || !a.Can(authz.ActionRead) {
		return nil, errForbidden("team access required")
	}
	if _, err := e.GetItem(ctx, "teams", team); err != nil {
		return nil, err
	}
	if kind == "swap" {
		return e.Swap(ctx, p)
	}
	if kind == "payroll" || kind == "runbook" {
		return e.enterpriseOperation(ctx, db, p)
	}
	now := utils.UTCNow()
	if kind == "correlate" {
		if a.Kind != authz.KindUser || get("id") == "" || e.incidents == nil {
			return nil, errForbidden("incident required")
		}
		rows, err := e.incidents.Incidents(ctx, team, get("id"), 0)
		if err != nil {
			return nil, err
		}
		if len(rows) != 1 || len(rows[0].Events) == 0 {
			return nil, errNotFound("incident unavailable")
		}
		c := rows[0]
		at := c.Events[0].At
		events, err := db.Operations(ctx, team, "deploy", at.Add(-2*time.Hour), at.Add(time.Second))
		if err != nil {
			return nil, err
		}
		var matches []store.Operation
		for _, d := range events {
			if d.Data["environment"] != get("environment") || get("environment") == "" {
				continue
			}
			service := utils.StrVal(d.Data, "service")
			if !slices.ContainsFunc(c.Episodes, func(ep store.IncidentEpisode) bool { return ep.Service == service }) && c.Service != service {
				continue
			}
			d.Data["seconds_before"] = int64(at.Sub(d.At).Seconds())
			matches = append(matches, d)
		}
		return map[string]any{"items": matches, "anchor": at}, nil
	}
	if !slices.Contains([]string{"page", "post", "deploy"}, kind) || !a.CanEditTeam(team) {
		return nil, errForbidden("team editor required")
	}
	if action == "list" {
		return db.Operations(ctx, team, kind, time.Time{}, now.Add(time.Minute))
	}
	if action == "disable" && kind == "page" {
		return db.DisableOperation(ctx, team, kind, get("id"), a.ID)
	}
	var readers []string
	if raw, exists := p["readers"]; kind == "page" && (exists || action == "access") {
		if !enterpriseOps || a.Kind != authz.KindUser {
			return nil, errForbidden("enterprise user required")
		}
		var err error
		readers, err = readerList(raw)
		if err != nil {
			return nil, err
		}
		if action == "access" {
			return db.SetReaders(ctx, team, get("id"), a.ID, readers)
		}
	}
	if action != "create" {
		return nil, errValidation("unknown action")
	}
	v := store.Operation{ID: utils.MakeID(kind), At: now, Actor: a.ID, Data: map[string]any{}}
	var fields []string
	switch kind {
	case "page":
		if get("client") != "" && !enterpriseOps {
			return nil, errForbidden("enterprise required")
		}
		v.ID = hex.EncodeToString(randomPageKey())
		if get("client") != "" && readers == nil {
			readers = []string{}
		}
		fields = []string{"title"}
		if readers != nil {
			v.Data["readers"] = readers
		}
		if get("client") != "" {
			fields = append(fields, "client")
		}
	case "post":
		if !slices.Contains([]string{"operational", "degraded", "outage", "maintenance"}, get("state")) || len(get("component")) > 128 {
			return nil, errValidation("invalid component or state")
		}
		fields = []string{"page", "component", "state", "message"}
	case "deploy":
		if !slices.Contains([]string{"gitlab", "argocd"}, get("source")) {
			return nil, errValidation("expected gitlab or argocd")
		}
		if get("at") != "" {
			t, err := time.Parse(time.RFC3339, get("at"))
			if err != nil || t.After(now.Add(time.Minute)) {
				return nil, errValidation("invalid deployment timestamp")
			}
			v.At = t
		}
		sum := sha256.Sum256([]byte(strings.Join([]string{get("source"), get("service"), get("environment"), get("event_id")}, "\x00")))
		v.ID = hex.EncodeToString(sum[:])
		fields = []string{"service", "environment", "source", "version", "event_id"}
		if get("url") != "" {
			u, err := url.Parse(get("url"))
			if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
				return nil, errValidation("expected HTTPS change URL without credentials or query")
			}
			fields = append(fields, "url")
		}
	}
	for _, k := range fields {
		if get(k) == "" || len(get(k)) > 1024 {
			return nil, errValidation("invalid " + k)
		}
		v.Data[k] = get(k)
	}
	created, err := db.RecordOperation(ctx, team, kind, v)
	if err == nil && !created && kind == "post" {
		return nil, errValidation("page unavailable")
	}
	return map[string]any{"id": v.ID, "created": created}, err
}

func randomPageKey() []byte { b := make([]byte, 24); _, _ = rand.Read(b); return b }
