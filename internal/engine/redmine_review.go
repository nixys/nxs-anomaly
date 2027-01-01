package engine

import (
	"context"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/store"
)

type redmineReviewStore interface {
	RedmineReviews(context.Context, int, int) ([]store.RedmineReview, error)
	QueueRedmineReview(context.Context, string, store.AuditEvent) (bool, error)
}

func (e *Engine) reviewStore(ctx context.Context) (redmineReviewStore, error) {
	a := authz.FromContext(ctx)
	if !a.Can(authz.ActionAdmin) || a.TeamScoped {
		return nil, errForbidden("Redmine review requires an unscoped administrator")
	}
	s, ok := e.redmine.(redmineReviewStore)
	if !ok {
		return nil, errValidation("Redmine review requires PostgreSQL")
	}
	return s, nil
}

func (e *Engine) RedmineReviews(ctx context.Context, params map[string]any) (map[string]any, error) {
	s, err := e.reviewStore(ctx)
	if err != nil {
		return nil, err
	}
	limit := clampInt(intFromAny(params["limit"], 25), 1, 100)
	offset := max(0, intFromAny(params["offset"], 0))
	rows, err := s.RedmineReviews(ctx, limit+1, offset)
	if err != nil {
		return nil, err
	}
	return map[string]any{"items": rows[:min(len(rows), limit)], "more": len(rows) > limit}, nil
}

func (e *Engine) QueueRedmineReview(ctx context.Context, marker string) error {
	s, err := e.reviewStore(ctx)
	if err != nil {
		return err
	}
	queued, err := s.QueueRedmineReview(ctx, marker, e.buildAuditEvent(ctx, "redmine.reconcile", "redmine_dispatch", marker, nil))
	if err != nil {
		return err
	}
	if !queued {
		return &conflictError{"Redmine dispatch is no longer eligible for review"}
	}
	return nil
}
