package engine

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/nixys/nxs-anomaly/internal/utils"
)

var diagnosticName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func diagnosticURL(pattern string, labels map[string]string) (string, string) {
	u, err := url.Parse(pattern)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || strings.ContainsAny(pattern, "?#<>\\\"") || strings.IndexFunc(pattern, unicode.IsSpace) >= 0 || len(pattern) > 2048 {
		return "", "invalid HTTP(S) template"
	}
	path := u.EscapedPath()
	// EscapedPath quotes braces, so validate the literal pattern separately.
	if strings.ContainsAny(u.Host, "{}") || strings.Contains(strings.ToLower(pattern), "%7b") || strings.Contains(strings.ToLower(pattern), "%7d") || path == "" {
		return "", "invalid path"
	}
	for _, key := range []string{"project", "alertname"} {
		token := "{" + key + "}"
		if strings.Count(pattern, token) != 1 || strings.Count(u.Path, token) != 1 {
			return "", fmt.Sprintf("expected %s once in path", token)
		}
		value := "example"
		if labels != nil {
			value = labels[key]
			if !diagnosticName.MatchString(value) {
				return "", "invalid or missing " + key
			}
		}
		pattern = strings.Replace(pattern, token, value, 1)
	}
	v, err := url.Parse(pattern)
	if err != nil || v.Host != u.Host || v.Scheme != u.Scheme || strings.ContainsAny(pattern, "{}") || len(pattern) > 2048 {
		return "", "invalid expansion or URL exceeds 2048 bytes"
	}
	return pattern, ""
}

func serviceRunbook(service map[string]any, labels map[string]string) (string, string) {
	fallback := utils.StrVal(service, "runbook_url")
	if pattern := utils.StrVal(service, "runbook_url_template"); pattern != "" {
		if labels == nil {
			labels = map[string]string{}
		}
		link, reason := diagnosticURL(pattern, labels)
		if reason != "" {
			return fallback, reason
		}
		return link, ""
	}
	return fallback, ""
}
