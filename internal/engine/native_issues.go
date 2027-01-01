package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/nixys/nxs-anomaly/internal/utils"
)

const trackerReview = "issue_review_required"

func nativeTracker(kind string) bool {
	switch kind {
	case "jira", "gitlab", "yandex_tracker", "youtrack":
		return true
	}
	return false
}

func nativeIssueKey(group, episode string, p map[string]any) string {
	destination := strings.Join([]string{
		utils.StrVal(p, "tracker_type"), utils.StrVal(p, "url"), utils.StrVal(p, "project"),
		utils.StrVal(p, "yandex_org_id"), utils.StrVal(p, "yandex_cloud_org_id"),
	}, "\x00")
	return issueMarker(group, episode, destination)
}

func validateNativeTracker(p map[string]any) error {
	raw := utils.StrVal(p, "url")
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "?#") {
		return errValidation("use the tracker's HTTPS base URL without credentials, query or fragment")
	}
	project := strings.TrimSpace(utils.StrVal(p, "project"))
	if project == "" || project == "." || project == ".." || utils.StrVal(p, "token_env") == "" || utils.StrVal(p, "token") != "" {
		return errValidation("tracker requires project and token_env, without an inline token")
	}
	has360 := utils.StrVal(p, "yandex_org_id") != ""
	hasCloud := utils.StrVal(p, "yandex_cloud_org_id") != ""
	if utils.StrVal(p, "tracker_type") == "yandex_tracker" && has360 == hasCloud {
		return errValidation("provide exactly one of yandex_org_id and yandex_cloud_org_id")
	}
	return nil
}

// Store only the issue reference, never a tracker response or request headers.
var trackerReference = regexp.MustCompile(`^[\pL\pN_-]{1,128}$`)

func createNativeIssue(ctx context.Context, client *http.Client, p map[string]any, token string) deliveryOutcome {
	if err := validateNativeTracker(p); err != nil || token == "" {
		return skipped(skipNotConfigured, "missing tracker configuration or credential")
	}
	kind := utils.StrVal(p, "tracker_type")
	project, subject, body := utils.StrVal(p, "project"), utils.StrVal(p, "subject"), utils.StrVal(p, "body")
	api := strings.TrimRight(utils.StrVal(p, "url"), "/")
	headers := http.Header{}
	data := map[string]any{"summary": subject, "description": body}
	switch kind {
	case "jira":
		api += "/rest/api/3/issue"
		paragraphs := []any{}
		for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
			para := map[string]any{"type": "paragraph"}
			if line != "" {
				para["content"] = []any{map[string]string{"type": "text", "text": line}}
			}
			paragraphs = append(paragraphs, para)
		}
		data = map[string]any{"fields": map[string]any{
			"project":     map[string]string{"key": project},
			"summary":     subject,
			"issuetype":   map[string]string{"name": strDefault(utils.StrVal(p, "jira_issue_type"), "Task")},
			"description": map[string]any{"type": "doc", "version": 1, "content": paragraphs},
		}}
	case "gitlab":
		api += "/api/v4/projects/" + url.PathEscape(project) + "/issues"
		headers.Set("PRIVATE-TOKEN", token)
		data = map[string]any{"title": subject, "description": body}
	case "yandex_tracker":
		api += "/v3/issues"
		headers.Set("Authorization", "OAuth "+token)
		if org := utils.StrVal(p, "yandex_org_id"); org != "" {
			headers.Set("X-Org-ID", org)
		} else {
			headers.Set("X-Cloud-Org-ID", utils.StrVal(p, "yandex_cloud_org_id"))
		}
		data["queue"] = project
		if group := utils.StrVal(p, "alert_group_id"); group != "" {
			data["unique"] = nativeIssueKey(group, utils.StrVal(p, "episode_id"), p)
		}
	case "youtrack":
		api += "/api/issues?fields=idReadable"
		headers.Set("Authorization", "Bearer "+token)
		data["project"] = map[string]string{"id": project}
	default:
		return skipped(skipNotConfigured, "unsupported tracker")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, api, bytes.NewBufferString(utils.JSONDumps(data)))
	if err != nil {
		return skipped(skipNotConfigured, "invalid tracker URL")
	}
	req.Header = headers
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if kind == "jira" {
		email, key, ok := strings.Cut(token, ":")
		if !ok || email == "" || key == "" {
			return skipped(skipNotConfigured, "Jira credential must contain email:api_token")
		}
		req.SetBasicAuth(email, key)
	}
	// A redirect must never forward the tracker credentials to another host.
	safe := *client
	safe.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := safe.Do(req)
	if err != nil {
		return failed(trackerReview, kind+" response lost, check tracker before retrying", 0, "")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusTooManyRequests {
		return httpOutcome(kind+"_issue", resp.StatusCode, "", "", resp.Header.Get("Retry-After"))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return failed(trackerReview, fmt.Sprintf("%s HTTP %d, check tracker before retrying", kind, resp.StatusCode), resp.StatusCode, "")
	}
	var result struct {
		Key        string
		IID        int64
		IDReadable string
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result) == nil {
		ref := result.Key
		switch kind {
		case "gitlab":
			ref = ""
			if result.IID > 0 {
				ref = strconv.FormatInt(result.IID, 10)
			}
		case "youtrack":
			ref = result.IDReadable
		}
		if trackerReference.MatchString(ref) {
			return delivered(kind+"_issue_created", resp.StatusCode, ref)
		}
	}
	return failed(trackerReview, kind+" issue ID missing, check tracker before retrying", resp.StatusCode, "")
}
