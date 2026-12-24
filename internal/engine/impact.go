package engine

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/impact"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

func (e *Engine) CanViewImpact(ctx context.Context) bool {
	a := authz.FromContext(ctx)
	db := e.impactStore
	return db != nil && !a.Mobile && a.Kind == authz.KindUser && (a.Role == authz.RoleAdmin || a.Role == authz.RoleManager || a.Finance || db.IsImpactManager(ctx, a.ID))
}
func (e *Engine) impactAccess(ctx context.Context) (store.ImpactStore, store.ImpactCatalog, error) {
	a := authz.FromContext(ctx)
	db := e.impactStore
	admin := a.Role == authz.RoleAdmin
	if db == nil || a.Mobile || a.Kind != authz.KindUser {
		return nil, store.ImpactCatalog{}, errForbidden("business impact access required")
	}
	c, err := db.ImpactCatalog(ctx, a)
	if err == nil && !admin && a.Role != authz.RoleManager && !a.Finance && len(c.Teams) == 0 {
		err = errForbidden("business impact access required")
	}
	return db, c, err
}

func (e *Engine) SaveBusinessImpact(ctx context.Context, body map[string]any, grant bool) (map[string]any, error) {
	if authz.FromContext(ctx).Role != authz.RoleAdmin {
		return nil, errForbidden("report access only")
	}
	db, c, err := e.impactAccess(ctx)
	if err != nil {
		return nil, err
	}
	if _, ok := body["enabled"].(bool); !ok {
		return nil, errValidation("enabled is required")
	}
	var svc impact.Service
	raw, err := json.Marshal(body)
	if err != nil || json.Unmarshal(raw, &svc) != nil {
		return nil, errValidation("invalid business service")
	}
	if !slices.ContainsFunc(c.Teams, func(t store.ImpactOption) bool { return t.ID == svc.Team }) {
		return nil, errForbiddenTeam("business impact")
	}
	action, entity, user := AuditUpdate, "business_service", ""
	detail := map[string]any{"team_id": svc.Team, "enabled": svc.Enabled}
	if grant {
		user = utils.StrVal(body, "user_id")
		if !slices.ContainsFunc(c.Users, func(u store.ImpactOption) bool { return u.ID == user }) {
			return nil, errValidation("unknown user")
		}
		entity, svc.ID = "impact_manager", user
	} else {
		for _, key := range []string{"rate", "off_rate", "start", "end"} {
			if body[key] == nil {
				return nil, errValidation(key + " is required")
			}
		}
		if (svc.Customer != "" || svc.Query != "" || len(svc.Escalations) > 0) && !e.AnalyticsSupported() {
			return nil, errValidation("Enterprise settings unavailable")
		}
		for _, rule := range svc.Escalations {
			if rule.Limit <= 0 || rule.Limit > 9007199254740991 || !slices.ContainsFunc(c.Users, func(u store.ImpactOption) bool { return u.ID == rule.User }) {
				return nil, errValidation("invalid escalation recipient or limit")
			}
		}
		svc.Query = strings.TrimSpace(svc.Query)
		svc.Customer = strings.TrimSpace(svc.Customer)
		svc.HasMetric = svc.Query != ""
		if !slices.Contains([]string{"", "per_second", "counter"}, svc.OrderUnit) || svc.OrderUnit != "" && !svc.HasMetric {
			return nil, errValidation("invalid order metric unit")
		}
		svc.RevenueGroup = strings.TrimSpace(svc.RevenueGroup)
		if len(svc.RevenueGroup) > 200 || strings.ContainsAny(svc.RevenueGroup, "\r\n") {
			return nil, errValidation("invalid revenue group name")
		}
		if (svc.RevenueGroup != "" || len(svc.DependsOn) > 0) && !e.AnalyticsSupported() {
			return nil, errValidation("business service dependencies unavailable")
		}
		if len(svc.Thresholds) > 0 {
			if !e.AnalyticsSupported() {
				return nil, errValidation("impact thresholds unavailable")
			}
			slices.Sort(svc.Thresholds)
			for i, v := range svc.Thresholds {
				if v <= 0 || v > 9007199254740991 || (i > 0 && svc.Thresholds[i-1] == v) {
					return nil, errValidation("thresholds must be distinct positive amounts")
				}
			}
		}
		if err := svc.Validate(); err != nil {
			return nil, errValidation(err.Error())
		}
		for _, r := range svc.Rules {
			if !slices.ContainsFunc(c.Sources, func(src store.ImpactOption) bool { return src.ID == r.Integration && src.Team == svc.Team }) {
				return nil, errForbiddenTeam("signal integration")
			}
		}
		if svc.ID == "" {
			action, svc.ID = AuditCreate, utils.MakeID("svc")
		} else if !slices.ContainsFunc(c.Services, func(old impact.Service) bool { return old.ID == svc.ID && old.Team == svc.Team }) {
			return nil, errForbiddenTeam("business service")
		}
		if svc.Policy != nil {
			if svc.Policy.BurnUser != "" || svc.Policy.BurnLimit != 0 {
				if !e.AnalyticsSupported() || svc.Policy.Target == 0 || svc.Policy.BurnLimit < 1 || svc.Policy.BurnLimit > 1000000 || !slices.ContainsFunc(c.Users, func(u store.ImpactOption) bool { return u.ID == svc.Policy.BurnUser }) {
					return nil, errValidation("invalid SLO warning settings")
				}
				owner, err := e.GetItem(ctx, "teams", svc.Team)
				if err != nil {
					return nil, err
				}
				if !slices.Contains(anyToStringSlice(owner["member_ids"]), svc.Policy.BurnUser) {
					return nil, errValidation("SLO recipient must belong to team")
				}
			}
			svc.Policy.Version = utils.MakeID("sla")
			for _, previous := range c.Services {
				if previous.ID != svc.ID || previous.Policy == nil || previous.Priority != svc.Priority {
					continue
				}
				copy := *svc.Policy
				copy.Version = previous.Policy.Version
				if reflect.DeepEqual(copy, *previous.Policy) {
					svc.Policy.Version = previous.Policy.Version
				}
			}
		}
		detail["config"] = svc
	}
	err = db.SaveImpact(ctx, svc, user, e.buildAuditEvent(ctx, action, entity, svc.ID, detail))
	if errors.Is(err, store.ErrImpactDependency) {
		return nil, errValidation(err.Error())
	}
	return map[string]any{"id": svc.ID}, err
}

func (e *Engine) BusinessImpact(ctx context.Context, start, end, team, group string) (map[string]any, error) {
	return e.BusinessImpactCurrency(ctx, start, end, team, group, "", "")
}

func (e *Engine) BusinessImpactCurrency(ctx context.Context, start, end, team, group, currency, customer string) (map[string]any, error) {
	if currency == "" {
		currency = "RUB"
	}
	if !impact.ValidCurrency(currency) {
		return nil, errValidation("unsupported currency")
	}
	db, c, err := e.impactAccess(ctx)
	if err != nil {
		return nil, err
	}
	if customer != "" && !e.AnalyticsSupported() {
		return nil, errValidation("customer reports unavailable")
	}
	now := time.Now().UTC()
	to := now
	if end != "" {
		to, err = time.Parse(time.RFC3339, end)
		if err != nil {
			return nil, errValidation("invalid to")
		}
		if to.After(now) {
			to = now
		}
	}
	from := to.Add(-30 * 24 * time.Hour)
	if start != "" {
		from, err = time.Parse(time.RFC3339, start)
	}
	if err != nil || !from.Before(to) || to.Sub(from) > 366*24*time.Hour {
		return nil, errValidation("invalid reporting interval (max 366 days)")
	}
	if team != "" && !slices.ContainsFunc(c.Teams, func(t store.ImpactOption) bool { return t.ID == team }) {
		return nil, errForbiddenTeam("business impact")
	}
	var ids []string
	for _, s := range c.Services {
		if team == "" || team == s.Team {
			ids = append(ids, s.ID)
		}
	}
	historyStart := from
	if e.AnalyticsSupported() {
		historyStart = from.Add(-to.Sub(from))
	}
	out, windows, err := db.ImpactHistory(ctx, ids, historyStart, to, group)
	if err != nil {
		return nil, err
	}
	// Use the original tariff, even after the service has changed currency.
	out = slices.DeleteFunc(out, func(o impact.Outage) bool { return o.Service.CurrencyCode() != currency })
	e.allocateImpact(out, to, windows)
	// Scope the displayed rows only after allocating each shared loss.
	out = slices.DeleteFunc(out, func(o impact.Outage) bool {
		return (customer != "" && o.Service.Customer != customer) || (!o.End.IsZero() && !o.End.After(historyStart)) || (group != "" && !slices.Contains(o.LinkedGroups, group) && !slices.ContainsFunc(o.Signals, func(s impact.Span) bool { return s.Group == group }))
	})
	if authz.FromContext(ctx).Role != authz.RoleAdmin {
		for i := range c.Services {
			c.Services[i].Query = ""
			if c.Services[i].Policy != nil {
				copy := *c.Services[i].Policy
				copy.BurnUser = ""
				c.Services[i].Policy = &copy
			}
			c.Services[i].Escalations = nil
		}
	}
	rows := []impact.Row{}
	var days []impact.Day
	var total int64
	result := map[string]any{"currency": currency, "catalog": c, "from": from, "to": to, "admin": authz.FromContext(ctx).Role == authz.RoleAdmin}
	e.compareImpact(result, out, windows, historyStart, from)
	var versions []impact.ServiceVersion
	if topology, ok := db.(store.TopologyStore); ok && e.AnalyticsSupported() && len(out) > 0 {
		first := from
		for _, o := range out {
			if o.Start.Before(first) {
				first = o.Start
			}
		}
		versions, err = topology.Topology(ctx, ids, first, to)
		if err != nil {
			return nil, err
		}
	}
	for _, o := range out {
		if !o.End.IsZero() && !o.End.After(from) {
			continue
		}
		row, parts := o.Calculate(from, to, windows)
		if e.AnalyticsSupported() && !o.Start.Before(from) && !o.End.IsZero() && !o.End.After(to) {
			row.OrderUnit = o.Service.OrderUnit
		}
		row.Objectives = o.ObjectiveClocks(to, windows)
		if len(versions) > 0 {
			row.PotentialPaths = impact.PotentialPaths(versions, o.Service.ID, o.Service.Team, customer, o.Start)
		}
		// Recognise a confirmed amount once, in the interval containing the
		// final instant of service interruption. Do not copy it to earlier CSVs.
		if o.End.IsZero() || o.End.After(to) {
			row.Review = nil
		}
		e.analyzeOutage(&row, o, windows, from, to)
		if row.Analysis != nil && row.Analysis.Next > 0 && row.CurrentRate > 0 {
			row.Forecast = (row.Analysis.Next - row.Analysis.Cumulative + row.CurrentRate - 1) / row.CurrentRate
		}
		total += row.Cost
		rows = append(rows, row)
		days = append(days, parts...)
	}
	result["rows"], result["total"] = rows, total
	result["objective_summary"] = impact.SummarizeClocks(rows, to)
	e.addImpactAnalytics(ctx, result, rows, days)
	return result, nil
}

// RecordCustomerResponse records a manually confirmed first outbound response.
// It does not notify the customer or alter the responder acknowledgement.
func (e *Engine) RecordCustomerResponse(ctx context.Context, p map[string]any) (map[string]any, error) {
	a := authz.FromContext(ctx)
	if !a.Finance && a.Role != authz.RoleManager && a.Role != authz.RoleAdmin {
		return nil, errForbidden("manager required")
	}
	db, c, err := e.impactAccess(ctx)
	if err != nil {
		return nil, err
	}
	responses, ok := db.(store.ResponseStore)
	if !ok {
		return nil, errForbidden("response storage unavailable")
	}
	id := utils.StrVal(p, "outage_id")
	at, err := time.Parse(time.RFC3339, utils.StrVal(p, "responded_at"))
	if err != nil || id == "" || at.After(time.Now()) {
		return nil, errValidation("invalid response time")
	}
	var teams []string
	for _, team := range c.Teams {
		teams = append(teams, team.ID)
	}
	saved, err := responses.RecordCustomerResponse(ctx, id, teams, at, e.buildAuditEvent(ctx, AuditUpdate, "customer_response", id, map[string]any{"responded_at": at}))
	if err != nil {
		return nil, err
	}
	if !saved {
		return nil, errNotFound("eligible outage required")
	}
	return map[string]any{"responded_at": at}, nil
}
