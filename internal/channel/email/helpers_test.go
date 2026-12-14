package email_test

import (
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

var t0 = time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)

// withPool returns file, version 1's mailbox, with a pool holding mailboxes
// in order as mailbox 1, 2 and so on. A mailbox's AppPassword, when set, is
// kept in the secrets store under its address.
func withPool(t *testing.T, file email.Config, mailboxes ...email.Config) email.Config {
	t.Helper()
	return withPoolWay(t, "other", file, mailboxes...)
}

// withPoolWay is withPool with every mailbox added the given way.
func withPoolWay(t *testing.T, way string, file email.Config, mailboxes ...email.Config) email.Config {
	t.Helper()
	db := storetest.New(t)
	c := clock.NewFake(t0)
	set := settings.New(db)
	if err := set.Set(t.Context(), "mail_server", settings.MailServer{Host: "mail.example.com", IPv4: "203.0.113.10"}); err != nil {
		t.Fatalf("setting the mail server: %v", err)
	}
	p := pool.New(db, set, actionlog.New(db, c), notify.New(db, c), c)
	sec, err := secrets.Open(t.TempDir())
	if err != nil {
		t.Fatalf("opening secrets store: %v", err)
	}
	for _, m := range mailboxes {
		_, err := p.Add(t.Context(), pool.Mailbox{Way: way, Address: m.Address, Login: m.Login,
			IMAPAddr: m.IMAPAddr, SMTPAddr: m.SMTPAddr})
		if err != nil {
			t.Fatalf("adding mailbox %s: %v", m.Address, err)
		}
		if m.AppPassword != "" {
			setPassword(t, sec, m.Address, m.AppPassword)
		}
	}
	file.Pool, file.Secrets = p, sec
	return file
}

// hangUpListener accepts connections, closes them at once, and counts them.
// It stands for a server that hangs up, and proves when nothing connected.
func hangUpListener(t *testing.T) (addr string, accepted func() int64) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	var n atomic.Int64
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			n.Add(1)
			_ = conn.Close()
		}
	}()
	return ln.Addr().String(), n.Load
}

// silentListener accepts connections and never answers on them, as a server
// too slow to reach does, until the test ends.
func silentListener(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	var mu sync.Mutex
	var conns []net.Conn
	t.Cleanup(func() {
		_ = ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			_ = c.Close()
		}
	})
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, conn)
			mu.Unlock()
		}
	}()
	return ln.Addr().String()
}

// closedAddr returns a loopback address nothing listens on.
func closedAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	return addr
}
