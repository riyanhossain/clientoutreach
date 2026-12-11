package publish_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet/publish"
)

func TestSettingsFileKeepsTheOtherNetwork(t *testing.T) {
	clk := clock.NewFake(baseTime)
	st, _ := openTestStore(t, clk)
	dk := newFakeDocker(allContainers("exited")...)
	dir := t.TempDir()

	_, hc := mastodonFake(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"client_id":"masto-id-1","client_secret":"masto-sec$1'with\"quotes"}`)
	}))
	svc := publish.New(dk, dir, "http://postiz:5000", "http://localhost:7809", hc, st, clk)

	if err := svc.SetNetwork(t.Context(), publish.Network{
		Name:   "mastodon",
		Server: "https://mastodon.example.com",
	}); err != nil {
		t.Fatalf("SetNetwork(mastodon): %v", err)
	}
	if calls := dk.recordedCalls(); len(calls) != 0 {
		t.Errorf("Docker calls while off = %v, want none", calls)
	}

	linkedinTime := baseTime.Add(24 * time.Hour)
	clk.Advance(24 * time.Hour)
	if err := svc.SetNetwork(t.Context(), publish.Network{
		Name:         "linkedin",
		ClientID:     "li-id-42",
		ClientSecret: "li-sec$42'special;chars",
	}); err != nil {
		t.Fatalf("SetNetwork(linkedin): %v", err)
	}

	// Reopen a fresh Service to verify persistence across fleet restarts.
	svc2 := publish.New(dk, dir, "http://postiz:5000", "http://localhost:7809", hc, st, clk)
	got, err := svc2.State(t.Context())
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	byName := map[string]publish.NetworkState{}
	for _, n := range got.Networks {
		byName[n.Name] = n
	}
	if m := byName["mastodon"]; !m.Set || m.Server != "https://mastodon.example.com" || !m.SetAt.Equal(baseTime) {
		t.Errorf("mastodon state after linkedin update = %+v, want kept from %v", m, baseTime)
	}
	if l := byName["linkedin"]; !l.Set || l.Server != "" || !l.SetAt.Equal(linkedinTime) {
		t.Errorf("linkedin state = %+v, want set at %v", l, linkedinTime)
	}

	// Verify POSIX sh sources postiz.env cleanly with all 5 variables exact
	// (matching Postiz's entrypoint in docker-compose.yml).
	envPath := filepath.Join(dir, "postiz.env")
	out, err := exec.Command("/bin/sh", "-c",
		`set -a; . "$1"; set +a; printf '%s\n%s\n%s\n%s\n%s' "$MASTODON_URL" "$MASTODON_CLIENT_ID" "$MASTODON_CLIENT_SECRET" "$LINKEDIN_CLIENT_ID" "$LINKEDIN_CLIENT_SECRET"`,
		"--", envPath).CombinedOutput()
	if err != nil {
		t.Fatalf("sh sourcing postiz.env failed: %v\n%s", err, out)
	}
	wantLines := strings.Join([]string{
		"https://mastodon.example.com",
		"masto-id-1",
		`masto-sec$1'with"quotes`,
		"li-id-42",
		`li-sec$42'special;chars`,
	}, "\n")
	if string(out) != wantLines {
		t.Errorf("sourced env =\n%q\nwant\n%q", string(out), wantLines)
	}

	// Updating Mastodon again keeps LinkedIn intact.
	clk.Advance(time.Hour)
	if err := svc2.SetNetwork(t.Context(), publish.Network{
		Name:         "mastodon",
		Server:       "https://social.example.org",
		ClientID:     "masto-id-2",
		ClientSecret: "masto-sec-2",
	}); err != nil {
		t.Fatalf("SetNetwork(mastodon update): %v", err)
	}
	out2, err := exec.Command("/bin/sh", "-c",
		`set -a; . "$1"; set +a; printf '%s\n%s\n%s\n%s\n%s' "$MASTODON_URL" "$MASTODON_CLIENT_ID" "$MASTODON_CLIENT_SECRET" "$LINKEDIN_CLIENT_ID" "$LINKEDIN_CLIENT_SECRET"`,
		"--", envPath).CombinedOutput()
	if err != nil {
		t.Fatalf("sh sourcing updated postiz.env failed: %v\n%s", err, out2)
	}
	wantLines2 := strings.Join([]string{
		"https://social.example.org",
		"masto-id-2",
		"masto-sec-2",
		"li-id-42",
		`li-sec$42'special;chars`,
	}, "\n")
	if string(out2) != wantLines2 {
		t.Errorf("updated sourced env =\n%q\nwant\n%q", string(out2), wantLines2)
	}
}

func TestNetworkSecretsNeverInFleetDBOrEvents(t *testing.T) {
	clk := clock.NewFake(baseTime)
	st, dbPath := openTestStore(t, clk)
	dk := newFakeDocker(allContainers("running")...)
	dir := t.TempDir()

	const (
		mastoID     = "SUPER_SECRET_MASTODON_CLIENT_ID_999"
		mastoSecret = "SUPER_SECRET_MASTODON_CLIENT_SECRET_999"
		liID        = "SUPER_SECRET_LINKEDIN_CLIENT_ID_888"
		liSecret    = "SUPER_SECRET_LINKEDIN_CLIENT_SECRET_888"
	)

	_, hc := mastodonFake(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"client_id":%q,"client_secret":%q}`, mastoID, mastoSecret)
	}))
	svc := publish.New(dk, dir, "http://postiz:5000", "http://localhost:7809", hc, st, clk)

	if err := svc.SetNetwork(t.Context(), publish.Network{
		Name:   "mastodon",
		Server: "https://mastodon.example.com",
	}); err != nil {
		t.Fatalf("SetNetwork(mastodon): %v", err)
	}
	if err := svc.SetNetwork(t.Context(), publish.Network{
		Name:         "linkedin",
		ClientID:     liID,
		ClientSecret: liSecret,
	}); err != nil {
		t.Fatalf("SetNetwork(linkedin): %v", err)
	}

	got, err := svc.State(t.Context())
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	stateJSON, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("json.Marshal(State): %v", err)
	}

	evs := readEvents(t, dbPath)
	if len(evs) != 2 {
		t.Fatalf("events = %+v, want 2 network_set events", evs)
	}
	if evs[0].detail != `{"network":"mastodon"}` || evs[1].detail != `{"network":"linkedin"}` {
		t.Errorf("event details = %q, %q; want only network name", evs[0].detail, evs[1].detail)
	}

	errBadLI := svc.SetNetwork(t.Context(), publish.Network{
		Name:         "linkedin",
		ClientID:     liID + "\nBAD",
		ClientSecret: liSecret,
	})
	if errBadLI == nil {
		t.Fatal("SetNetwork accepted newline in LinkedIn ClientID")
	}

	_, hcMalformed := mastodonFake(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"client_id":%q,"client_secret":%q`, mastoID, mastoSecret)
	}))
	svcMalformed := publish.New(dk, dir, "http://postiz:5000", "http://localhost:7809", hcMalformed, st, clk)
	errMalformed := svcMalformed.SetNetwork(t.Context(), publish.Network{
		Name:   "mastodon",
		Server: "https://mastodon.example.com",
	})
	if errMalformed == nil {
		t.Fatal("SetNetwork accepted malformed Mastodon response")
	}

	// Close store so WAL flushes into fleet.db before scanning raw database bytes.
	if err := st.Close(); err != nil {
		t.Fatalf("st.Close: %v", err)
	}
	dbBytes, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read fleet.db: %v", err)
	}

	for _, secret := range []string{mastoID, mastoSecret, liID, liSecret} {
		if strings.Contains(string(stateJSON), secret) {
			t.Errorf("State leaked secret %q", secret)
		}
		if strings.Contains(string(dbBytes), secret) {
			t.Errorf("fleet.db leaked secret %q", secret)
		}
		if strings.Contains(errBadLI.Error(), secret) {
			t.Errorf("validation error leaked secret %q: %v", secret, errBadLI)
		}
		if strings.Contains(errMalformed.Error(), secret) {
			t.Errorf("malformed response error leaked secret %q: %v", secret, errMalformed)
		}
	}
}

func TestSetNetworkRefusesInvalidInputs(t *testing.T) {
	clk := clock.NewFake(baseTime)
	st, _ := openTestStore(t, clk)
	dk := newFakeDocker(allContainers("exited")...)
	svc := publish.New(dk, t.TempDir(), "http://postiz:5000", "http://localhost:7809", &http.Client{}, st, clk)

	cases := []struct {
		name string
		net  publish.Network
	}{
		{"unknown network", publish.Network{Name: "bluesky", ClientID: "a", ClientSecret: "b"}},
		{"empty network", publish.Network{Name: "", ClientID: "a", ClientSecret: "b"}},
		{"linkedin empty id", publish.Network{Name: "linkedin", ClientID: "", ClientSecret: "b"}},
		{"linkedin empty secret", publish.Network{Name: "linkedin", ClientID: "a", ClientSecret: "   "}},
		{"mastodon id without secret", publish.Network{Name: "mastodon", Server: "https://mastodon.example.com", ClientID: "a", ClientSecret: ""}},
		{"mastodon secret without id", publish.Network{Name: "mastodon", Server: "https://mastodon.example.com", ClientID: "", ClientSecret: "b"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := svc.SetNetwork(t.Context(), tc.net); err == nil {
				t.Errorf("SetNetwork(%+v) succeeded, want error", tc.net)
			}
		})
	}
}
