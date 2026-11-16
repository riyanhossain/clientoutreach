package secrets_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/secrets"
)

// knownKey is a made-up value the tests look for in files and errors.
const knownKey = "sk-test-known-model-key-0001"

func open(t *testing.T, dir string) *secrets.Store {
	t.Helper()
	s, err := secrets.Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return s
}

func set(t *testing.T, s *secrets.Store, name secrets.Name, value string) {
	t.Helper()
	if err := s.Set(name, value); err != nil {
		t.Fatalf("Set %s: %v", name, err)
	}
}

func TestStoreWritesAtomicallyWithMode0600(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	set(t, s, "model_key", "first-value")
	set(t, s, "model_key", knownKey)

	path := filepath.Join(dir, "secrets.json")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat secrets file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("mode = %o, want 600", perm)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("reading data dir: %v", err)
	}
	if len(entries) != 1 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("data dir holds %v, want only secrets.json: no temporary file may be left behind", names)
	}
	if got, ok := open(t, dir).Get("model_key"); !ok || got != knownKey {
		t.Errorf("reopened Get = %q, %v; want the replaced value", got, ok)
	}
}

func TestFailedWriteKeepsTheOldFileAndValue(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir := t.TempDir()
	s := open(t, dir)
	set(t, s, "model_key", "old-value")
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatalf("making the data dir read-only: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	err := s.Set("model_key", knownKey)
	if err == nil {
		t.Fatal("Set into a read-only directory succeeded, want an error")
	}
	if strings.Contains(err.Error(), knownKey) {
		t.Errorf("error %q carries the value", err)
	}
	if got, _ := s.Get("model_key"); got != "old-value" {
		t.Errorf("Get after a failed Set = %q, want the old value", got)
	}
	if got, _ := open(t, dir).Get("model_key"); got != "old-value" {
		t.Errorf("file after a failed Set holds %q, want the old value", got)
	}
}

func TestOpenRefusesWorldReadableFile(t *testing.T) {
	for _, mode := range []os.FileMode{0o644, 0o640, 0o604} {
		dir := t.TempDir()
		set(t, open(t, dir), "model_key", knownKey)
		path := filepath.Join(dir, "secrets.json")
		if err := os.Chmod(path, mode); err != nil {
			t.Fatalf("chmod: %v", err)
		}
		_, err := secrets.Open(dir)
		if err == nil {
			t.Errorf("Open with mode %o succeeded, want a refusal", mode)
			continue
		}
		if strings.Contains(err.Error(), knownKey) {
			t.Errorf("error %q carries the value", err)
		}
	}
}

func TestOpenRefusesAFileThatIsNotJSONWithoutQuotingIt(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "secrets.json"), []byte(knownKey), 0o600); err != nil {
		t.Fatalf("writing file: %v", err)
	}
	_, err := secrets.Open(dir)
	if err == nil {
		t.Fatal("Open of a broken file succeeded, want an error")
	}
	if strings.Contains(err.Error(), knownKey[:4]) {
		t.Errorf("error %q quotes the file's content", err)
	}
}

func TestOpenWithoutAFileCreatesNothingUntilSet(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	if s.Has("model_key") {
		t.Error("an empty store has model_key")
	}
	if _, err := os.Stat(filepath.Join(dir, "secrets.json")); !os.IsNotExist(err) {
		t.Errorf("stat before Set = %v, want not exist", err)
	}
}

func TestSetRefusesEmptyValue(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	set(t, s, "model_key", knownKey)
	for _, v := range []string{"", "   ", "\n"} {
		if err := s.Set("model_key", v); err == nil {
			t.Errorf("Set(%q) succeeded, want a refusal", v)
		}
	}
	if got, _ := s.Get("model_key"); got != knownKey {
		t.Errorf("Get after refused Sets = %q, want the earlier value kept", got)
	}
}

func TestSetRecordsWhenAndHasReportsIt(t *testing.T) {
	s := open(t, t.TempDir())
	before := time.Now()
	set(t, s, "mailbox:outreach@example.com", "mailbox-password")
	after := time.Now()

	if !s.Has("mailbox:outreach@example.com") {
		t.Error("Has after Set = false")
	}
	if s.Has("model_key") {
		t.Error("Has for a name never set = true")
	}
	at := s.SetAt("mailbox:outreach@example.com")
	if at.Before(before.Truncate(time.Second)) || at.After(after) {
		t.Errorf("SetAt = %v, want between %v and %v", at, before, after)
	}
	if !s.SetAt("model_key").IsZero() {
		t.Error("SetAt for a name never set is not zero")
	}
}

func TestDeleteRemovesTheValueFromFileAndMemory(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	set(t, s, "model_key", knownKey)
	if err := s.Delete("model_key"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if s.Has("model_key") {
		t.Error("Has after Delete = true")
	}
	if open(t, dir).Has("model_key") {
		t.Error("reopened store still has the deleted value")
	}
	if err := s.Delete("model_key"); err != nil {
		t.Errorf("Delete of a missing name: %v, want nil", err)
	}
}

func TestNilStoreHoldsNothing(t *testing.T) {
	var s *secrets.Store
	if v, ok := s.Get("model_key"); ok || v != "" {
		t.Errorf("nil Get = %q, %v", v, ok)
	}
	if s.Has("model_key") || !s.SetAt("model_key").IsZero() {
		t.Error("a nil store reports a value")
	}
	if err := s.Set("model_key", knownKey); err == nil {
		t.Error("Set on a nil store succeeded")
	}
	if err := s.Delete("model_key"); err == nil {
		t.Error("Delete on a nil store succeeded")
	}
}
