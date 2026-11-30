package safety

import (
	"errors"
	"fmt"
	"slices"

	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// actionPost hands a post target to its social network (architecture-fleet
// §15.5). A post is a broadcast that reaches no person, so it has no lead and
// no message: of Authorize's checks only the pause, the network's state, its
// post cap and working hours apply, it never asks the fleet, and its one
// ledger row is keyed by its post target.
const actionPost = "post"

// checkPost refuses a malformed post: one not on a social network, naming no
// post target, or naming a lead, message or mailbox. Only a post may name a
// post target. Any other Send passes.
func checkPost(s Send) error {
	if s.Action != actionPost && s.PostTargetID == 0 {
		return nil
	}
	if s.Action != actionPost || s.PostTargetID == 0 || !slices.Contains(settings.SocialNetworks(), s.Channel) ||
		s.LeadID != 0 || s.MessageID != 0 || s.MailboxID != 0 {
		return errors.New("a post must name a post target on a social network and no lead, message or mailbox, " +
			"and only a post may name a post target")
	}
	return nil
}

// subject names the send of action with messageID, or for a post with
// postTargetID, in errors.
func subject(action string, messageID, postTargetID int64) string {
	if action == actionPost {
		return fmt.Sprintf("post target %d", postTargetID)
	}
	return fmt.Sprintf("message %d", messageID)
}

// detail is the Detail of the send.* actions for that send.
func detail(action string, messageID, postTargetID int64) map[string]any {
	if action == actionPost {
		return map[string]any{"post_target_id": postTargetID, "action": action}
	}
	return map[string]any{"message_id": messageID, "action": action}
}
