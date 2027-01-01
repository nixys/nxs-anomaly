package engine

import (
	"context"
	"github.com/nixys/nxs-anomaly/internal/utils"
	"sort"
	"time"
)

type mobileStreams interface {
	MobileStreams(context.Context) (map[string]time.Time, error)
}

// Validate the configured override before resolving it. MAX accepts only a
// linked account and rejects the resolved ID if passed as an override.
func contactGap(user map[string]any, channel, target string, cfg DeliveryConfig) string {
	if channel == "log" || !supportedNotificationTargets[channel] {
		return "not a paging channel"
	}
	if cfg.Channels.validateTarget(channel, target) != nil {
		return "target or channel refused by policy"
	}
	if gap := channelTransportGap(channel, cfg); gap != "" {
		return gap
	}
	if address, ok := resolveChannelTarget(user, channel, target); !ok || address == "" {
		return "missing address"
	}
	return ""
}

func contactChannels(user map[string]any, cfg DeliveryConfig) []string {
	channels := map[string]bool{}
	add := func(channel, target string) {
		if contactGap(user, channel, target, cfg) != "" {
			return
		}
		channels[channel] = true
	}
	for _, raw := range anyList(user["notification_targets"]) {
		if m, ok := raw.(map[string]any); ok {
			add(utils.StrVal(m, "type"), utils.StrVal(m, "target"))
		}
	}
	if policies, ok := user["notification_policies"].(map[string]any); ok {
		for _, policy := range policies {
			for _, raw := range anyList(policy) {
				if m, ok := raw.(map[string]any); ok {
					add(utils.StrVal(m, "channel"), utils.StrVal(m, "target"))
				}
			}
		}
	}
	out := []string{}
	for k := range channels {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (e *Engine) contactReadiness(ctx context.Context, now time.Time) ([]map[string]any, error) {
	schedules, err := e.refCollection(ctx, "schedules")
	if err != nil {
		return nil, err
	}
	users, err := e.refCollection(ctx, "users")
	if err != nil {
		return nil, err
	}
	var streams map[string]time.Time
	if e.streams != nil {
		streams, err = e.streams.MobileStreams(ctx)
		if err != nil {
			return nil, err
		}
	}
	ids := map[string]bool{}
	for _, s := range schedules {
		if utils.BoolVal(s, "enabled", true) {
			for _, id := range ScheduleOnCallAt(s, now) {
				ids[id] = true
			}
		}
	}
	out := []map[string]any{}
	for id := range ids {
		u := users[id]
		channels := contactChannels(u, e.deliveryCfg)
		_, recent := streams[id]
		out = append(out, map[string]any{"user_id": id, "name": strDefault(utils.StrVal(u, "name"), id), "channels": channels, "recent_stream": recent})
	}
	sort.Slice(out, func(i, j int) bool { return utils.StrVal(out[i], "user_id") < utils.StrVal(out[j], "user_id") })
	return out, nil
}
