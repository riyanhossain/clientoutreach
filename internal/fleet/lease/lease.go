// Package lease makes agents that share an environment take turns (R6-2): one
// lease per environment, one operation at a time, and the owner first. Leases
// live in memory, so a fleet restart ends them all, which fails safe.
package lease

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
)

const (
	term       = 2 * time.Minute // a lease's length; it is never renewed
	ownerRetry = 5 * time.Minute // how far on agents are told to retry while the owner holds
)

// ErrLost means an id is not the environment's current, unexpired lease of
// that holder.
var ErrLost = errors.New("lease lost")

// Lease is a holder's turn in an environment. Holder is an agent ID, or ""
// for the owner.
type Lease struct {
	ID        string
	Env       int
	Holder    string
	ExpiresAt time.Time
}

// HeldError refuses a lease while another holder has the environment or an
// operation runs there.
type HeldError struct {
	Holder  string // "": the owner
	RetryAt time.Time
}

func (e *HeldError) Error() string {
	return fmt.Sprintf("environment held by %q, retry at %s", e.Holder, e.RetryAt.Format(time.RFC3339))
}

// Manager grants leases and runs operations under them. It is safe for
// concurrent use.
type Manager struct {
	clock clock.Clock

	mu   sync.Mutex
	envs map[int]*envState
}

// envState is one environment's turns, guarded by Manager.mu.
type envState struct {
	lease  Lease         // the current agent lease; zero when none
	owners int           // owner holds not yet released
	op     Lease         // the lease the running operation started under
	done   chan struct{} // non-nil while an operation runs; closed when it ends
}

// New returns a Manager with no leases, timed by c.
func New(c clock.Clock) *Manager {
	return &Manager{clock: c, envs: map[int]*envState{}}
}

// Acquire gives holder the environment for two minutes, replacing a lease it
// already has there. While the owner holds the environment, another holder's
// lease is unexpired, or an operation runs, it returns a *HeldError instead.
func (m *Manager) Acquire(env int, holder string) (Lease, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.clock.Now()
	s := m.state(env)
	if s.owners > 0 {
		return Lease{}, &HeldError{Holder: "", RetryAt: now.Add(ownerRetry)}
	}
	if l, ok := s.held(now); ok && (s.done != nil || l.Holder != holder) {
		return Lease{}, &HeldError{Holder: l.Holder, RetryAt: l.ExpiresAt}
	}
	id := make([]byte, 16)
	rand.Read(id) // never fails: crypto/rand crashes the program instead
	s.lease = Lease{ID: hex.EncodeToString(id), Env: env, Holder: holder, ExpiresAt: now.Add(term)}
	return s.lease, nil
}

// Release ends the lease id. It does nothing for an unknown or ended lease.
func (m *Manager) Release(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.envs {
		if s.lease.ID == id {
			s.lease = Lease{}
		}
	}
}

// Do runs fn and returns its result when id is the environment's current,
// unexpired lease of holder, and returns ErrLost otherwise. Operations in an
// environment run one at a time: Do first waits, bounded by ctx, for the one
// in progress. An fn that has started runs to its end, lease or not.
func (m *Manager) Do(ctx context.Context, id, holder string, fn func(context.Context) error) error {
	m.mu.Lock()
	s := m.leased(id, holder)
	for s != nil && s.done != nil {
		done := s.done
		m.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
		m.mu.Lock()
		s = m.leased(id, holder)
	}
	if s == nil {
		m.mu.Unlock()
		return ErrLost
	}
	s.op, s.done = s.lease, make(chan struct{})
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		close(s.done)
		s.done = nil
		m.mu.Unlock()
	}()
	return fn(ctx)
}

// Owner gives the environment to the owner: it ends any agent's lease, waits,
// bounded by ctx, for the operation in progress, and holds the environment
// until release is called. Agents are refused meanwhile. Several owner holds
// may overlap, and release is safe to call twice.
func (m *Manager) Owner(ctx context.Context, env int) (release func(), err error) {
	m.mu.Lock()
	s := m.state(env)
	// Hold and end the lease before waiting, so no operation starts meanwhile.
	s.owners++
	s.lease = Lease{}
	done := s.done
	m.mu.Unlock()

	var once sync.Once
	release = func() {
		once.Do(func() {
			m.mu.Lock()
			s.owners--
			m.mu.Unlock()
		})
	}
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
			release()
			return nil, ctx.Err()
		}
	}
	return release, nil
}

// Current reports who has the environment, for the screens: holder "" while
// the owner holds it, else the running operation's lease or an unexpired one.
func (m *Manager) Current(env int) (Lease, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.state(env)
	if s.owners > 0 {
		return Lease{Env: env}, true
	}
	return s.held(m.clock.Now())
}

// state returns env's state, made on first use. m.mu must be held.
func (m *Manager) state(env int) *envState {
	s, ok := m.envs[env]
	if !ok {
		s = &envState{}
		m.envs[env] = s
	}
	return s
}

// leased returns the environment whose current, unexpired lease is id of
// holder, or nil. m.mu must be held.
func (m *Manager) leased(id, holder string) *envState {
	now := m.clock.Now()
	for _, s := range m.envs {
		if s.lease.ID == id && s.lease.Holder == holder && now.Before(s.lease.ExpiresAt) {
			return s
		}
	}
	return nil
}

// held returns the lease that keeps other holders out: the running
// operation's, even past its end, or else an unexpired agent lease.
func (s *envState) held(now time.Time) (Lease, bool) {
	if s.done != nil {
		return s.op, true
	}
	if now.Before(s.lease.ExpiresAt) {
		return s.lease, true
	}
	return Lease{}, false
}
