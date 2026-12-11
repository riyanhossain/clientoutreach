package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/verify"
)

// verificationJSON is the lead's newest verdict (architecture-r9 §6.4).
// Sources come from the web: the screen shows them as text and links only
// an http or https address.
type verificationJSON struct {
	Verdict   string          `json:"verdict"`
	DecidedBy string          `json:"decided_by"`
	Reason    string          `json:"reason"`
	CheckedAt time.Time       `json:"checked_at"`
	Sources   []verify.Result `json:"sources"`
}

// contactJSON is campaign.Service.Contactable's answer: whether a first
// email may go to the lead and, when not, why, in a sentence.
type contactJSON struct {
	Contactable bool   `json:"contactable"`
	Reason      string `json:"reason"`
	Sentence    string `json:"sentence"`
}

// contactSentences are the owner's words for each reason Contactable gives.
var contactSentences = map[string]string{
	"do_not_contact":     "It is on the do-not-contact list.",
	"no_address":         "It has no email address.",
	"unattended_address": "Its only addresses are ones nobody reads, such as noreply@.",
	"no_mail_server":     "Its domain has no mail server.",
	"not_checked":        "Its domain has not been checked for a mail server yet.",
}

// addVerdict adds the lead's newest verdict, if it has one, and whether it
// may be contacted.
func addVerdict(ctx context.Context, svc app.Services, leadID int64, d *leadDetail) error {
	v, ok, err := svc.Verify.Latest(ctx, leadID)
	if err != nil {
		return err
	}
	if ok {
		d.Verification = &verificationJSON{Verdict: v.Verdict, DecidedBy: v.DecidedBy, Reason: v.Reason,
			CheckedAt: v.CheckedAt, Sources: v.Sources}
	}
	_, reason, err := svc.Campaigns.Contactable(ctx, leadID)
	if err != nil {
		return err
	}
	d.Contact = contactJSON{Contactable: reason == "", Reason: reason, Sentence: contactSentences[reason]}
	return nil
}

type verdictInput struct {
	Verdict string `json:"verdict"`
	Note    string `json:"note"`
}

// decideLead stores the owner's verdict on the lead (verify.Decide): "verified"
// is "It's real" and qualifies it, "reject" is "Skip it" and disqualifies it.
func (s *server) decideLead(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, ok := leadID(w, r)
	if !ok {
		return
	}
	var in verdictInput
	if err := readJSON(r, &in); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	if in.Verdict != verify.Verified && in.Verdict != verify.Reject {
		invalid(w, map[string]string{"verdict": `Choose "verified" or "reject".`})
		return
	}
	err := svc.Verify.Decide(r.Context(), id, in.Verdict, in.Note)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		noSuchLead(w)
	case err != nil:
		internalError(w, r, err)
	default:
		writeJSON(w, http.StatusOK, struct {
			Verdict string `json:"verdict"`
		}{in.Verdict})
	}
}
