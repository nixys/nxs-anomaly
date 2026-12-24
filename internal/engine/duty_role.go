package engine

import (
	"regexp"
	"time"

	"github.com/nixys/nxs-anomaly/internal/utils"
)

var dutyRoleName = regexp.MustCompile("^[a-z][a-z0-9_-]{0,47}$")

// A duty is an operational assignment, independent of application permissions.
func dutyRole(schedule map[string]any) string {
	return strDefault(utils.StrVal(schedule, "duty_role"), "primary")
}

func setDutyRole(dst, input map[string]any, fallback string) error {
	v, present := input["duty_role"]
	if !present {
		return nil
	}
	role, ok := v.(string)
	if !ok || (role != "" && !dutyRoleName.MatchString(role)) {
		return errValidation("invalid duty_role: use lowercase letters, digits, _ or -, starting with a letter (max 48)")
	}
	dst["duty_role"] = strDefault(role, fallback)
	return nil
}

func matchesDuty(step, schedule map[string]any) bool {
	role := utils.StrVal(step, "duty_role")
	return role == "" || role == dutyRole(schedule)
}

func dutyRecipients(step, schedule map[string]any, at time.Time) []string {
	if !matchesDuty(step, schedule) {
		return nil
	}
	return getScheduleUserIDsAt(schedule, at)
}
