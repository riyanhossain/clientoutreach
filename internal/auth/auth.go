// Package auth keeps auth.db: the one owner account, its sessions, the setup
// code and sign-in throttling, and the gate in front of every data route
// (architecture-web §7, §8, R8-3).
package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver

	"github.com/riyanhossain/clientoutreach/internal/clock"
)

// CookieName is the session cookie.
const CookieName = "outreach_session"

// localBase is the app's address on a computer, where PublicURL is empty.
const localBase = "http://127.0.0.1:7878"

// dsnParams are applied by the driver to every connection it opens, as in the
// other databases. The busy timeout covers outreach reset-password writing
// while the service runs.
const dsnParams = "?_busy_timeout=5000&_foreign_keys=on&_journal_mode=wal"

// sessionLifetime is how long a session lasts from its creation, however often
// it is used.
const sessionLifetime = 30 * 24 * time.Hour

var (
	// ErrOwnerExists refuses a setup once the owner account exists.
	ErrOwnerExists = errors.New("the owner account already exists")
	// ErrBadCode refuses a setup code that is not the latest one made.
	ErrBadCode = errors.New("the setup code is not valid")
	// ErrWeakPassword refuses a password outside 12 to 256 characters.
	ErrWeakPassword = errors.New("a password needs 12 to 256 characters")
	// ErrBadCredentials refuses a sign-in, never saying whether the email or
	// the password was wrong.
	ErrBadCredentials = errors.New("wrong email or password")
	// ErrThrottled refuses a sign-in from an address with 5 recent failures.
	ErrThrottled = errors.New("too many failed sign-ins from this address; try again in 15 minutes")
)

// Config is what the service needs to know about where it is reached.
type Config struct {
	// PublicURL is the address of the app on a server, such as
	// https://outreach.example.com; empty on a computer.
	PublicURL string
}

// Service is auth.db and the rules around it.
type Service struct {
	db    *sql.DB
	clock clock.Clock
	cfg   Config
	// base is where links point; host is base's host, recorded on the
	// sessions the app's own pages sign in; origins are the pages a change may
	// come from.
	base, host string
	origins    []string
	secure     bool
}

// Open opens the auth database at path and applies pending migrations. Every
// time the service records or compares comes from c.
func Open(ctx context.Context, path string, c clock.Clock, cfg Config) (*Service, error) {
	s := &Service{clock: c, cfg: cfg, base: localBase, host: "127.0.0.1:7878",
		origins: []string{localBase, "http://localhost:7878"}}
	if cfg.PublicURL != "" {
		u, err := url.Parse(cfg.PublicURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("the public URL %q is not an address such as https://outreach.example.com", cfg.PublicURL)
		}
		s.host = strings.ToLower(u.Host)
		s.base = u.Scheme + "://" + s.host
		s.origins = []string{s.base}
		s.secure = u.Scheme == "https"
	}

	db, err := sql.Open("sqlite", path+dsnParams)
	if err != nil {
		return nil, fmt.Errorf("opening the auth database: %w", err)
	}
	// One connection queues every transaction in database/sql, so a sign-in's
	// throttle check and its failure row, or a setup's check and its insert,
	// never interleave with another request's.
	db.SetMaxOpenConns(1)
	if err := migrate(ctx, db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	s.db = db
	return s, nil
}

// Close closes the database.
func (s *Service) Close() error { return s.db.Close() }
