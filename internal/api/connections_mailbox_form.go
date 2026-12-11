package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// mailboxInput is the add-a-mailbox form. An empty Password keeps the
// password kept for the address, and is used only with the mailbox and
// servers it was saved for. Cap 0 takes the way's default. TestOnly tests
// without saving.
type mailboxInput struct {
	Way      string `json:"way"`
	Address  string `json:"address"`
	Login    string `json:"login"`
	IMAPAddr string `json:"imap_addr"`
	SMTPAddr string `json:"smtp_addr"`
	Password string `json:"password"`
	Cap      int    `json:"cap"`
	TestOnly bool   `json:"test_only"`
}

// companyDomainProblem answers a mailbox at the company domain, which the
// guard would refuse every send from (architecture-r9 §8.1).
const companyDomainProblem = "This is your company's domain. Outreach never sends from it. " +
	"Use a mailbox on a separate outreach domain."

// saveMailbox tests the form and, unless TestOnly, keeps it once the test
// passes: a new address joins the pool, and one already in it gets the new
// password. A mailbox at the company domain is refused before anything signs
// in. A kept mailbox then has its domain's SPF and DMARC records read.
func saveMailbox(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	var in mailboxInput
	if err := readJSON(r, &in); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	if svc.Guard.IsCompanyDomain(in.Address) {
		invalid(w, map[string]string{"address": companyDomainProblem})
		return
	}
	if in.Cap < 0 || in.Cap > 50 {
		writeJSON(w, http.StatusOK, testFailed("A mailbox sends between 1 and 50 new contacts a day."))
		return
	}
	m := settings.Mailbox{Way: in.Way, Address: strings.TrimSpace(in.Address), Login: strings.TrimSpace(in.Login),
		IMAPAddr: strings.TrimSpace(in.IMAPAddr), SMTPAddr: strings.TrimSpace(in.SMTPAddr)}
	password := in.Password
	problem, err := checkMailbox(r.Context(), svc, &m, &password)
	if err != nil {
		internalError(w, r, err)
		return
	}
	if problem != "" {
		writeJSON(w, http.StatusOK, testFailed(problem))
		return
	}
	res := testMailboxConnection(r.Context(), svc, m, password)
	if res.OK && !in.TestOnly {
		kept, err := storeMailbox(r.Context(), svc, m, password, in.Cap)
		if err != nil {
			internalError(w, r, err)
			return
		}
		res.Lines = append(res.Lines, checkSender(r.Context(), svc, kept)...)
	}
	writeJSON(w, http.StatusOK, res)
}

// checkSender reads the SPF and DMARC records of m's domain, for the warning
// on its row, and returns a line for the answer when they could not be read.
// It never stops the mailbox.
func checkSender(ctx context.Context, svc app.Services, m pool.Mailbox) []string {
	if err := svc.Pool.CheckSender(ctx, svc.MailCheck, m); err != nil {
		return []string{"Could not read the SPF and DMARC records of " + m.Domain + ": " + err.Error() +
			". Test sign-in reads them again."}
	}
	return nil
}

// checkMailbox fills in the servers and login a way implies, and returns why
// m cannot be tested, or "". An address already in the pool may only get a
// new password. A kept password is used only for the unchanged saved
// mailbox, so it never goes to a server the owner did not save it for.
func checkMailbox(ctx context.Context, svc app.Services, m *settings.Mailbox, password *string) (string, error) {
	switch m.Way {
	case "gmail":
		// Google shows an app password in groups of four; it signs in without the spaces.
		*password = strings.ReplaceAll(*password, " ", "")
		m.Login = orDefault(m.Login, m.Address)
		m.IMAPAddr = orDefault(m.IMAPAddr, "imap.gmail.com:993")
		m.SMTPAddr = orDefault(m.SMTPAddr, "smtp.gmail.com:587")
	case "own_server":
		var srv settings.MailServer
		if err := svc.Settings.Get(ctx, "mail_server", &srv); err != nil {
			return "", err
		}
		if srv.Validate() != nil {
			return "Set up your mail server first: its name and IPv4 address, under Your mail server.", nil
		}
		m.Login = orDefault(m.Login, m.Address)
		m.IMAPAddr = orDefault(m.IMAPAddr, srv.Host+":993")
		m.SMTPAddr = orDefault(m.SMTPAddr, srv.Host+":587")
	}
	if err := m.Validate(); err != nil {
		return err.Error(), nil
	}
	saved, found, err := findMailbox(ctx, svc, m.Address)
	if err != nil {
		return "", err
	}
	same := found && saved.Login == m.Login && saved.IMAPAddr == m.IMAPAddr && saved.SMTPAddr == m.SMTPAddr
	switch {
	case found && saved.Status == "removed":
		return "This address was removed from the pool and can't be added again.", nil
	case found && !same:
		return "This address is already in the pool with another login or other servers. Only its password can be replaced.", nil
	case *password == "" && (!same || !svc.Secrets.Has(secrets.Name("mailbox:"+m.Address))):
		return "Enter the password. A kept password is used only with the mailbox and servers it was saved for.", nil
	}
	return "", nil
}

// orDefault is v, or fallback when v is empty.
func orDefault(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

// findMailbox returns the pool's mailbox at address, removed or not.
func findMailbox(ctx context.Context, svc app.Services, address string) (pool.Mailbox, bool, error) {
	var id int64
	err := svc.DB.QueryRowContext(ctx, `SELECT id FROM mailboxes WHERE address = ?`, address).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return pool.Mailbox{}, false, nil
	}
	if err != nil {
		return pool.Mailbox{}, false, fmt.Errorf("looking up a mailbox: %w", err)
	}
	m, err := svc.Pool.Get(ctx, id)
	return m, err == nil, err
}

// testMailboxConnection signs in to m over IMAP and SMTP, sending nothing.
// With no password typed the email channel signs in with the kept one, and
// only at the saved mailbox's servers.
func testMailboxConnection(ctx context.Context, svc app.Services, m settings.Mailbox, password string) testResult {
	err := svc.Mailbox.Test(ctx, m, password)
	switch {
	case err == nil:
		return testResult{OK: true, Lines: []string{"Signed in to " + m.IMAPAddr + " and " + m.SMTPAddr + ". Nothing was sent."}}
	case errors.Is(err, email.ErrAuth) && m.Way == "gmail":
		return testFailed("Google refused the login. Gmail needs an app password here, not your usual password: " +
			"turn on 2-Step Verification, then create one at myaccount.google.com/apppasswords.")
	case errors.Is(err, email.ErrAuth):
		return testFailed("The mailbox refused the login. Check the login and the password.")
	}
	detail := err.Error()
	if password != "" {
		detail = strings.ReplaceAll(detail, password, "[hidden]")
	}
	return testFailed("Could not connect: " + detail + ". Check the server addresses.")
}

// storeMailbox keeps m once its test passed, and returns the pool's
// mailbox: the password in the secrets store under the address, and an
// address new to the pool in the pool. A mailbox already there keeps its
// state: a paused one stays paused until the owner resumes it.
func storeMailbox(ctx context.Context, svc app.Services, m settings.Mailbox, password string, capPerDay int) (pool.Mailbox, error) {
	if password != "" {
		if err := storeSecret(ctx, svc, secrets.Name("mailbox:"+m.Address), "mailbox_password", password); err != nil {
			return pool.Mailbox{}, err
		}
	}
	if saved, found, err := findMailbox(ctx, svc, m.Address); err != nil || found {
		return saved, err
	}
	id, err := svc.Pool.Add(ctx, pool.Mailbox{Way: m.Way, Address: m.Address, Login: m.Login,
		IMAPAddr: m.IMAPAddr, SMTPAddr: m.SMTPAddr, CapPerDay: capPerDay})
	if err != nil {
		return pool.Mailbox{}, err
	}
	return svc.Pool.Get(ctx, id)
}
