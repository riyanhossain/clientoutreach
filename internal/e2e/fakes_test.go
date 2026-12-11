package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
)

// Overpass area ids are relation ids plus 3,600,000,000.
const (
	springfieldRelation = 1001
	springfieldArea     = 3_600_000_000 + springfieldRelation
	berlinArea          = 3_600_000_000 + 2002
)

// business is one place in the fake map data. Its website is on host and
// publishes hello@host.
type business struct {
	id   int64
	name string
	host string
	area int64
}

func dentist(id int64, host string) business {
	return business{id: id, name: "Dental practice " + strconv.FormatInt(id, 10), host: host, area: springfieldArea}
}

// address is the contact address the business's website publishes.
func (b business) address() string { return "hello@" + b.host }

// places is a fake Overpass and Nominatim. Nominatim finds every place name
// as the Springfield relation; Overpass lists the businesses in the queried
// area that are on the list at the time.
type places struct {
	mu   sync.Mutex
	list []business
}

var areaRe = regexp.MustCompile(`area\((\d+)\)`)

func (p *places) add(b business) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.list = append(p.list, b)
}

func (p *places) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/search":
		fmt.Fprintf(w, `[{"osm_type":"relation","osm_id":%d}]`, springfieldRelation)
	case "/interpreter":
		m := areaRe.FindStringSubmatch(r.PostFormValue("data"))
		if m == nil {
			http.Error(w, "no area in query", http.StatusBadRequest)
			return
		}
		area, _ := strconv.ParseInt(m[1], 10, 64)
		_ = json.NewEncoder(w).Encode(map[string]any{"elements": p.inArea(area)})
	default:
		http.NotFound(w, r)
	}
}

func (p *places) inArea(area int64) []map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	elements := []map[string]any{}
	for _, b := range p.list {
		if b.area == area {
			elements = append(elements, map[string]any{"type": "node", "id": b.id,
				"tags": map[string]string{"name": b.name, "website": "http://" + b.host + "/", "amenity": "dentist"}})
		}
	}
	return elements
}

// serveSite is every business's website: a home page without a viewport
// meta tag, so the check finds not_mobile, that names the businesses at the
// site's domain, so verification finds them, and publishes hello@ at the
// site's own host.
func (p *places) serveSite(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	var names []string
	p.mu.Lock()
	for _, b := range p.list {
		if strings.TrimPrefix(b.host, "www.") == strings.TrimPrefix(r.Host, "www.") {
			names = append(names, html.EscapeString(b.name))
		}
	}
	p.mu.Unlock()
	host := html.EscapeString(r.Host)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><html><head><title>%s</title></head><body><h1>Welcome to %s</h1>
<p>Book a check-up: <a href="mailto:hello@%s">hello@%s</a></p></body></html>`, host, strings.Join(names, ", "), host, host)
}

// siteClient fetches every host's website from site, whatever the name,
// so the site check runs against the fake without DNS or the network.
func siteClient(site *httptest.Server) *http.Client {
	addr := site.Listener.Addr().String()
	var d net.Dialer
	return &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return d.DialContext(ctx, network, addr)
		},
	}}
}

// models answers each model task from its own fake, so a scenario with
// several leads does not depend on the order their jobs call the model.
// Verification and the fact check share the review task, so a prompt with
// a fake of its own is answered from that.
type models map[llm.Task]*llmtest.Fake

func (m models) Complete(ctx context.Context, r llm.Request) (llm.Response, error) {
	f, ok := m[llm.Task(r.PromptID)]
	if !ok {
		f, ok = m[r.Task]
	}
	if !ok {
		return llm.Response{}, fmt.Errorf("no fake model for task %q", r.Task)
	}
	return f.Complete(ctx, r)
}

const (
	scoreReply = `{"score": 80, "reason": "The site does not fit a phone screen."}`
	draftReply = `{"steps":[
{"step_no":1,"subject":"Your site on phones","body":"Your home page has no mobile layout, so visitors on a phone have to pinch and zoom to read it. I build fast, mobile-friendly websites for small businesses. Would a short call next week be useful?"},
{"step_no":2,"subject":"A quick follow-up","body":"Following up on my note about your site on phones. A layout that fits the screen keeps visitors reading. I am happy to share what I would change first."},
{"step_no":3,"subject":"Closing the loop","body":"I will leave it here. If a mobile-friendly site becomes a priority, just reply and we can talk."}
],"built_on":"not_mobile","missing_facts":[]}`
	interestedReply = `{"class": "interested", "summary": "Wants a call next week."}`
	verifyReply     = `{"verdict": "verified", "reason": "Its site names the practice.", "sources": []}`
	replyDraft      = `{"body": "Thanks for getting back to me. Tuesday works well; I will keep it to twenty minutes.", "missing_facts": []}`
)

// newModels answers up to twenty calls of each task the email motion makes.
func newModels() models {
	n := func(reply string) *llmtest.Fake { return llmtest.NewFake(slices.Repeat([]string{reply}, 20)...) }
	return models{"score": n(scoreReply), "draft": n(draftReply), "classify": n(interestedReply), "reply": n(replyDraft),
		"verify.lead": n(verifyReply)}
}
