package e2e

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
)

func TestCreateBotAndPauseAll(t *testing.T) {
	fh := newFleetHarness(t)
	fh.addInstance(1, t.TempDir(), brightSmile)
	fh.addInstance(2, t.TempDir(), gentleCare)
	bot3 := fh.addInstance(3, t.TempDir())
	fh.prepare()
	bot1, bot2 := fh.createBot("Dentists east"), fh.createBot("Dentists west")
	fh.findAndDraft(bot1, bot2)
	bot1.approveAll()
	bot2.approveAll()

	resp := fh.post("/bots", newBotForm("Dentists north"))
	if slot, ok := createdSlot(resp); !ok || slot != 3 {
		t.Fatalf("creating a third bot answered %s to %q, want slot 3", resp.Status, resp.Header.Get("Location"))
	}
	if !slices.Contains(fh.engine.controlCalls(), "start bot-3") {
		t.Errorf("Docker calls = %v, want bot-3 started", fh.engine.controlCalls())
	}
	if name, err := bot3.settings().BotName(fh.ctx); err != nil || name != "Dentists north" {
		t.Errorf("bot 3's name = %q, %v; want it configured as Dentists north", name, err)
	}
	fh.fleet.Refresh(fh.ctx)
	if page := fh.body(fh.get("/")); len(botRows(page)) != 3 || !strings.Contains(page, "Dentists north") {
		t.Errorf("the fleet screen does not show the three bots with Dentists north")
	}

	if resp := fh.post("/pause-all", url.Values{"back": {"/"}}); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("Pause all sending answered %s", resp.Status)
	}
	fh.advanceDays(2)
	for _, b := range []*bot{bot1, bot2, bot3} {
		if paused, err := b.settings().Paused(fh.ctx); err != nil || !paused {
			t.Errorf("bot %d paused = %v, %v; want paused", b.slot, paused, err)
		}
		if n := b.sentCount(); n != 0 {
			t.Errorf("bot %d sent %d messages while paused", b.slot, n)
		}
	}
	if resp := fh.post("/resume-all", url.Values{"back": {"/"}}); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("Resume all sending answered %s", resp.Status)
	}
	fh.runUntilSent(bot1, 1)
	fh.runUntilSent(bot2, 1)
}

func TestFirstRunProducesAConnectedBotWithoutLeakingSecrets(t *testing.T) {
	logs := captureLogs(t)
	fh := newFleetHarness(t)
	b := fh.addInstance(1, t.TempDir()) // Compose starts a fresh bot-1 beside the fleet
	fh.prepare()

	if resp := fh.get("/"); resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/welcome" {
		t.Fatalf("GET / on an empty fleet answered %s to %q, want /welcome", resp.Status, resp.Header.Get("Location"))
	}
	job := newBotForm("Clinic websites")
	steps := []struct {
		path string
		form url.Values
		next string
	}{
		{"/welcome/2", job, "/welcome?slot=1&step=3"},
		{"/welcome/3", url.Values{"slot": {"1"}, "provider": {"other"}, "base_url": {fh.provider.URL + "/v1"},
			"model_sort": {"example/score"}, "model_write": {"example/draft"}, "key": {modelKey}}, "/welcome?slot=1&step=4"},
		{"/welcome/4", url.Values{"slot": {"1"}, "way": {"other"}, "address": {b.mail.Config.Address},
			"login": {b.mail.Config.Login}, "password": {b.mail.Config.AppPassword},
			"imap_addr": {b.mail.Config.IMAPAddr}, "smtp_addr": {b.mail.Config.SMTPAddr}}, "/welcome?slot=1&step=5"},
	}
	for _, s := range steps {
		resp := fh.post(s.path, s.form)
		if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != s.next {
			t.Fatalf("POST %s answered %s to %q, want %s:\n%s", s.path, resp.Status, resp.Header.Get("Location"), s.next, fh.body(resp))
		}
	}
	if sum := fh.summaryOf(1); !sum.Setup.Model || !sum.Setup.Sender {
		t.Errorf("bot 1's summary Setup = %+v, want both a model and a sender", sum.Setup)
	}
	fh.get("/")

	for _, secret := range []string{modelKey, b.mail.Config.AppPassword} {
		files, err := filepath.Glob(filepath.Join(fh.dataDir, "fleet.db*"))
		fh.check(err, "listing fleet.db's files")
		for _, f := range files {
			data, err := os.ReadFile(f)
			fh.check(err, "reading "+f)
			if bytes.Contains(data, []byte(secret)) {
				t.Errorf("%s holds a secret", filepath.Base(f))
			}
		}
		if strings.Contains(logs.String(), secret) {
			t.Error("the logs hold a secret")
		}
		for _, r := range fh.responses {
			if strings.Contains(r, secret) {
				t.Errorf("a screen's answer holds a secret:\n%s", r)
			}
		}
	}
}

func TestVersionOneDataJoinsTheFleet(t *testing.T) {
	entries := []safety.Suppression{{Kind: "email", Value: "former-client@example.org", Reason: "manual"},
		{Kind: "domain", Value: "competitor.example.org", Reason: "manual"},
		{Kind: "email", Value: "no-thanks@example.net", Reason: "manual"}}
	dir := versionOneData(t, entries)

	fh := newFleetHarness(t)
	fh.addInstance(1, dir)
	fh.prepare()
	fh.runOnce() // fleet.sync runs as the bot starts

	slots, err := fh.fleet.Snapshot(fh.ctx)
	fh.check(err, "reading the fleet")
	if len(slots) != 1 || slots[0].Bot.Slot != 1 {
		t.Fatalf("the fleet's bots = %+v, want version 1's bot in slot 1", slots)
	}
	for _, to := range []string{"former-client@example.org", "hello@competitor.example.org", "no-thanks@example.net"} {
		res, err := fh.asBot(2).Check(fh.ctx, fleetclient.CheckRequest{To: to})
		if err != nil || res.Reason != "suppressed" {
			t.Errorf("the fleet's answer for %s = %+v, %v; want suppressed", to, res, err)
		}
	}
}

func TestEveryFleetSendWasAllowedByTheFleet(t *testing.T) {
	fh, bot1, bot2 := newFleet(t, []business{brightSmile}, []business{gentleCare})
	fh.findAndDraft(bot1, bot2)
	bot1.approveAll()
	bot2.approveAll()
	sent := fh.runUntilSent(bot1, 1)
	bot1.mail.Deliver(replyTo(bot1.harness, sent[0], brightSmile, "Yes, this sounds useful. Could we talk next week?"))
	fh.advance(tick)
	bot1.approveAll() // the answer to the reply
	fh.runUntilSent(bot1, 2)
	fh.runUntilSent(bot2, 1)

	allowed := map[string]int{}
	for _, c := range fh.api.checks() {
		if c.Allowed {
			allowed[fmt.Sprint(c.Slot, c.To)]++
		}
	}
	for _, b := range []*bot{bot1, bot2} {
		for _, raw := range b.mail.Sent() {
			for _, to := range raw.To {
				key := fmt.Sprint(b.slot, to)
				if allowed[key] == 0 {
					t.Errorf("bot %d sent to %s without an allowed answer from the fleet for it", b.slot, to)
				}
				allowed[key]--
			}
		}
	}
}

func TestBotsAreStrangers(t *testing.T) {
	fh, _, bot2 := newFleet(t, nil, nil)
	if resp := fh.botAPI(2, "/fleet/v1/summary", botToken(1)); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("bot 2's summary with bot 1's token answered %s, want 401", resp.Status)
	}
	stranger := "stranger@example.org"
	body := strings.NewReader(fmt.Sprintf(`{"Slot": 2, "Kind": "email", "Value": %q, "Reason": "manual"}`, stranger))
	req, err := http.NewRequestWithContext(fh.ctx, http.MethodPost, fh.apiURL+"/api/v1/suppressions", body)
	fh.check(err, "building a request")
	req.Header.Set("Authorization", "Bearer "+botToken(1))
	resp, err := http.DefaultClient.Do(req)
	fh.check(err, "calling the fleet")
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("bot 1's suppression in slot 2's name answered %s, want 403", resp.Status)
	}
	if res, err := fh.asBot(2).Check(fh.ctx, fleetclient.CheckRequest{To: stranger}); err != nil || !res.Allowed {
		t.Errorf("after the refused call, the fleet's answer for %s = %+v, %v; want allowed", stranger, res, err)
	}

	for _, port := range []int{7878, 7802} {
		if resp := fh.do(http.MethodGet, port, "/", nil, false); resp.StatusCode != http.StatusForbidden {
			t.Errorf("port %d without the owner's cookie answered %s, want 403", port, resp.Status)
		}
	}
	resp = fh.do(http.MethodGet, 7802, "/", nil, true)
	if page := fh.body(resp); resp.StatusCode != http.StatusOK || !strings.Contains(page, "Dentists west") {
		t.Errorf("bot 2's dashboard through the fleet answered %s, want bot 2's own page", resp.Status)
	}
	bot2.mu.Lock()
	defer bot2.mu.Unlock()
	if want := []string{"outreach_owner=" + botKey(2)}; len(bot2.cookies) == 0 || slices.ContainsFunc(bot2.cookies,
		func(c string) bool { return !slices.Equal([]string{c}, want) }) {
		t.Errorf("bot 2's dashboard received cookies %q, want only its own key", bot2.cookies)
	}
}

// findAndDraft creates the Springfield campaign on each bot's dashboard and
// runs the queues until their businesses are found and drafted: the daily
// search runs on a bot's first run, else a day later, then the hourly
// enrolment drafts.
// versionOneData is a version 1 data directory, made by a bot running
// alone: a database holding entries on its do-not-contact list, and a
// secrets file with a mailbox, so it reports itself set up.
func versionOneData(t *testing.T, entries []safety.Suppression) string {
	t.Helper()
	for _, v := range []string{"OUTREACH_FLEET_URL", "OUTREACH_FLEET_TOKEN", "OUTREACH_BOT_SLOT", "OUTREACH_OWNER_KEY"} {
		t.Setenv(v, "")
	}
	dir := t.TempDir()
	mail := emailtest.NewServers(t)
	secrets := fmt.Sprintf("EMAIL_ADDRESS=%s\nEMAIL_LOGIN=%s\nEMAIL_APP_PASSWORD=%s\n",
		mail.Config.Address, mail.Config.Login, mail.Config.AppPassword)
	if err := os.WriteFile(filepath.Join(dir, "secrets.env"), []byte(secrets), 0o600); err != nil {
		t.Fatalf("writing the secrets file: %v", err)
	}
	h := &harness{t: t, ctx: t.Context(), clock: clock.NewFake(start),
		cfg: config.Config{DataDir: dir, DBPath: filepath.Join(dir, "outreach.db"), SecretsPath: filepath.Join(dir, "secrets.env")}}
	h.opts = app.Options{Clock: h.clock, Notify: []notify.Option{notify.WithRunner(noDesktop)}}
	h.build()
	for _, e := range entries {
		h.check(h.app.Guard().Suppress(h.ctx, e), "adding a do-not-contact entry")
	}
	h.check(h.app.Close(), "closing the version 1 bot")
	return dir
}

// captureLogs sends the default logger to a buffer until the test ends.
func captureLogs(t *testing.T) *syncBuffer {
	var buf syncBuffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

// syncBuffer is a buffer the servers' goroutines may log to at once.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

var (
	rowRe  = regexp.MustCompile(`(?s)<tr[^>]*><td class="id"><a href="/bots/(\d)">.*?</tr>`)
	cellRe = regexp.MustCompile(`(?s)<td[^>]*>(.*?)</td>`)
	tagRe  = regexp.MustCompile(`<[^>]*>`)
	kpiRe  = regexp.MustCompile(`<div class="k">([^<]*)</div><div class="v[^"]*">(.*?)</div>`)
)

// text is an HTML fragment's text, tags as spaces, spaces collapsed.
func text(fragment string) string {
	return strings.Join(strings.Fields(tagRe.ReplaceAllString(fragment, " ")), " ")
}

// botRows maps each bot's row on the fleet screen by slot.
func botRows(page string) map[string]string {
	rows := map[string]string{}
	for _, m := range rowRe.FindAllStringSubmatch(page, -1) {
		rows[m[1]] = m[0]
	}
	return rows
}

// botRow is the text of each cell of bot slot's row on the fleet screen.
func botRow(t *testing.T, page string, slot int) []string {
	t.Helper()
	row, ok := botRows(page)[fmt.Sprint(slot)]
	if !ok {
		t.Fatalf("the fleet screen has no row for bot %d", slot)
	}
	var cells []string
	for _, m := range cellRe.FindAllStringSubmatch(row, -1) {
		cells = append(cells, text(m[1]))
	}
	if len(cells) != 10 {
		t.Fatalf("bot %d's row has %d cells, want 10: %q", slot, len(cells), cells)
	}
	return cells
}

// strip is the fleet's figure strip, label to value.
func strip(page string) map[string]string {
	kpis := map[string]string{}
	for _, m := range kpiRe.FindAllStringSubmatch(page, -1) {
		kpis[m[1]] = text(m[2])
	}
	return kpis
}

// tokenCell is the Tokens today cell for s, for counts under a thousand,
// which the screen writes in full.
func tokenCell(s fleetclient.Summary) string {
	in, out := s.TokensToday.In, s.TokensToday.Out
	if in+out == 0 {
		return "0"
	}
	return fmt.Sprintf("%d %d in, %d out", in+out, in, out)
}

// dollars is millionths of a dollar as the screen writes them.
func dollars(micros int64) string {
	cents := (micros + 5_000) / 10_000
	return fmt.Sprintf("$%d.%02d", cents/100, cents%100)
}
