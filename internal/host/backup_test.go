package host_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/auth"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

func TestHostBacksUpTheRegistryAndSignInDatabases(t *testing.T) {
	f := newFixture(t)
	signIn, err := auth.Open(t.Context(), filepath.Join(f.dir, "auth.db"), clock.NewFake(t0), auth.Config{})
	if err != nil {
		t.Fatalf("opening the sign-in database: %v", err)
	}
	t.Cleanup(func() { signIn.Close() })
	ag, err := f.reg.CreateAgent(t.Context(), "Agent", "book_calls")
	if err != nil {
		t.Fatalf("registering an agent: %v", err)
	}
	if _, err := f.reg.Suppress(t.Context(), fleetclient.Suppression{AgentID: ag.ID, Kind: "email",
		Value: "stop@example.com", Reason: "unsubscribe"}); err != nil {
		t.Fatalf("Suppress: %v", err)
	}
	dir := filepath.Join(f.dir, "backups")
	list := filepath.Join(dir, "do-not-contact.csv")

	// The daily pass runs first when the host starts.
	f.run()
	eventually(t, "the do-not-contact list", func() bool { _, err := os.Stat(list); return err == nil })

	for _, pattern := range []string{"outreach-*.db", "auth-*.db"} {
		if got, _ := filepath.Glob(filepath.Join(dir, pattern)); len(got) != 1 {
			t.Errorf("%s in backups: %v, want one", pattern, got)
		}
	}
	info, err := os.Stat(list)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("do-not-contact.csv: %v %v, want mode 600", info, err)
	}
	body, err := os.ReadFile(list)
	if err != nil {
		t.Fatalf("reading do-not-contact.csv: %v", err)
	}
	if !strings.Contains(string(body), "email,stop@example.com,unsubscribe,") {
		t.Errorf("do-not-contact.csv is\n%s\nwant the entry", body)
	}
}
