package safety

import "github.com/riyanhossain/clientoutreach/internal/actionlog"

// actionOwnerAlert is the email that tells the owner which alerts wait for
// them (architecture-r9 §9.4). Like a preflight test it goes only to an
// address that is no lead's and not on the do-not-contact list, outside the
// caps, ramps, gap, working hours and country rule, with no ledger row.
// Unlike one it needs a Ready mailbox, and the agent sends at most one an
// hour, from whichever mailbox.
const actionOwnerAlert = "owner_alert"

// ownerOnly reports whether action goes only to the owner: a preflight test
// or an owner alert. Neither reaches a lead, so neither has a message or a
// ledger row, and Begin returns its action's id negated.
func ownerOnly(action string) bool {
	return action == actionPreflightTest || action == actionOwnerAlert
}

// ownerType is the action type Begin records for owner-only action, and
// ownerAction the action a recorded type was for.
func ownerType(action string) string {
	if action == actionOwnerAlert {
		return actionlog.AlertEmailed
	}
	return actionlog.PreflightTestSent
}

func ownerAction(typ string) string {
	if typ == actionlog.AlertEmailed {
		return actionOwnerAlert
	}
	return actionPreflightTest
}
