package e2e

import (
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/verify"
)

// The leads of steps 2 to 4: the owner imports the first five and types in
// the rest. Each one's site names it unless it has none.
var (
	good        = lead("Good Dental", "good.example.net")
	noReply     = lead("Noreply Dental", "noreply.example.net")
	placeholder = lead("Placeholder Dental", "placeholder.example.net")
	lapsed      = lead("Lapsed Dental", lapsedDomain)
	slow        = lead("Slow Dental", slowDomain)
	checked     = lead("Checked Dental", "checked.example.net")
	closed      = lead("Closed Dental", "closed.example.net")
	noSite      = lead("Nosite Dental", "nosite.example.net")
	fourth      = lead("Fourth Dental", "fourth.example.net")
)

// reviews is what the web says about checked.
var reviews = verify.Result{Title: "Checked Dental, Springfield: reviews",
	URL: "https://reviews.example.org/checked-dental", Snippet: "Open Monday to Friday, 8 am to 5 pm."}

// The R9 exit check (architecture-r9 §15): through the JSON API only, the
// first real send is safe. The harness's own part is the outside world: it
// moves the fake clock, runs the agents' queues, delivers mail to the fake
// mail server and, in step 7, restarts the service.
func TestFirstSendIsSolid(t *testing.T) {
	t.Parallel()
	r := newR9(t)
	r.step("1 the company domain is refused and the outreach domain passes its preflight", r.companyDomainStep)
	r.step("2 only an attended address at a domain that receives mail is contactable", r.importStep)
	r.step("3 only verified leads are drafted", r.verifyStep)
	r.step("4 search is evidence and optional", r.searchStep)
	r.step("5 nothing sends without approval", r.approvalStep)
	r.step("6 the ceiling of 20 holds with replies", r.ceilingStep)
	r.step("7 a job left running runs again after a restart and sends nothing twice", r.restartStep)
	r.step("8 an unsubscribe and an auto-reply asking to stop are stops", r.stopStep)
}

func (r *r9) companyDomainStep(t *testing.T) {
	setup := map[string]string{"code": r.code, "email": ownerEmail, "password": ownerPassword}
	r.owner.mustSignIn("/api/auth/setup", setup, http.StatusCreated)
	r.owner.mustSignIn("/api/auth/sign-in", map[string]string{"email": ownerEmail, "password": ownerPassword},
		http.StatusNoContent)
	r.createAgent(agentName(1))

	company := "info@" + companyDomain
	r.mail.AddMailbox(company, company, "emailtest-company")
	rec := r.call(http.MethodPost, "/connections/mailboxes", r.mailbox(company, "emailtest-company"))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "company's domain") {
		t.Fatalf("adding a mailbox at the company domain answered %d, want 422:\n%s", rec.Code, rec.Body)
	}
	var conns struct {
		CompanyDomain string `json:"company_domain"`
		Mailboxes     []any  `json:"mailboxes"`
	}
	r.getOK("/connections", &conns)
	if conns.CompanyDomain != companyDomain || len(conns.Mailboxes) != 0 {
		t.Fatalf("Connections shows %q and %d mailboxes, want %s and none", conns.CompanyDomain,
			len(conns.Mailboxes), companyDomain)
	}

	r.addMailboxes(poolAddresses...)
	r.getOK("/connections", &conns)
	if len(conns.Mailboxes) != len(poolAddresses) {
		t.Fatalf("Connections shows %d mailboxes, want the %d on the outreach domain", len(conns.Mailboxes),
			len(poolAddresses))
	}
}

func (r *r9) importStep(t *testing.T) {
	for _, b := range []business{good, noReply, placeholder, lapsed, slow} {
		r.sites.add(b, "Family dentistry in Springfield.")
	}
	r.createCampaign(importedCampaign())
	noReplyRow := strings.Replace(noReply.row(true), "hello@", "noreply@", 1)
	placeholderRow := strings.Replace(placeholder.row(true), "hello@", "yourname@", 1)
	a := r.importCSV(strings.Join([]string{good.row(true), noReplyRow, placeholderRow, lapsed.row(true),
		slow.row(true)}, "\n") + "\n")
	if a.Created != 5 || len(a.Errors) != 2 || a.Errors[0].Line != 3 || a.Errors[1].Line != 4 {
		t.Fatalf("the import answered %+v, want 5 leads and lines 3 and 4 imported without their address", a)
	}
	// Checked, scored and verified on the first pass; enrolled, after its
	// domain's lookup, at the next hourly campaign.enroll.
	r.runAll()
	r.pass(time.Hour)

	for b, want := range map[business]string{good: "", noReply: "no_address", placeholder: "no_address",
		lapsed: "no_mail_server", slow: "not_checked"} {
		if c := r.leadOf(b).Contact; c.Contactable != (want == "") || c.Reason != want {
			t.Errorf("%s's contact answer = %+v, want reason %q", b.name, c, want)
		}
	}
	r.requireDrafted(good)

	r.dns.answers.Store(true)
	r.pass(time.Hour)
	if c := r.leadOf(slow).Contact; !c.Contactable {
		t.Errorf("%s's contact answer once its DNS answers = %+v, want contactable", slow.name, c)
	}
	r.requireDrafted(good, slow)
}

func (r *r9) verifyStep(t *testing.T) {
	r.sites.add(checked, "Family dentistry in Springfield.")
	r.sites.add(closed, "Closed Dental has permanently closed. Thank you for twenty years.")
	r.search.set(checked.name+" Springfield", reviews)
	r.addLead(checked, true)
	r.addLead(closed, true)
	r.addLead(noSite, false)
	r.runAll()
	r.pass(time.Hour)

	if v := r.leadOf(checked); v.Lead.Stage != "qualified" || v.Verification == nil ||
		v.Verification.Verdict != verify.Verified {
		t.Errorf("%s = %+v, %+v; want qualified and verified", checked.name, v.Lead, v.Verification)
	}
	if v := r.leadOf(closed); v.Lead.Stage != "disqualified" || v.Verification == nil ||
		v.Verification.Verdict != verify.Reject || !strings.Contains(v.Verification.Reason, "closed") {
		t.Errorf("%s = %+v, %+v; want disqualified, rejected as closed", closed.name, v.Lead, v.Verification)
	}
	// On main a lead with no site is never site-checked, so never scored or
	// verified: it waits at found, with no verdict and no draft, for the
	// owner (PM decision, CO-195). It never reaches the model.
	v := r.leadOf(noSite)
	if v.Lead.Stage != "found" || v.Verification != nil {
		t.Errorf("%s = %+v, %+v; want found with no verdict", noSite.name, v.Lead, v.Verification)
	}
	r.requireDrafted(good, slow, checked)

	r.postOK("/leads/"+strconv.FormatInt(v.Lead.ID, 10)+"/verdict", map[string]string{"verdict": "verified"})
	r.pass(time.Hour)
	r.requireDrafted(good, slow, checked, noSite)
}

func (r *r9) searchStep(t *testing.T) {
	if v := r.leadOf(checked); v.Verification == nil || !slices.Contains(v.Verification.Sources, reviews) {
		t.Errorf("%s's verdict cites %+v, want the search result %s among them", checked.name,
			v.Verification, reviews.URL)
	}

	r.search.fail()
	r.sites.add(fourth, "Family dentistry in Springfield.")
	r.addLead(fourth, true)
	r.runAll()
	v := r.leadOf(fourth)
	if v.Verification == nil || v.Verification.Verdict != verify.Verified ||
		!slices.ContainsFunc(v.Verification.Sources, func(s verify.Result) bool { return s.URL == "http://"+fourth.host+"/" }) {
		t.Errorf("%s with search failing = %+v, want verified from its site", fourth.name, v.Verification)
	}
	r.pass(time.Hour)
	r.requireDrafted(good, slow, checked, noSite, fourth)
}

// requireDrafted fails unless the sequences waiting in Approvals are those
// of bs.
func (r *r9) requireDrafted(bs ...business) {
	r.t.Helper()
	var want []string
	for _, b := range bs {
		want = append(want, b.name)
	}
	slices.Sort(want)
	if got := slices.Sorted(maps.Keys(r.pending("sequence"))); !slices.Equal(got, want) {
		r.t.Errorf("sequences waiting in Approvals = %v, want %v", got, want)
	}
}
