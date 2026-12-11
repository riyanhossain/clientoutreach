package leads

import "strings"

// IsUnattended reports whether address goes to no one who could become a
// client: a machine, a desk that never buys, or a template placeholder. It
// compares the whole local part, in lower case and without a "+tag", with a
// fixed list, so "jobson@" is not "jobs@". The addresses small businesses
// publish ("info@", "sales@", "support@", ...) are deliberately not on it.
// The list is a guardrail, not a setting.
func IsUnattended(address string) bool {
	local, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(address)), "@")
	local, _, _ = strings.Cut(local, "+")
	switch local {
	case
		// Machines.
		"noreply", "no-reply", "no_reply", "no.reply", "donotreply", "do-not-reply", "do_not_reply",
		"do.not.reply", "mailer-daemon", "postmaster", "hostmaster", "abuse", "bounce", "bounces",
		"unsubscribe", "root",
		// Desks that never buy.
		"privacy", "dpo", "gdpr", "legal", "compliance", "security", "jobs", "careers", "recruiting", "hr",
		"press", "billing", "invoices", "accounting", "webmaster",
		// Placeholders nobody could mistake for a person.
		"yourname", "youremail", "your.email", "username", "firstname.lastname", "john.doe", "jane.doe":
		return true
	}
	return false
}
