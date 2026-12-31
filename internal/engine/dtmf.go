package engine

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/nixys/nxs-anomaly/internal/model"
)

// Only the AMI channel and trusted dialplan receive this short-lived capability.
func callSignature(data string) string {
	secret := os.Getenv("NXS_ANOMALY_DTMF_SECRET")
	if len(secret) < 32 {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(data))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
func callTicket(n model.Notification, now time.Time) string {
	if n.Channel() != "call" || n.UserID() == "" || n.EpisodeID() == "" || n.AlertGroupID() == "" {
		return ""
	}
	data := fmt.Sprintf("%s.%d.%d", n.ID(), n.RetryCount(), now.Add(90*time.Second).Unix())
	sig := callSignature(data)
	if sig == "" {
		return ""
	}
	return data + "." + sig
}
func (e *Engine) CallRecipient(ctx context.Context, ticket string) (model.Notification, bool) {
	var zero model.Notification
	parts := strings.Split(ticket, ".")
	if len(parts) != 4 || parts[3] == "" || !hmac.Equal([]byte(parts[3]), []byte(callSignature(strings.Join(parts[:3], ".")))) {
		return zero, false
	}
	expires, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || time.Now().Unix() >= expires {
		return zero, false
	}
	raw, err := e.store.GetItem(ctx, "notifications", parts[0])
	if err != nil || raw == nil {
		return zero, false
	}
	n := model.WrapNotification(raw)
	return n, n.Channel() == "call" && n.UserID() != "" && n.EpisodeID() != "" && strconv.Itoa(n.RetryCount()) == parts[1] && (n.Status() == "delivered" || n.Status() == "delivering")
}

func ticketCurrent(ticket string) bool {
	parts := strings.Split(ticket, ".")
	if len(parts) != 4 {
		return false
	}
	expires, err := strconv.ParseInt(parts[2], 10, 64)
	return err == nil && time.Now().Unix() < expires
}
