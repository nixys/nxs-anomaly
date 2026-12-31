package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/nixys/nxs-anomaly/internal/model"
	"github.com/nixys/nxs-anomaly/internal/store"
)

type smsLedger interface {
	ReserveSMS(context.Context, string, store.SMSLimits) (store.SMSDispatch, error)
	RecordSMS(context.Context, string, store.SMSDispatch, float64) error
}
type smsAnswer struct {
	Code int     `json:"status_code"`
	ID   string  `json:"sms_id"`
	Cost float64 `json:"cost"`
}

var smsPhone = regexp.MustCompile("^7[0-9]{10}$")

func smsRequest(ctx context.Context, c *http.Client, token, to, id, msg string) (smsAnswer, error) {
	form := url.Values{"api_id": {token}, "json": {"1"}}
	path := "send"
	key := to
	if id != "" {
		path = "status"
		form.Set("sms_id", id)
		key = id
	} else {
		form.Set("to", to)
		form.Set("msg", msg)
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "https://sms.ru/sms/"+path, strings.NewReader(form.Encode()))
	if err != nil {
		return smsAnswer{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := *c
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return smsAnswer{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	var v struct {
		Code int `json:"status_code"`
		SMS  map[string]smsAnswer
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&v) != nil || v.Code == 0 {
		return smsAnswer{}, errors.New("invalid SMS.RU response")
	}
	if v.Code != 100 {
		return smsAnswer{Code: v.Code}, nil
	}
	a, ok := v.SMS[key]
	if !ok || a.Code == 0 {
		return smsAnswer{}, errors.New("missing SMS.RU receipt")
	}
	return a, nil
}
func (e *Engine) deliverSMS(ctx context.Context, n model.Notification) deliveryOutcome {
	phone := strings.TrimPrefix(n.Target(), "+")
	if !smsPhone.MatchString(phone) {
		return skipped(skipBlockedDestination, "SMS requires +7 and ten digits")
	}
	primary := os.Getenv("NXS_ANOMALY_SMS_RU_KEY")
	backup, limits, valid := smsLimits()
	ledger := e.sms
	if ledger == nil || primary == "" || !valid {
		return skipped(skipNotConfigured, "SMS configuration missing or invalid")
	}
	if out, blocked := e.deliveryCfg.Channels.checkOutboundPolicy("webhook", "https://sms.ru/sms/send"); blocked {
		return out
	}
	r, err := ledger.ReserveSMS(ctx, n.ID(), limits)
	if err != nil {
		return failed("sms_ru", "SMS ledger unavailable", 0, "")
	}
	if r.Status == "limit" {
		return skipped(skipBlockedDestination, "SMS monthly limit reached")
	}
	if r.Status == "delivered" {
		return delivered("sms_ru", 200, "")
	}
	if r.Status != "new" && r.Status != "accepted" {
		return failed("sms_ru", "previous SMS rejected or unconfirmed, check ledger", 0, "")
	}
	query := r.Status == "accepted"
	if query && time.Since(r.Created) > 24*time.Hour {
		r.Status = "expired"
		if err = ledger.RecordSMS(ctx, n.ID(), r, 0); err != nil {
			return failed("sms_ru", "receipt persistence failed", 0, "")
		}
		return failed("sms_ru", "receipt expired", 0, "")
	}
	token := primary
	if r.Route == 1 {
		token = backup
	}
	if token == "" {
		return failed("sms_ru", "receipt account unavailable", 0, "")
	}
	send := func() (smsAnswer, error) {
		return smsRequest(ctx, e.deliveryCfg.clientFor("webhook"), token, phone, r.Receipt, "nxs-anomaly: check alert "+n.AlertGroupID())
	}
	a, err := send()
	// Fail over only on explicit authentication or balance rejection.
	if err == nil && !query && (a.Code == 200 || a.Code == 201) && backup != "" && backup != primary {
		r.Route = 1
		token = backup
		a, err = send()
	}
	if query && (err != nil || a.Code >= 200) {
		return deliveryOutcome{DeferredUntil: time.Now().Add(time.Minute)}
	}
	switch {
	case err != nil || (!query && a.Code == 100 && a.ID == ""):
		r.Status = "unknown"
	case !query && a.Code == 100:
		r.Status = "accepted"
		r.Receipt = a.ID
	case query && a.Code == 103:
		r.Status = "delivered"
	case query && (a.Code == 100 || a.Code == 101 || a.Code == 102):
		return deliveryOutcome{DeferredUntil: time.Now().Add(20 * time.Second)}
	default:
		r.Status = "rejected"
	}
	if err = ledger.RecordSMS(ctx, n.ID(), r, a.Cost); err != nil {
		return failed("sms_ru", "receipt persistence failed", 0, "")
	}
	if r.Status == "accepted" {
		return deliveryOutcome{DeferredUntil: time.Now().Add(20 * time.Second)}
	}
	if r.Status == "delivered" {
		return delivered("sms_ru", 200, "")
	}
	return failed("sms_ru", "SMS "+r.Status, 0, "")
}
