package email_test

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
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
