package inbox

import (
	"context"

	"github.com/riyanhossain/clientoutreach/internal/safety"
)

// StopContact does for lead leadID, at the owner's word, what a stop reply
// does: it stops the lead's sequences, cancelling their planned messages,
// and puts the lead, each of its email addresses and handles and, for a
// business with its own domain, that domain on the do-not-contact list for
// good. Like an opt-out, nothing undoes it.
func (s *Service) StopContact(ctx context.Context, leadID int64) error {
	lead, err := s.leads.Get(ctx, leadID)
	if err != nil {
		return err
	}
	if err := s.campaigns.StopForLead(ctx, leadID, "owner_stopped"); err != nil {
		return err
	}
	ids, err := s.leads.Identities(ctx, leadID)
	if err != nil {
		return err
	}
	var from []safety.Suppression
	for _, id := range ids {
		if id.Kind == "email" || id.Kind == "handle" {
			from = append(from, safety.Suppression{Kind: id.Kind, Value: id.Value})
		}
	}
	return s.suppressLead(ctx, lead, from, 0, "owner_stop")
}
