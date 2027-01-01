package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/store"
)

type diagnosticsTestStore struct {
	*memStore
	failed bool
}

func (s diagnosticsTestStore) ReplicationSnapshot(context.Context) (store.ReplicationSnapshot, error) {
	return store.ReplicationSnapshot{Connected: 2}, nil
}

func (s diagnosticsTestStore) ChannelAttempts(context.Context) ([]store.ChannelAttempts, error) {
	if s.failed {
		return nil, errors.New("timeout")
	}
	return []store.ChannelAttempts{{Channel: "telegram", Failed: 2}}, nil
}

func TestReadinessDiagnosticsAdminOnly(t *testing.T) {
	e, st := readinessEngine(t)
	e.diagnostics = diagnosticsTestStore{st, false}
	e.deliveryCfg.Channels = buildChannelPolicy("call", "", false)
	for _, actor := range []authz.Actor{{Role: authz.RoleViewer}, {Role: authz.RoleAdmin, TeamScoped: true}} {
		out, err := e.ReadinessDiagnostics(authz.NewContext(t.Context(), actor))
		if err != nil || out["channel_diagnostics"] != nil || out["replication"] != nil {
			t.Fatalf("exposed diagnostics or unexpected error: %v", err)
		}
	}
	ctx := authz.NewContext(t.Context(), authz.Actor{Role: authz.RoleAdmin})
	out, err := e.ReadinessDiagnostics(ctx)
	if err != nil || out["attempts_available"] != true || out["replication"].(store.ReplicationSnapshot).Connected != 2 {
		t.Fatal(out, err)
	}
	want := map[string]string{"call": "blocked", "telegram": "configured", "slack": "per_target", "max": "missing"}
	for _, row := range out["channel_diagnostics"].([]channelDiagnostic) {
		if mode, ok := want[row.Channel]; ok && row.Transport != mode {
			t.Errorf("%+v transport want %s", row, mode)
		}
		if row.Channel == "telegram" && row.Failed != 2 {
			t.Fatal(row)
		}
		delete(want, row.Channel)
	}
	if len(want) != 0 {
		t.Fatal(want)
	}
	e.diagnostics = diagnosticsTestStore{st, true}
	out, err = e.ReadinessDiagnostics(ctx)
	if err != nil || out["attempts_available"] != false || out["replication"] == nil || out["channel_diagnostics"] == nil {
		t.Fatal(out, err)
	}
}

func TestReadinessResolvesContactsAndRejectsBlockedChannels(t *testing.T) {
	e, st := readinessEngine(t)
	e.deliveryCfg.Channels = buildChannelPolicy("telegram", "", false)
	if mustReadiness(t, e)["ready"] != false {
		t.Fatal("blocked channel passed")
	}
	e.deliveryCfg.MaxToken = "configured"
	u := map[string]any{"id": "usr1", "max_id": "123", "notification_targets": []any{map[string]any{"type": "max"}}}
	st.seed("users", u)
	if mustReadiness(t, e)["ready"] != true || len(contactChannels(u, e.deliveryCfg)) != 1 {
		t.Fatal("linked MAX user unreachable")
	}
	u["notification_targets"] = []any{map[string]any{"type": "log", "target": "local"}}
	st.seed("users", u)
	if mustReadiness(t, e)["ready"] != false {
		t.Fatal("log reached a person")
	}
}
