package web_test

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
	"github.com/riyanhossain/clientoutreach/internal/web"
)

// screenFixture is a dashboard with every package the Overview and Leads
// screens read, over one test database.
type screenFixture struct {
	fixture
	leads    *leads.Service
	guard    *safety.Guard
	notifier *notify.Notifier
	messages *message.Store
}

func newScreenFixture(t *testing.T) screenFixture {
	t.Helper()
	db := storetest.New(t)
	clk := clock.NewFake(t0)
	st := settings.New(db)
	utc := settings.WorkingHours{Timezone: "UTC", StartHour: 9, EndHour: 17, Weekdays: []time.Weekday{1, 2, 3, 4, 5}}
	if err := st.Set(t.Context(), "working_hours", utc); err != nil {
		t.Fatalf("setting working hours: %v", err)
	}
	log := actionlog.New(db, clk)
	n := notify.New(db, clk, notify.WithRunner(func(string, ...string) error { return nil }))
	f := screenFixture{
		leads:    leads.New(db, log, clk),
		guard:    safety.New(db, st, log, n, clk),
		notifier: n,
		messages: message.New(db, clk),
	}
	q := jobs.New(db, clk, log)
	srv := httptest.NewServer(web.New(web.Deps{DB: db, Settings: st, Log: log, Jobs: q, Clock: clk,
		Leads: f.leads, Guard: f.guard, Approvals: approval.New(db, st, log, clk), Notifier: n, Messages: f.messages,
	}).Handler())
	t.Cleanup(srv.Close)
	f.fixture = fixture{db: db, clk: clk, settings: st, log: log, jobs: q, srv: srv}
	return f
}

// addLead stores a lead found by hand at the clock's current time.
func (f screenFixture) addLead(t *testing.T, n leads.NewLead) leads.Lead {
	t.Helper()
	if n.Kind == "" {
		n.Kind = "business"
	}
	if n.Source == "" {
		n.Source, n.SourceRef = "test", strings.ToLower(n.Name)
	}
	l, _, err := f.leads.Upsert(t.Context(), n)
	if err != nil {
		t.Fatalf("adding lead %q: %v", n.Name, err)
	}
	return l
}

func (f screenFixture) record(t *testing.T, e actionlog.Entry) {
	t.Helper()
	if _, err := f.log.Record(t.Context(), e); err != nil {
		t.Fatalf("recording %s: %v", e.Type, err)
	}
}

func (f screenFixture) addMessage(t *testing.T, m message.Message) int64 {
	t.Helper()
	if m.Channel == "" {
		m.Channel = "email"
	}
	id, err := f.messages.Insert(t.Context(), m)
	if err != nil {
		t.Fatalf("inserting message: %v", err)
	}
	return id
}

func (f screenFixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := f.db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

// addLedger records a send intent at intentAt, failed when failed is true.
func (f screenFixture) addLedger(t *testing.T, messageID int64, action string, intentAt time.Time, failed bool) {
	t.Helper()
	var failedAt any
	if failed {
		failedAt = store.Ms(intentAt)
	}
	f.exec(t, `INSERT INTO send_ledger (message_id, channel, action, to_addr, intent_at, failed_at, external_id, fail_reason)
		VALUES (?, 'email', ?, 'info@example.com', ?, ?, '', '')`, messageID, action, store.Ms(intentAt), failedAt)
}

// postForm sends form as a same-origin POST and returns the response
// without following a redirect.
func (f screenFixture) postForm(t *testing.T, path string, form url.Values) *http.Response {
	t.Helper()
	return f.send(t, path, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
}

// postFile uploads content as the "file" field of a multipart form.
func (f screenFixture) postFile(t *testing.T, path string, content []byte) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	w, err := mw.CreateFormFile("file", "leads.csv")
	if err != nil {
		t.Fatalf("building upload: %v", err)
	}
	if _, err := w.Write(content); err != nil {
		t.Fatalf("building upload: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("building upload: %v", err)
	}
	return f.send(t, path, mw.FormDataContentType(), &buf)
}

func (f screenFixture) send(t *testing.T, path, contentType string, body io.Reader) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, f.srv.URL+path, body)
	if err != nil {
		t.Fatalf("building POST %s: %v", path, err)
	}
	req.Header = f.sameOrigin(path)
	req.Header.Set("Content-Type", contentType)
	client := f.srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// links returns the text inside every link to href, one per line, or fails
// when there is none.
func links(t *testing.T, body, href string) string {
	t.Helper()
	ms := regexp.MustCompile(`(?s)<a href="`+regexp.QuoteMeta(href)+`"[^>]*>(.*?)</a>`).FindAllStringSubmatch(body, -1)
	if ms == nil {
		t.Fatalf("no link to %s in:\n%s", href, body)
	}
	var texts []string
	for _, m := range ms {
		texts = append(texts, m[1])
	}
	return strings.Join(texts, "\n")
}

func leadPath(id int64) string { return fmt.Sprintf("/leads/%d", id) }
