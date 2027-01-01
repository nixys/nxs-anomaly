package engine

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/model"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

func TestRedmineReviewScope(t *testing.T) {
	e := newEngine()
	for _, a := range []authz.Actor{{Role: authz.RoleAdmin, TeamScoped: true}, {Role: authz.RoleEditor}} {
		ctx := authz.NewContext(t.Context(), a)
		if _, err := e.RedmineReviews(ctx, nil); !errors.Is(err, ErrForbidden) {
			t.Fatal(err)
		}
		if err := e.QueueRedmineReview(ctx, "nxs-x"); !errors.Is(err, ErrForbidden) {
			t.Fatal(err)
		}
	}
}

func TestRedminePostgresReview(t *testing.T) {
	dsn := os.Getenv("NXS_ANOMALY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires PostgreSQL")
	}
	t.Setenv("NXS_ANOMALY_DB_DSN", dsn)
	ctx := adminCtx()
	db, err := store.NewPostgreSQLStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	e := New(db)
	e.deliveryCfg = DeliveryConfig{HTTPClient: testClient()}
	i, err := e.CreateIntegration(ctx, map[string]any{"name": utils.MakeID("qa")})
	if err != nil {
		t.Fatal(err)
	}
	event, err := e.IngestAlert(ctx, utils.StrVal(i, "key"), map[string]any{"status": "firing", "title": "Review"})
	if err != nil {
		t.Fatal(err)
	}
	g := model.WrapAlertGroup(event["group"].(map[string]any))
	var gets atomic.Int32
	var marker string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Query().Get("description") != "~"+marker || r.Header.Get("X-Redmine-API-Key") != "worker-key" {
			t.Error("unexpected request")
			return
		}
		gets.Add(1)
		_, _ = fmt.Fprintf(w, `{"total_count":1,"issues":[{"id":91,"project":{"id":12},"description":"x\n%s\n"}]}`, marker)
	}))
	defer srv.Close()
	t.Setenv("NXS_REVIEW_TEST", "worker-key")
	p := map[string]any{"alert_group_id": g.ID(), "episode_id": g.EpisodeID(), "url": srv.URL, "tracker_type": "redmine", "token_env": "NXS_REVIEW_TEST", "project": "12"}
	marker = issueMarker(g.ID(), g.EpisodeID(), redmineDestination(p))
	p["marker"] = marker
	d := store.RedmineDispatch{Marker: marker, Group: g.ID(), Episode: g.EpisodeID(), Base: srv.URL, Project: "12"}
	if ok, err := e.redmine.ClaimRedmine(ctx, d); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := e.redmine.FinishRedmine(ctx, marker, "unknown", 0); err != nil {
		t.Fatal(err)
	}
	now := utils.ToISO(utils.UTCNow())
	n := model.NewNotification(g.ID(), g.IntegrationID(), "", "issue", srv.URL, "review", now, marker)
	n.ScheduleDelivery(p)
	n.ScheduleRetryOrFail(now, "Redmine unknown", 0, nil)
	if err := db.UpsertItem(ctx, "notifications", n.Raw()); err != nil {
		t.Fatal(err)
	}
	list, err := e.RedmineReviews(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := list["items"].([]store.RedmineReview)
	if len(rows) == 0 || rows[0].Marker != marker || rows[0].Delivery != "failed" {
		t.Fatal(rows)
	}
	if err := e.QueueRedmineReview(ctx, marker); err != nil {
		t.Fatal(err)
	}
	if err := e.QueueRedmineReview(ctx, marker); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, total, err := db.ListAuditEvents(ctx, map[string]any{"entity_id": marker, "action": "redmine.reconcile"}, 10, 0); err != nil || total != 1 {
		t.Fatal(total, err)
	}
	if _, err := e.ProcessNotificationRetries(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := e.redmine.ReadRedmine(ctx, marker)
	if err != nil || got.ID != 91 || got.Status != "created" || gets.Load() != 1 {
		t.Fatal(got, err, gets.Load())
	}
	if err := e.QueueRedmineReview(ctx, marker); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
}
