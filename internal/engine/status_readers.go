package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net/mail"
	"strings"
	"time"

	"github.com/nixys/nxs-anomaly/internal/store"
)

func statusDigest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func statusAddress(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	addr, err := mail.ParseAddress(raw)
	if err != nil || addr.Address != raw || len(raw) > 254 || strings.ContainsAny(raw, "\r\n") {
		return ""
	}
	return raw
}

func readerList(raw any) ([]string, error) {
	values, ok := raw.([]any)
	if !ok || len(values) > 200 {
		return nil, errValidation("expected up to 200 reader addresses")
	}
	result := make([]string, 0, len(values))
	for _, v := range values {
		text, _ := v.(string)
		email := statusAddress(text)
		if email == "" {
			return nil, errValidation("invalid reader address")
		}
		result = append(result, email)
	}
	return result, nil
}

func (e *Engine) ReadStatus(ctx context.Context, id, component, token string) ([]store.Operation, store.StatusReader, error) {
	if e.ops == nil || len(id) != 48 || len(component) > 128 {
		return nil, store.StatusReader{}, errNotFound("page unavailable")
	}
	return e.ops.StatusFeed(ctx, id, component, statusDigest(token))
}

func (e *Engine) StatusAction(ctx context.Context, page, action, email, code, component, token string) (string, error) {
	if e.ops == nil || len(page) != 48 || len(component) > 128 {
		return "", errValidation("invalid page")
	}
	email = statusAddress(email)
	switch action {
	case "request":
		if email == "" || e.deliveryCfg.SMTP.Host == "" {
			return "", errValidation("email unavailable")
		}
		otp := hex.EncodeToString(randomPageKey())[:16]
		ok, err := e.ops.RequestCode(ctx, page, email, statusDigest(otp))
		if err != nil {
			return "", err
		}
		if ok {
			if result, _, _ := sendEmail(ctx, email, "Status Page", "Код входа / Sign-in code (10 min): "+otp, e.deliveryCfg.SMTP); result != "delivered" {
				slog.Warn("status login mail failed")
			}
		}
		return "", nil
	case "verify":
		session := hex.EncodeToString(randomPageKey())
		ok, err := e.ops.VerifyCode(ctx, page, email, statusDigest(strings.TrimSpace(code)), statusDigest(session))
		if err != nil {
			return "", err
		}
		if ok {
			return session, nil
		}
	case "subscribe", "unsubscribe", "logout":
		ok, err := e.ops.ChangeSubscription(ctx, page, statusDigest(token), action, strings.TrimSpace(component))
		if err != nil {
			return "", err
		}
		if ok {
			return "", nil
		}
	}
	return "", errValidation("invalid code or session")
}

// RunStatusMail uses a separate worker so SMTP retries cannot delay paging.
func (e *Engine) RunStatusMail(ctx context.Context) {
	if e.ops == nil || e.deliveryCfg.SMTP.Host == "" {
		return
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for i := 0; i < 25; i++ {
				m, err := e.ops.NextStatusMail(ctx)
				if err != nil {
					slog.Error("status queue read failed")
					break
				}
				if m.Page == "" {
					break
				}
				result, _, _ := sendEmail(ctx, m.Email, "Status Page", m.Body, e.deliveryCfg.SMTP)
				if result != "delivered" {
					slog.Warn("status mail failed", "attempt", m.Attempt, "post", m.Post)
				}
				if err = e.ops.FinishStatusMail(ctx, m, result == "delivered"); err != nil {
					slog.Error("status mail completion failed")
					break
				}
			}
		}
	}
}
