package engine

import (
	"context"
	"sort"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/store"
)

type diagnosticsStore interface {
	ReplicationSnapshot(context.Context) (store.ReplicationSnapshot, error)
	ChannelAttempts(context.Context) ([]store.ChannelAttempts, error)
}

type channelDiagnostic struct {
	store.ChannelAttempts
	Transport string `json:"transport"`
	Reason    string `json:"reason,omitempty"`
}

// ReadinessDiagnostics augments the full admin view only. Keep the aggregate
// query out of setup, activation and acknowledgement requests.
func (e *Engine) ReadinessDiagnostics(ctx context.Context) (map[string]any, error) {
	out, err := e.Readiness(ctx)
	actor := authz.FromContext(ctx)
	if err != nil || actor.Role != authz.RoleAdmin || actor.TeamScoped {
		return out, err
	}

	db := e.diagnostics
	ok := db != nil
	var attempts []store.ChannelAttempts
	if ok {
		haCtx, cancel := context.WithTimeout(ctx, time.Second)
		snapshot, haErr := db.ReplicationSnapshot(haCtx)
		cancel()
		if haErr == nil {
			out["replication"] = snapshot
		}
		statsCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		attempts, err = db.ChannelAttempts(statsCtx)
		cancel()
	}
	out["attempts_available"] = ok && err == nil
	out["channel_diagnostics"] = channelDiagnostics(e.deliveryCfg, attempts)
	return out, nil
}

func channelDiagnostics(cfg DeliveryConfig, attempts []store.ChannelAttempts) []channelDiagnostic {
	channels := map[string]store.ChannelAttempts{}
	for c := range supportedNotificationTargets {
		channels[c] = store.ChannelAttempts{Channel: c}
	}
	for _, c := range []string{"mobile", "issue", "zabbix", "chatops"} {
		channels[c] = store.ChannelAttempts{Channel: c}
	}
	for _, a := range attempts {
		channels[a.Channel] = a
	}
	delete(channels, "log")
	rows := make([]channelDiagnostic, 0, len(channels))
	for channel, a := range channels {
		d := channelDiagnostic{ChannelAttempts: a, Transport: "configured"}
		switch {
		case cfg.Channels.ChannelBlocked(channel):
			d.Transport = "blocked"
		case cfg.proxies.errs[channel] != nil:
			d.Transport = "invalid_proxy"
		case channelTransportGap(channel, cfg) != "":
			d.Transport = "missing"
			d.Reason = channelTransportGap(channel, cfg)
		case channelsWithOperatorSuppliedURL[channel] || channel == "issue" || channel == "zabbix" || channel == "chatops":
			d.Transport = "per_target"
		}
		rows = append(rows, d)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Channel < rows[j].Channel })
	return rows
}
