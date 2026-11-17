package email_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

// stalePassword is what version 1's secrets file holds after the owner
// changed the password on screen.
const stalePassword = "stale-file-password"

// stores gives cfg an empty settings store and an empty secrets store.
func stores(t *testing.T, cfg *email.Config) (*settings.Store, *secrets.Store) {
	t.Helper()
	sec, err := secrets.Open(t.TempDir())
	if err != nil {
		t.Fatalf("opening secrets store: %v", err)
	}
	st := settings.New(storetest.New(t))
	cfg.Settings, cfg.Secrets = st, sec
	return st, sec
}

func setPassword(t *testing.T, sec *secrets.Store, address, password string) {
	t.Helper()
	if err := sec.Set(secrets.Name("mailbox:"+address), password); err != nil {
		t.Fatalf("setting the mailbox password: %v", err)
	}
}

// screenMailbox is srv's mailbox as the owner would set it on screen.
func screenMailbox(srv *emailtest.Servers) settings.Mailbox {
	return settings.Mailbox{Way: "other", Address: srv.Config.Address, Login: srv.Config.Login,
		IMAPAddr: srv.Config.IMAPAddr, SMTPAddr: srv.Config.SMTPAddr}
}

func outbound() channel.Outbound {
	return channel.Outbound{MessageID: 1, To: "lead@example.com", Subject: "Hello", Body: "A short note."}
}

func TestStoreValueWinsOverSecretsFile(t *testing.T) {
	srv := emailtest.NewServers(t)
	cfg := srv.Config
	cfg.AppPassword = stalePassword
	_, sec := stores(t, &cfg)
	setPassword(t, sec, cfg.Address, srv.Config.AppPassword)

	if _, err := email.New(cfg).Send(t.Context(), outbound()); err != nil {
		t.Fatalf("Send: %v, want the store's password to sign in", err)
	}
	if n := len(srv.Sent()); n != 1 {
		t.Errorf("server received %d messages, want 1", n)
	}
}

func TestFallsBackToSecretsFile(t *testing.T) {
	srv := emailtest.NewServers(t)
	cfg := srv.Config
	stores(t, &cfg) // both empty: the secrets file decides

	if _, err := email.New(cfg).Send(t.Context(), outbound()); err != nil {
		t.Fatalf("Send: %v, want the secrets file's mailbox to work unchanged", err)
	}
	if n := len(srv.Sent()); n != 1 {
		t.Errorf("server received %d messages, want 1", n)
	}
}

func TestReplacedKeyIsUsedOnNextCallWithoutRestart(t *testing.T) {
	srv := emailtest.NewServers(t)
	cfg := srv.Config
	_, sec := stores(t, &cfg)
	setPassword(t, sec, cfg.Address, stalePassword)
	ch := email.New(cfg)
	if h := ch.Health(t.Context()); h.Status != "stopped" {
		t.Fatalf("Health with a wrong password = %+v, want stopped", h)
	}

	setPassword(t, sec, cfg.Address, srv.Config.AppPassword)

	if h := ch.Health(t.Context()); h.Status != "ok" {
		t.Errorf("Health after replacing the password = %+v, want ok on the same channel", h)
	}
}

func TestMailboxSetOnScreenWinsOverSecretsFile(t *testing.T) {
	srv := emailtest.NewServers(t)
	cfg := srv.Config
	cfg.Address, cfg.Login, cfg.AppPassword = "old@example.com", "old@example.com", stalePassword
	cfg.IMAPAddr, cfg.SMTPAddr = closedAddr(t), closedAddr(t)
	st, sec := stores(t, &cfg)
	if err := st.Set(t.Context(), "mailbox", screenMailbox(srv)); err != nil {
		t.Fatalf("setting the mailbox: %v", err)
	}
	setPassword(t, sec, srv.Config.Address, srv.Config.AppPassword)

	if _, err := email.New(cfg).Send(t.Context(), outbound()); err != nil {
		t.Fatalf("Send: %v, want the on-screen mailbox", err)
	}
	if sent := srv.Sent(); len(sent) != 1 || sent[0].From != srv.Config.Address {
		t.Errorf("sent = %+v, want one message from %s", sent, srv.Config.Address)
	}
}

func TestFilePasswordIsNeverUsedForAnotherAddress(t *testing.T) {
	srv := emailtest.NewServers(t)
	cfg := srv.Config
	cfg.Address = "old@example.com" // the file's password belongs to this address
	st, _ := stores(t, &cfg)
	if err := st.Set(t.Context(), "mailbox", screenMailbox(srv)); err != nil {
		t.Fatalf("setting the mailbox: %v", err)
	}

	got := email.New(cfg).Health(t.Context())

	if got.Status != "disabled" {
		t.Errorf("Health = %+v, want disabled: no password is kept for the on-screen address", got)
	}
}

func TestUnreadableSettingsStopHealthAndSendWithoutSending(t *testing.T) {
	srv := emailtest.NewServers(t)
	cfg := srv.Config
	db := storetest.New(t)
	cfg.Settings = settings.New(db)
	if err := db.Close(); err != nil {
		t.Fatalf("closing database: %v", err)
	}
	ch := email.New(cfg)

	if h := ch.Health(t.Context()); h.Status != "stopped" || h.Reason == "" {
		t.Errorf("Health = %+v, want stopped with a reason", h)
	}
	if _, err := ch.Send(t.Context(), outbound()); !errors.Is(err, channel.ErrNotSent) {
		t.Errorf("Send error = %v, want ErrNotSent", err)
	}
	if _, err := ch.Fetch(t.Context(), t0); err == nil {
		t.Error("Fetch succeeded, want an error")
	}
	if n := len(srv.Sent()); n != 0 {
		t.Errorf("server received %d messages, want 0", n)
	}
}

func TestMailboxTestSendsNoMessage(t *testing.T) {
	srv := emailtest.NewServers(t)
	cfg := srv.Config
	stores(t, &cfg)

	err := email.New(cfg).Test(t.Context(), screenMailbox(srv), srv.Config.AppPassword)

	if err != nil {
		t.Fatalf("Test: %v", err)
	}
	if n := len(srv.Sent()); n != 0 {
		t.Errorf("the fake SMTP server received %d messages, want none", n)
	}
}

func TestMailboxTestWithoutPasswordUsesTheKeptOne(t *testing.T) {
	srv := emailtest.NewServers(t)
	cfg := srv.Config
	cfg.AppPassword = stalePassword
	_, sec := stores(t, &cfg)
	setPassword(t, sec, srv.Config.Address, srv.Config.AppPassword)

	if err := email.New(cfg).Test(t.Context(), screenMailbox(srv), ""); err != nil {
		t.Errorf("Test with no password typed: %v, want the kept password used", err)
	}
}

func TestMailboxTestReportsWhatFailedWithoutThePassword(t *testing.T) {
	const typed = "typed-but-wrong-password"
	cases := []struct {
		name     string
		change   func(*settings.Mailbox)
		password string // "" types the server's own password
		auth     bool   // want ErrAuth
		names    string // what the error names
	}{
		{"wrong password", func(*settings.Mailbox) {}, typed, true, "IMAP"},
		{"IMAP unreachable", func(m *settings.Mailbox) { m.IMAPAddr = closedAddr(t) }, "", false, "IMAP"},
		{"SMTP unreachable", func(m *settings.Mailbox) { m.SMTPAddr = closedAddr(t) }, "", false, "SMTP"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := emailtest.NewServers(t)
			cfg := srv.Config
			stores(t, &cfg)
			m := screenMailbox(srv)
			c.change(&m)
			pw := c.password
			if pw == "" {
				pw = srv.Config.AppPassword
			}

			err := email.New(cfg).Test(t.Context(), m, pw)

			if err == nil {
				t.Fatal("Test succeeded, want an error")
			}
			if errors.Is(err, email.ErrAuth) != c.auth {
				t.Errorf("errors.Is(err, ErrAuth) = %v, want %v (err %v)", !c.auth, c.auth, err)
			}
			if !strings.Contains(err.Error(), c.names) {
				t.Errorf("error %q does not name %s", err, c.names)
			}
			if strings.Contains(err.Error(), typed) || strings.Contains(err.Error(), srv.Config.AppPassword) {
				t.Errorf("error %q carries a password", err)
			}
			if n := len(srv.Sent()); n != 0 {
				t.Errorf("server received %d messages, want 0", n)
			}
		})
	}
}

func TestMailboxTestWithNoPasswordKeptIsRefused(t *testing.T) {
	srv := emailtest.NewServers(t)
	cfg := srv.Config
	stores(t, &cfg)
	m := screenMailbox(srv)
	m.Address = "new@example.com" // nothing is kept for this address

	err := email.New(cfg).Test(t.Context(), m, "")

	if err == nil || errors.Is(err, email.ErrAuth) {
		t.Errorf("Test = %v, want a not-configured error without signing in", err)
	}
}

func TestMailboxTestNeverSendsTheKeptPasswordToOtherServers(t *testing.T) {
	srv := emailtest.NewServers(t)
	cfg := srv.Config
	_, sec := stores(t, &cfg)
	setPassword(t, sec, cfg.Address, srv.Config.AppPassword)
	evil, connections := hangUpListener(t)
	for _, change := range []func(*settings.Mailbox){
		func(m *settings.Mailbox) { m.IMAPAddr = evil },
		func(m *settings.Mailbox) { m.SMTPAddr = evil },
		func(m *settings.Mailbox) { m.Login = "someone@example.com" },
	} {
		m := screenMailbox(srv)
		change(&m)

		err := email.New(cfg).Test(t.Context(), m, "")

		if err == nil || errors.Is(err, email.ErrAuth) {
			t.Errorf("Test(%+v) = %v, want a refusal before signing in", m, err)
		}
	}
	if n := connections(); n != 0 {
		t.Errorf("the other server was reached %d times, want 0", n)
	}
}

// noPassword is m with no password of its own, so withPool keeps none for it.
func noPassword(m email.Config) email.Config {
	m.AppPassword = ""
	return m
}

func TestPasswordOnlyToItsMailbox(t *testing.T) {
	counted, accepted := hangUpListener(t) // where the mailbox under test lives
	elsewhere := closedAddr(t)
	at := func(address, login, servers string) email.Config {
		return email.Config{Address: address, Login: login, IMAPAddr: servers, SMTPAddr: servers}
	}
	file := func(servers string) email.Config {
		f := at("outreach@example.com", "owner@example.com", servers)
		f.AppPassword = "file-password"
		return f
	}
	// Only version 1's file holds a password; none is kept in the store.
	cases := []struct {
		name string
		file email.Config
		pool []email.Config
		id   int64
	}{
		{"mailbox 2 at another address", file(elsewhere),
			[]email.Config{at("outreach@example.com", "owner@example.com", elsewhere), at("second@example.org", "second@example.org", counted)}, 2},
		{"mailbox 2 that is the file's own mailbox", file(counted),
			[]email.Config{at("first@example.org", "first@example.org", elsewhere), at("outreach@example.com", "owner@example.com", counted)}, 2},
		{"mailbox 1 at another address", file(counted),
			[]email.Config{at("other@example.org", "owner@example.com", counted)}, 1},
		{"mailbox 1 at the file's address with another login", file(counted),
			[]email.Config{at("outreach@example.com", "other@example.com", counted)}, 1},
		{"mailbox 1 at the file's address on other servers", file(elsewhere),
			[]email.Config{at("outreach@example.com", "owner@example.com", counted)}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := accepted()
			ch := email.New(withPool(t, tc.file, tc.pool...))
			o := outbound()
			o.MailboxID = tc.id

			_, sendErr := ch.Send(t.Context(), o)
			_, fetchErr := ch.FetchMailbox(t.Context(), tc.id, t0)

			if !errors.Is(sendErr, channel.ErrNotSent) || fetchErr == nil {
				t.Errorf("Send err = %v, FetchMailbox err = %v; want both to fail for want of a password", sendErr, fetchErr)
			}
			if n := accepted() - before; n != 0 {
				t.Errorf("%d connections reached mailbox %d's servers, want none: the file's password is not its own", n, tc.id)
			}
		})
	}
}

func TestMailboxOneFallsBackToTheSecretsFile(t *testing.T) {
	cases := map[string]func(srv *emailtest.Servers) (file, mailbox1 email.Config){
		"only the file keeps a password": func(srv *emailtest.Servers) (email.Config, email.Config) {
			return srv.Config, noPassword(srv.Config)
		},
		"the store's password wins over a stale file": func(srv *emailtest.Servers) (email.Config, email.Config) {
			file := srv.Config
			file.AppPassword = stalePassword
			return file, srv.Config
		},
	}
	for name, setUp := range cases {
		t.Run(name, func(t *testing.T) {
			srv := emailtest.NewServers(t)
			file, mailbox1 := setUp(srv)
			ch := email.New(withPool(t, file, mailbox1))
			o := outbound()
			o.MailboxID = 1

			_, sendErr := ch.Send(t.Context(), o)
			_, fetchErr := ch.FetchMailbox(t.Context(), 1, t0)

			if sendErr != nil || fetchErr != nil {
				t.Errorf("Send err = %v, FetchMailbox err = %v; want mailbox 1 to sign in", sendErr, fetchErr)
			}
		})
	}
}

func TestUnknownMailboxIsNeitherSentFromNorRead(t *testing.T) {
	servers, accepted := hangUpListener(t)
	mailbox1 := email.Config{Address: "outreach@example.com", Login: "owner@example.com", AppPassword: "kept-password",
		IMAPAddr: servers, SMTPAddr: servers}
	ch := email.New(withPool(t, mailbox1, mailbox1))

	for _, id := range []int64{0, 2} {
		o := outbound()
		o.MailboxID = id
		_, sendErr := ch.Send(t.Context(), o)
		_, fetchErr := ch.FetchMailbox(t.Context(), id, t0)

		if !errors.Is(sendErr, channel.ErrNotSent) || fetchErr == nil {
			t.Errorf("mailbox %d: Send err = %v, FetchMailbox err = %v; want both to fail", id, sendErr, fetchErr)
		}
	}
	if n := accepted(); n != 0 {
		t.Errorf("%d connections were made, want none", n)
	}
}
