package email_test

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

func TestNameIsEmail(t *testing.T) {
	if got := email.New(email.Config{}).Name(); got != "email" {
		t.Errorf("Name = %q, want email", got)
	}
}

func TestHealthOkStoppedAndDisabled(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		srv := emailtest.NewServers(t)
		cfg := srv.Config
		cfg.Clock = clock.NewFake(t0)

		got := email.New(cfg).Health(t.Context())

		if got.Status != "ok" || got.Reason != "" || !got.LastSuccess.Equal(t0) {
			t.Errorf("Health = %+v, want ok with LastSuccess %v", got, t0)
		}
		if n := len(srv.Sent()); n != 0 {
			t.Errorf("Health sent %d messages, want 0", n)
		}
	})
	t.Run("stopped", func(t *testing.T) {
		srv := emailtest.NewServers(t)
		srv.RejectLogin()

		got := email.New(srv.Config).Health(t.Context())

		if got.Status != "stopped" || got.Reason == "" {
			t.Errorf("Health = %+v, want stopped with a reason", got)
		}
		if strings.Contains(got.Reason, srv.Config.AppPassword) {
			t.Errorf("Reason %q contains the app password", got.Reason)
		}
	})
	t.Run("disabled", func(t *testing.T) {
		srv := emailtest.NewServers(t)
		cfg := srv.Config
		cfg.AppPassword = ""

		got := email.New(cfg).Health(t.Context())

		if got.Status != "disabled" || got.Reason == "" {
			t.Errorf("Health = %+v, want disabled with a reason", got)
		}
	})
}

func TestUnconfiguredChannelNeverConnects(t *testing.T) {
	cases := map[string]func(cfg *email.Config){
		"no address":      func(cfg *email.Config) { cfg.Address = "" },
		"no login":        func(cfg *email.Config) { cfg.Login = "" },
		"no app password": func(cfg *email.Config) { cfg.AppPassword = "" },
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			addr, accepted := hangUpListener(t)
			cfg := emailtest.NewServers(t).Config
			cfg.IMAPAddr, cfg.SMTPAddr = addr, addr
			edit(&cfg)
			ch := email.New(cfg)

			_, sendErr := ch.Send(t.Context(), firstContact())
			_, fetchErr := ch.Fetch(t.Context(), t0)
			health := ch.Health(t.Context())

			if !errors.Is(sendErr, channel.ErrNotSent) {
				t.Errorf("Send err = %v, want it to wrap ErrNotSent", sendErr)
			}
			if fetchErr == nil {
				t.Error("Fetch err = nil, want an error")
			}
			if health.Status != "disabled" {
				t.Errorf("Health = %+v, want disabled", health)
			}
			if n := accepted(); n != 0 {
				t.Errorf("%d connections were made, want none", n)
			}
		})
	}
}

func TestCredentialsNeverLogged(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	srv := emailtest.NewServers(t)
	srv.RejectLogin()
	untrusted := srv.Config
	untrusted.RootCAs = nil

	var said []string
	for _, cfg := range []email.Config{srv.Config, untrusted} {
		ch := email.New(cfg)
		_, sendErr := ch.Send(t.Context(), firstContact())
		_, fetchErr := ch.Fetch(t.Context(), t0)
		said = append(said, errText(sendErr), errText(fetchErr), ch.Health(t.Context()).Reason)
	}
	said = append(said, logs.String())

	for _, s := range said {
		if strings.Contains(s, srv.Config.AppPassword) || strings.Contains(s, srv.Config.Login) {
			t.Errorf("credentials appear in %q", s)
		}
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestHealthMailboxSignsInAsThatMailboxOnly(t *testing.T) {
	srv := emailtest.NewServers(t)
	good := srv.AddMailbox("good@example.com", "good@example.com", "good-password")
	none := noPassword(srv.AddMailbox("none@example.com", "none@example.com", "none-password"))
	ch := email.New(withPool(t, good, good, none))

	if h := ch.HealthMailbox(t.Context(), 1); h.Status != "ok" {
		t.Errorf("HealthMailbox(1) = %+v, want ok", h)
	}
	// Mailbox 2 keeps no password, so it must not borrow mailbox 1's or the file's.
	if h := ch.HealthMailbox(t.Context(), 2); h.Status != "disabled" {
		t.Errorf("HealthMailbox(2) = %+v, want disabled", h)
	}
	if h := ch.HealthMailbox(t.Context(), 3); h.Status != "stopped" || h.Reason == "" {
		t.Errorf("HealthMailbox(3) = %+v, want stopped: there is no mailbox 3", h)
	}
	if n := len(srv.Sent()); n != 0 {
		t.Errorf("HealthMailbox sent %d messages, want 0", n)
	}
}

func TestHealthOfThePoolIsOkWhileAnyMailboxNotPausedSignsIn(t *testing.T) {
	srv := emailtest.NewServers(t)
	refused := srv.AddMailbox("refused@example.com", "refused@example.com", "right-password")
	refused.AppPassword = "wrong-password"
	good := srv.AddMailbox("good@example.com", "good@example.com", "good-password")
	cfg := withPool(t, noPassword(srv.Config), refused, good)
	ch := email.New(cfg)

	if h := ch.Health(t.Context()); h.Status != "ok" {
		t.Errorf("Health = %+v, want ok while mailbox 2 signs in", h)
	}

	if err := cfg.Pool.Pause(t.Context(), 2, "bounces"); err != nil {
		t.Fatalf("pausing mailbox 2: %v", err)
	}

	if h := ch.Health(t.Context()); h.Status != "stopped" || h.Reason == "" {
		t.Errorf("Health = %+v, want stopped: the only mailbox not paused is refused", h)
	}
}

// An own_server mailbox sends nothing until its domain's preflight passes,
// but the owner must be able to turn email on to send the preflight's test.
func TestHealthCountsAnOwnServerMailboxWaitingForItsPreflight(t *testing.T) {
	srv := emailtest.NewServers(t)
	own := srv.AddMailbox("team@example.net", "team@example.net", "own-password")
	db := storetest.New(t)
	c := clock.NewFake(t0)
	st := settings.New(db)
	if err := st.Set(t.Context(), "mail_server", settings.MailServer{Host: "mail.example.net", IPv4: "203.0.113.25"}); err != nil {
		t.Fatalf("setting the mail server: %v", err)
	}
	p := pool.New(db, st, actionlog.New(db, c), notify.New(db, c), c)
	if _, err := p.Add(t.Context(), pool.Mailbox{Way: "own_server", Address: own.Address, Login: own.Login,
		IMAPAddr: own.IMAPAddr, SMTPAddr: own.SMTPAddr}); err != nil {
		t.Fatalf("adding the mailbox: %v", err)
	}
	sec, err := secrets.Open(t.TempDir())
	if err != nil {
		t.Fatalf("opening secrets store: %v", err)
	}
	setPassword(t, sec, own.Address, own.AppPassword)
	cfg := noPassword(srv.Config)
	cfg.Pool, cfg.Secrets = p, sec

	if h := email.New(cfg).Health(t.Context()); h.Status != "ok" {
		t.Errorf("Health = %+v, want ok: the mailbox signs in, though it may not send yet", h)
	}
}

func TestHealthOfAnEmptyPoolIsDisabled(t *testing.T) {
	ch := email.New(withPool(t, emailtest.NewServers(t).Config))

	if h := ch.Health(t.Context()); h.Status != "disabled" {
		t.Errorf("Health = %+v, want disabled with no mailbox in the pool", h)
	}
}

func TestMailboxTestWithoutPasswordUsesThePoolMailboxsKeptPassword(t *testing.T) {
	srv := emailtest.NewServers(t)
	kept := srv.AddMailbox("kept@example.com", "kept@example.com", "kept-password")
	ch := email.New(withPool(t, noPassword(srv.Config), kept))
	m := settings.Mailbox{Way: "other", Address: kept.Address, Login: kept.Login, IMAPAddr: kept.IMAPAddr,
		SMTPAddr: kept.SMTPAddr}

	if err := ch.Test(t.Context(), m, ""); err != nil {
		t.Errorf("Test with no password typed: %v, want mailbox 1's kept password used", err)
	}

	evil, connections := hangUpListener(t)
	m.SMTPAddr = evil
	if err := ch.Test(t.Context(), m, ""); err == nil || errors.Is(err, email.ErrAuth) {
		t.Errorf("Test with new servers = %v, want a refusal before signing in", err)
	}
	if n := connections(); n != 0 {
		t.Errorf("the new server was reached %d times, want 0", n)
	}
}
