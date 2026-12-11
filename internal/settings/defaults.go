package settings

import "time"

// keySpec describes one settings key from architecture §7.
type keySpec struct {
	newValue    func() any // a pointer to a fresh value of the key's Go type
	defaultJSON string
}

// emailRamp is the shape of the email_ramp setting. The safety package reads
// it into its own struct, so the type stays unexported here.
type emailRamp struct{ StartPerDay, EndPerDay, Days int }

// lookupKey returns the spec for key, or false when key is not in §7.
func lookupKey(key string) (keySpec, bool) {
	switch key {
	case "paused":
		return keySpec{func() any { return new(bool) }, `false`}, true
	case "working_hours":
		return keySpec{func() any { return new(WorkingHours) },
			`{"Timezone":"Local","StartHour":9,"EndHour":17,"Weekdays":[1,2,3,4,5]}`}, true
	case "caps":
		return keySpec{func() any { return new([]Cap) },
			`[{"Channel":"email","Action":"first_contact","PerDay":20},` +
				`{"Channel":"email","Action":"follow_up","PerDay":40},` +
				`{"Channel":"email","Action":"reply","PerDay":40}]`}, true
	case "email_ramp":
		return keySpec{func() any { return new(emailRamp) }, `{"StartPerDay":5,"EndPerDay":20,"Days":21}`}, true
	case "ramp_started_at", "inbox_cursor_at":
		return keySpec{func() any { return new(time.Time) }, `null`}, true
	case "llm_models":
		return keySpec{func() any { return new(map[string]string) }, `{}`}, true
	case "llm_daily_budget_micros":
		return keySpec{func() any { return new(int64) }, `1000000`}, true
	case "follow_up_not_now_days":
		return keySpec{func() any { return new(int) }, `60`}, true
	case "owner_profile":
		return keySpec{func() any { return new(OwnerProfile) }, `{}`}, true
	case "bot_name":
		return keySpec{func() any { return new(string) }, `""`}, true
	case "bot_goal":
		return keySpec{func() any { return new(string) }, `"book_calls"`}, true
	case "fleet_suppression_cursor", "fleet_claim_cursor", "fleet_handle_cursor":
		return keySpec{func() any { return new(int64) }, `0`}, true
	case "llm_base_url":
		return keySpec{func() any { return new(string) }, `"https://openrouter.ai/api/v1"`}, true
	case "mailbox":
		return keySpec{func() any { return new(Mailbox) }, `{}`}, true
	case "mail_server":
		return keySpec{func() any { return new(MailServer) }, `{}`}, true
	case "bot_brief", "bot_start_hint":
		return keySpec{func() any { return new(string) }, `""`}, true
	case "publish_networks":
		return keySpec{func() any { return new([]string) }, `[]`}, true
	case "posts_per_week":
		return keySpec{func() any { return new(int) }, `3`}, true
	case "browser_cursors":
		return keySpec{func() any { return new(map[string]time.Time) }, `{}`}, true
	case "send_without_review":
		return keySpec{func() any { return new(bool) }, `false`}, true
	case "alert_email":
		return keySpec{func() any { return new(string) }, `""`}, true
	case "alerts_emailed_through":
		return keySpec{func() any { return new(int64) }, `0`}, true
	}
	return keySpec{}, false
}
