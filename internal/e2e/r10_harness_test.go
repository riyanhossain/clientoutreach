package e2e

import (
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"
)

// The leads the R10 exit check works with. The owner types each one in on
// the first agent's Leads screen; every site names its practice.
var (
	moved         = lead("Moved Dental", "moved.example.net")
	listedAddress = lead("Listed Address Dental", "listedaddress.example.net")
	listedDomain  = lead("Listed Domain Dental", "listeddomain.example.net")
	threaded      = lead("Threaded Dental", "threaded.example.net")
	gmailWay      = lead("Gmail Way Dental", "gmailway.example.net")
)

// gmailAddress is the second agent's one mailbox, which it reaches the
// Gmail way. The fake mail server stands in for Google's.
const gmailAddress = "dana@workspace.example.org"

// r10 is the R10 exit check's install (architecture-r10 §14): R9's, signed
// in, with a first agent sending from the owner's server and its first four
// leads drafted in one campaign.
type r10 struct {
	*r9
	campaignID string // the first agent's campaign
	first      string // the first agent's ID
}

func newR10(t *testing.T) *r10 {
	t.Helper()
	r := &r10{r9: newR9(t)}
	r.owner.mustSignIn("/api/auth/setup", map[string]string{"code": r.code, "email": ownerEmail,
		"password": ownerPassword}, http.StatusCreated)
	r.createAgent(agentName(1))
	r.first = r.id
	r.addMailboxes(poolAddresses...)
	r.campaignID = strconv.FormatInt(r.createCampaign(importedCampaign()), 10)
	for _, b := range []business{moved, listedAddress, listedDomain, threaded} {
		r.sites.add(b, "Family dentistry in Springfield.")
		r.addLead(b, true)
	}
	// Checked, scored and verified on the first pass; enrolled and drafted
	// at the next hourly campaign.enroll.
	r.runAll()
	r.pass(time.Hour)
	r.requireDrafted(moved, listedAddress, listedDomain, threaded)
	return r
}

// r10Lead is what the lead page's API answers that the R10 steps read.
type r10Lead struct {
	Lead struct {
		ID    int64  `json:"id"`
		Stage string `json:"stage"`
	} `json:"lead"`
	Timeline []struct {
		Title string `json:"title"`
		Note  string `json:"note"`
	} `json:"timeline"`
}

// page reads b's lead page.
func (r *r10) page(b business) r10Lead {
	r.t.Helper()
	var p r10Lead
	r.getOK("/leads/"+strconv.FormatInt(r.leadOf(b).Lead.ID, 10), &p)
	return p
}

// has reports whether the timeline holds an entry titled title, with note
// unless note is "".
func (p r10Lead) has(title, note string) bool {
	for _, e := range p.Timeline {
		if e.Title == title && (note == "" || e.Note == note) {
			return true
		}
	}
	return false
}

// planned reports whether the timeline shows step n still to go out.
func (p r10Lead) planned(n int) bool {
	return p.has(fmt.Sprintf("Step %d approved", n), "") || p.has(fmt.Sprintf("Step %d scheduled", n), "")
}

// r10Message is one draft of an Approvals item, as the screen shows it.
type r10Message struct {
	ID       int64  `json:"id"`
	Subject  string `json:"subject"`
	Body     string `json:"body"`
	Threaded bool   `json:"threaded"`
}

// drafts reads the steps of the sequence waiting in Approvals for b.
func (r *r10) drafts(b business) []r10Message {
	r.t.Helper()
	id, ok := r.pending("sequence")[b.name]
	if !ok {
		r.t.Fatalf("no sequence waits for %s", b.name)
	}
	var it struct {
		Messages []r10Message `json:"messages"`
	}
	r.getOK("/approvals/"+strconv.FormatInt(id, 10), &it)
	if len(it.Messages) != 3 {
		r.t.Fatalf("%s's sequence holds %d steps, want 3", b.name, len(it.Messages))
	}
	return it.Messages
}

// addGmail adds a mailbox reached the Gmail way, at the fake server, on
// Connections, and turns email on.
func (r *r10) addGmail(address string) {
	r.t.Helper()
	password := "emailtest-" + address
	r.mail.AddMailbox(address, address, password)
	r.postOK("/connections/mailboxes", map[string]string{"way": "gmail", "address": address, "password": password,
		"imap_addr": r.mail.Config.IMAPAddr, "smtp_addr": r.mail.Config.SMTPAddr})
	r.turnOnEmail()
}

// draftFor types b in on the current agent's Leads screen and runs the
// agents until its sequence waits in Approvals.
func (r *r10) draftFor(b business) {
	r.t.Helper()
	r.sites.add(b, "Family dentistry in Springfield.")
	r.addLead(b, true)
	r.runAll()
	r.pass(time.Hour)
	r.requireWaiting("sequence", b)
}

// sendFirst approves b's sequence and runs the agents until its first
// email reaches the mail server.
func (r *r10) sendFirst(b business) {
	r.t.Helper()
	r.approve("sequence", b)
	r.runUntil(r.clock.Now().AddDate(0, 0, 4), b.name+"'s first email", func() bool { return r.sentTo(b) == 1 })
}

// r10Alert is one of the agent's alerts, as its alerts API answers it.
type r10Alert struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
	Read  bool   `json:"read"`
}

// alertList reads the current agent's alerts, newest first.
func (r *r10) alertList() []r10Alert {
	r.t.Helper()
	var a struct {
		Alerts []r10Alert `json:"alerts"`
	}
	r.getOK("/alerts", &a)
	return a.Alerts
}

// readAlert marks the current agent's alert id read.
func (r *r10) readAlert(id int64) {
	r.t.Helper()
	r.owner.expect(http.MethodPost, "/api/agents/"+r.id+"/alerts/"+strconv.FormatInt(id, 10)+"/read", nil, nil,
		http.StatusNoContent)
}

// alertNeeds lists the Needs you items that count the current agent's
// unread alerts.
func (r *r10) alertNeeds() []string {
	r.t.Helper()
	var n struct {
		Needs []struct {
			What    string `json:"what"`
			AgentID string `json:"agent_id"`
			Href    string `json:"href"`
		} `json:"needs"`
	}
	r.owner.expect(http.MethodGet, "/api/needs", nil, &n, http.StatusOK)
	var out []string
	for _, it := range n.Needs {
		// Unread alerts are the one item that links the agent's inbox.
		if it.AgentID == r.id && it.Href == "/agents/"+r.id+"/inbox" {
			out = append(out, it.What)
		}
	}
	return out
}

// stranger is a message from someone who is no lead, to address.
func (r *r10) stranger(n int, address string) string {
	return fmt.Sprintf("From: Example Stranger %[1]d <stranger%[1]d@example.org>\nTo: %[2]s\n"+
		"Subject: Question %[1]d about your studio\nDate: %[3]s\nMessage-ID: <stranger.%[1]d.%[4]d@example.org>\n"+
		"Content-Type: text/plain; charset=utf-8\n\nHello, stranger text %[1]d: could you build us a website?\n",
		n, address, r.clock.Now().Format(time.RFC1123Z), r.clock.Now().UnixNano())
}
