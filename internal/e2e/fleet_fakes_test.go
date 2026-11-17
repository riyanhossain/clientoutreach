package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// network resolves the Compose names the fleet dials: the Docker proxy, and
// bot-N:7878 while bot-N's container runs. A stopped bot refuses the
// connection, as a stopped container does.
type network struct {
	engine *engine
	mu     sync.Mutex
	addrs  map[string]string // Compose name and port → loopback address
}

func (n *network) add(name, addr string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.addrs[name] = addr
}

func (n *network) client() *http.Client {
	var d net.Dialer
	// No kept connections, so a stopped container is never reached.
	return &http.Client{Transport: &http.Transport{DisableKeepAlives: true,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			n.mu.Lock()
			real, ok := n.addrs[addr]
			n.mu.Unlock()
			if container, isBot := strings.CutSuffix(addr, ":7878"); isBot && n.engine.state(container) != "running" {
				ok = false
			}
			if !ok {
				return nil, fmt.Errorf("dial %s: connection refused", addr)
			}
			return d.DialContext(ctx, network, real)
		}}}
}

// engine plays the Docker Engine API for the fleet's container and the
// five bots'. Each running container answers stats with its cpu (tenths of
// a percent) and memory.
type engine struct {
	mu     sync.Mutex
	states map[string]string
	cpu    map[string]int
	mem    map[string]int64
	calls  []string // "start bot-3", in order
}

func newEngine() *engine {
	e := &engine{states: map[string]string{"fleet": "running"}, cpu: map[string]int{}, mem: map[string]int64{}}
	for slot := 1; slot <= 5; slot++ {
		e.states[fmt.Sprintf("bot-%d", slot)] = "exited"
	}
	return e
}

func (e *engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1.44/containers/json", e.list)
	mux.HandleFunc("GET /v1.44/containers/{name}/json", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"State": {"StartedAt": "2026-11-16T06:00:00Z"}}`)
	})
	mux.HandleFunc("GET /v1.44/containers/{name}/stats", e.stats)
	mux.HandleFunc("POST /v1.44/containers/{name}/{action}", e.control)
	mux.ServeHTTP(w, r)
}

func (e *engine) list(w http.ResponseWriter, _ *http.Request) {
	e.mu.Lock()
	defer e.mu.Unlock()
	type container struct {
		Names  []string
		State  string
		Labels map[string]string
	}
	var out []container
	for name, state := range e.states {
		labels := map[string]string{"outreach.role": "fleet"}
		if slot, ok := strings.CutPrefix(name, "bot-"); ok {
			labels = map[string]string{"outreach.role": "bot", "outreach.slot": slot}
		}
		out = append(out, container{Names: []string{"/" + name}, State: state, Labels: labels})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Names[0] < out[j].Names[0] })
	_ = json.NewEncoder(w).Encode(out)
}

func (e *engine) stats(w http.ResponseWriter, r *http.Request) {
	e.mu.Lock()
	name := r.PathValue("name")
	cpu, mem := e.cpu[name], e.mem[name]
	e.mu.Unlock()
	fmt.Fprintf(w, `{"read": "2026-11-16T09:00:00Z",
		"cpu_stats": {"cpu_usage": {"total_usage": %d}, "system_cpu_usage": 2000, "online_cpus": 1},
		"precpu_stats": {"cpu_usage": {"total_usage": 0}, "system_cpu_usage": 1000, "online_cpus": 1},
		"memory_stats": {"usage": %d}}`, cpu, mem)
}

func (e *engine) control(w http.ResponseWriter, r *http.Request) {
	name, action := r.PathValue("name"), r.PathValue("action")
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls = append(e.calls, action+" "+name)
	switch action {
	case "start", "restart":
		e.states[name] = "running"
	case "stop":
		e.states[name] = "exited"
	}
	w.WriteHeader(http.StatusNoContent)
}

func (e *engine) set(name, state string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.states[name] = state
}

func (e *engine) controlCalls() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.calls...)
}

func (e *engine) state(name string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.states[name]
}

// reading sets what name's stats answer: cpu in tenths of a percent.
func (e *engine) reading(name string, cpu int, memBytes int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cpu[name], e.mem[name] = cpu, memBytes
}

// fleetAPI is the fleet's internal API with two things added for the
// suite: a switch that stops it, and the log of every check it answered.
type fleetAPI struct {
	next http.Handler

	mu      sync.Mutex
	down    bool
	answers []checkAnswer
}

// checkAnswer is one answered POST /api/v1/check.
type checkAnswer struct {
	Slot    int
	To      string
	Allowed bool
	Reason  string
}

func (f *fleetAPI) setDown(down bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down = down
}

func (f *fleetAPI) checks() []checkAnswer {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]checkAnswer(nil), f.answers...)
}

func (f *fleetAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	down := f.down
	f.mu.Unlock()
	if down {
		// A stopped service accepts nothing: the bot sees the connection close.
		if conn, _, err := http.NewResponseController(w).Hijack(); err == nil {
			conn.Close()
		}
		return
	}
	if r.URL.Path != "/api/v1/check" {
		f.next.ServeHTTP(w, r)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "reading the body", http.StatusBadRequest)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	rec := httptest.NewRecorder()
	f.next.ServeHTTP(rec, r)
	var req fleetclient.CheckRequest
	var res fleetclient.CheckResult
	if rec.Code == http.StatusOK && json.Unmarshal(body, &req) == nil && json.Unmarshal(rec.Body.Bytes(), &res) == nil {
		f.mu.Lock()
		f.answers = append(f.answers, checkAnswer{Slot: req.Slot, To: req.To, Allowed: res.Allowed, Reason: res.Reason})
		f.mu.Unlock()
	}
	for k, v := range rec.Header() {
		w.Header()[k] = v
	}
	w.WriteHeader(rec.Code)
	_, _ = w.Write(rec.Body.Bytes())
}

// serveModel is a model provider speaking the chat-completions interface.
// It answers each of botModels' tasks as the version 1 suite's fakes do,
// anything else (a connection test) with "OK", and reports a small usage
// and cost, so every bot has tokens and spend to show.
func serveModel(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer "+modelKey {
		http.Error(w, `{"error": {"message": "unknown key"}}`, http.StatusUnauthorized)
		return
	}
	var req struct{ Model string }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error": {"message": "bad request"}}`, http.StatusBadRequest)
		return
	}
	text := map[string]string{"example/score": scoreReply, "example/draft": draftReply,
		"example/classify": interestedReply, "example/reply": replyDraft}[req.Model]
	if text == "" {
		text = "OK"
	}
	reply := map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": text}}},
		"usage": map[string]any{"prompt_tokens": 40, "completion_tokens": 10, "cost": 0.01}}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(reply)
}
