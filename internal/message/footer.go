package message

import (
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// OptOutLine is the fixed opt-out sentence every cold email ends with.
// Recipients rely on it, so it changes only through a docs PR to the PRD.
const OptOutLine = `If you'd rather not hear from me, reply with "stop" and I won't contact you again.`

// Footer is what code appends to every drafted cold-email body: the owner's
// name, business name and address, then OptOutLine. Lines whose value is
// empty are left out. It starts with two newlines so that, appended to a
// body that does not end in one, a blank line separates the two.
func Footer(p settings.OwnerProfile) string {
	var identity []string
	for _, line := range []string{p.Name, p.BusinessName, p.BusinessAddress} {
		if line != "" {
			identity = append(identity, line)
		}
	}
	footer := "\n\n"
	if len(identity) > 0 {
		footer += strings.Join(identity, "\n") + "\n\n"
	}
	return footer + OptOutLine
}
