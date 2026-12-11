package e2e

import (
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/leads"
)

func TestStopRequestSuppressesAndBlocksFutureContact(t *testing.T) {
	t.Parallel()
	h := newHarness(t, brightSmile)
	h.findAndDraft(5)
	h.approveAll()
	sent := h.runUntilSent(1)

	h.mail.Deliver(replyTo(h, sent[0], brightSmile, "Please remove me from your list."))
	h.advance(tick)

	lead := h.leadAt(brightSmile.host)
	if lead.Stage != leads.StageDoNotContact {
		t.Errorf("lead stage after the stop request = %s, want do_not_contact", lead.Stage)
	}
	if got := h.suppressions(); !slices.Equal(got, []string{
		"domain " + brightSmile.host, "email " + brightSmile.address(), "lead",
	}) {
		t.Errorf("suppressions = %v, want the domain, the address and the lead", got)
	}

	// The same practice turns up again in the map data under its www. name.
	h.places.add(business{id: 102, name: "Bright Smile Dental Annex", host: "www." + brightSmile.host, area: springfieldArea})
	h.advance(24 * time.Hour) // campaign.source runs daily
	if !slices.Contains(h.actionTypes(lead.ID), actionlog.LeadMerged) {
		t.Fatalf("the second listing was not merged into the stopped lead: %v", h.actionTypes(lead.ID))
	}
	h.advanceDays(14)

	if n := h.sentCount(); n != 1 {
		t.Errorf("the SMTP server received %d messages, want only the first step 1", n)
	}
	var enrollments int
	h.check(h.db().QueryRowContext(h.ctx, `SELECT COUNT(*) FROM enrollments`).Scan(&enrollments), "counting enrolments")
	if enrollments != 1 {
		t.Errorf("%d enrolments, want only the stopped one", enrollments)
	}
	if stage := h.leadAt(brightSmile.host).Stage; stage != leads.StageDoNotContact {
		t.Errorf("lead stage after the merge = %s, want do_not_contact", stage)
	}
}

// suppressions lists the do-not-contact entries as "kind value", with a
// lead entry as just "lead".
func (h *harness) suppressions() []string {
	h.t.Helper()
	rows, err := h.db().QueryContext(h.ctx, `SELECT kind, value FROM suppressions ORDER BY kind, value`)
	h.check(err, "listing suppressions")
	defer rows.Close()
	var out []string
	for rows.Next() {
		var kind, value string
		h.check(rows.Scan(&kind, &value), "reading a suppression")
		if kind == "lead" {
			out = append(out, kind)
			continue
		}
		out = append(out, kind+" "+value)
	}
	h.check(rows.Err(), "listing suppressions")
	return out
}
