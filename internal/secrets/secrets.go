// Package secrets keeps an instance's keys and passwords in one file in its
// own data directory (architecture-fleet §8.1). Values are write-only for
// screens: they may ask whether a value is set and when, never what it is.
// No error from this package carries a value.
package secrets

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
)

// fileName is the store's file inside the data directory.
const fileName = "secrets.json"

// Name names one value: "model_key" or "mailbox:<address>".
type Name string

// entry is one stored value and when it was set.
type entry struct {
	Value string    `json:"value"`
	SetAt time.Time `json:"set_at"`
}

// Store holds the values. A nil *Store holds nothing and refuses changes,
// so a package given no store falls back to version 1's secrets file.
type Store struct {
	path  string
	clock clock.Clock

	mu      sync.Mutex
	entries map[Name]entry
}

// Open reads <dataDir>/secrets.json, refusing a file that group or others may
// read. A missing file is an empty store; the file is created on first Set.
func Open(dataDir string) (*Store, error) {
	// Open takes no clock (architecture-fleet §8.1), so "set on" comes from
	// the real one.
	s := &Store{path: filepath.Join(dataDir, fileName), clock: clock.Real{}, entries: map[Name]entry{}}
	f, err := os.Open(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("opening secrets store: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("checking secrets store: %w", err)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		return nil, fmt.Errorf("secrets store %s has mode %o and is open to group or others; run: chmod 600 %s",
			s.path, perm, s.path)
	}
	// A decoding error can quote the file, so it is not wrapped.
	if json.NewDecoder(f).Decode(&s.entries) != nil {
		return nil, fmt.Errorf("secrets store %s is not valid JSON; move it aside and enter the keys again", s.path)
	}
	return s, nil
}

// Set stores value under name, replacing the file atomically. An empty or
// blank value is refused.
func (s *Store) Set(name Name, value string) error {
	if s == nil {
		return fmt.Errorf("setting %s: no secrets store", name)
	}
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("setting %s: an empty value is refused", name)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make(map[Name]entry, len(s.entries)+1)
	for n, e := range s.entries {
		next[n] = e
	}
	next[name] = entry{Value: value, SetAt: s.clock.Now().UTC()}
	if err := s.write(next); err != nil {
		return fmt.Errorf("setting %s: %w", name, err)
	}
	s.entries = next
	return nil
}

// Get returns the value under name. Only the model client and the email
// channel may call it.
func (s *Store) Get(name Name) (string, bool) {
	if s == nil {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[name]
	return e.Value, ok
}

// Has reports whether a value is stored under name: all a screen may ask.
func (s *Store) Has(name Name) bool {
	_, ok := s.Get(name)
	return ok
}

// SetAt returns when the value under name was last set, or the zero time.
func (s *Store) SetAt(name Name) time.Time {
	if s == nil {
		return time.Time{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.entries[name].SetAt
}

// Delete removes the value under name. Removing a missing name is not an
// error.
func (s *Store) Delete(name Name) error {
	if s == nil {
		return fmt.Errorf("deleting %s: no secrets store", name)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.entries[name]; !ok {
		return nil
	}
	next := make(map[Name]entry, len(s.entries))
	for n, e := range s.entries {
		if n != name {
			next[n] = e
		}
	}
	if err := s.write(next); err != nil {
		return fmt.Errorf("deleting %s: %w", name, err)
	}
	s.entries = next
	return nil
}

// write replaces the file with entries: a temporary file with mode 0600 in
// the same directory, synced, then renamed over the old one, so a crash
// leaves either the old file or the new one, never half of either.
func (s *Store) write(entries map[Name]entry) (err error) {
	raw, err := json.Marshal(entries)
	if err != nil {
		return fmt.Errorf("encoding secrets store: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".secrets-*.tmp") // created with mode 0600
	if err != nil {
		return fmt.Errorf("writing secrets store: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if _, err := tmp.Write(raw); err != nil {
		return fmt.Errorf("writing secrets store: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("syncing secrets store: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("closing secrets store: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return fmt.Errorf("replacing secrets store: %w", err)
	}
	return nil
}
