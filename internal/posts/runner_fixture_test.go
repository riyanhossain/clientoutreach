package posts_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/postiz"
	"github.com/riyanhossain/clientoutreach/internal/channel/postiz/postiztest"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/posts"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

const postizKey = "postiz-key-example"

// runEnv is env with a guard and one Postiz publisher per network, each
// network turned on, over a fake Postiz with one account per network.
type runEnv struct {
	*env
	guard    *safety.Guard
	notify   *notify.Notifier
	postiz   *postiztest.Server
	accounts map[string]string // network → its Postiz account id
	pubs     map[string]channel.Publisher
}

func newRunEnv(t *testing.T) *runEnv {
	t.Helper()
	e := newEnv(t)
	n := notify.New(e.db, e.clock, notify.WithRunner(func(string, ...string) error { return nil }))
	r := &runEnv{env: e, guard: safety.New(e.db, e.settings, e.log, n, e.clock), notify: n,
		postiz: postiztest.New(t), accounts: map[string]string{}, pubs: map[string]channel.Publisher{}}
	sec, err := secrets.Open(t.TempDir())
	if err != nil {
		t.Fatalf("secrets.Open: %v", err)
	}
	if err := sec.Set("postiz_key", postizKey); err != nil {
		t.Fatalf("setting postiz_key: %v", err)
	}
	hc := &http.Client{Timeout: 5 * time.Second}
	for _, net := range settings.SocialNetworks() {
		r.accounts[net] = r.postiz.AddAccount(postizKey, net, "Example on "+net)
		r.pubs[net] = postiz.New(r.postiz.URL, sec, net, hc, e.clock)
		if err := r.guard.ResumeChannel(t.Context(), net); err != nil {
			t.Fatalf("turning on %s: %v", net, err)
		}
	}
	return r
}

// tick runs one posts.tick over r's publishers as they are now.
func (r *runEnv) tick(t *testing.T) {
	t.Helper()
	runner := posts.NewRunner(r.posts, r.guard, r.pubs, r.settings, r.log, r.clock)
	if err := runner.Tick(t.Context()); err != nil {
		t.Fatalf("Tick: %v", err)
	}
}

// approved stores body as a post approved by the owner, scheduled at at on
// networks, and returns its id.
func (r *runEnv) approved(t *testing.T, body string, at time.Time, networks ...string) int64 {
	t.Helper()
	weekOf, err := r.posts.WeekOf(t.Context(), at)
	if err != nil {
		t.Fatalf("WeekOf: %v", err)
	}
	p, _ := r.insertOne(t, weekOf, draftPost(body, at, networks...))
	if err := r.posts.Approve(t.Context(), p.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	return p.ID
}

// statuses returns post id's status and its targets' statuses by network.
func (r *runEnv) statuses(t *testing.T, id int64) (string, map[string]string) {
	t.Helper()
	p, targets, err := r.posts.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	byNetwork := map[string]string{}
	for _, tg := range targets {
		byNetwork[tg.Network] = tg.Status
	}
	return p.Status, byNetwork
}

// target returns post id's target on network.
func (r *runEnv) target(t *testing.T, id int64, network string) posts.Target {
	t.Helper()
	_, targets, err := r.posts.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	for _, tg := range targets {
		if tg.Network == network {
			return tg
		}
	}
	t.Fatalf("post %d has no %s target", id, network)
	return posts.Target{}
}

// created returns "network: content" for every create-post call the fake
// Postiz received, in order.
func (r *runEnv) created() []string {
	var out []string
	for _, c := range r.postiz.Created() {
		out = append(out, c.SettingsType+": "+c.Content)
	}
	return out
}

// listed counts the posts the fake Postiz holds with a publish date from
// start to end, as Postiz's own list call reports them.
func (r *runEnv) listed(t *testing.T, start, end time.Time) int {
	t.Helper()
	q := url.Values{"startDate": {start.UTC().Format(time.RFC3339)}, "endDate": {end.UTC().Format(time.RFC3339)}}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, r.postiz.URL+"/posts?"+q.Encode(), nil)
	if err != nil {
		t.Fatalf("building list request: %v", err)
	}
	req.Header.Set("Authorization", postizKey)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("listing posts: %v", err)
	}
	defer res.Body.Close()
	var body struct {
		Posts []json.RawMessage `json:"posts"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatalf("decoding posts: %v", err)
	}
	return len(body.Posts)
}

// alerts counts the stored alerts of kind k.
func (r *runEnv) alerts(t *testing.T, k notify.Kind) int {
	t.Helper()
	all, err := r.notify.List(t.Context(), false)
	if err != nil {
		t.Fatalf("notify.List: %v", err)
	}
	n := 0
	for _, a := range all {
		if a.Kind == k {
			n++
		}
	}
	return n
}

// beforePublish runs fn, then publishes through the wrapped Publisher.
type beforePublish struct {
	channel.Publisher
	fn func()
}

func (b beforePublish) Publish(ctx context.Context, p channel.Post) (string, error) {
	b.fn()
	return b.Publisher.Publish(ctx, p)
}
