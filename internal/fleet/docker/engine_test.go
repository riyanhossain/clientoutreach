package docker_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleet/docker"
)

// engine plays the Docker Engine API from the files in testdata and records
// every request it receives as "METHOD path".
type engine struct {
	mu       sync.Mutex
	requests []string
}

// stats maps a container name to the testdata file its stats request serves.
var stats = map[string]string{
	"bot-1": "stats_running.json",
	"bot-2": "stats_stopped.json",
}

func (e *engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	e.mu.Lock()
	e.requests = append(e.requests, r.Method+" "+r.URL.Path)
	e.mu.Unlock()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1.44/containers/json", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("all") != "1" {
			http.Error(w, `{"message":"want all=1"}`, http.StatusBadRequest)
			return
		}
		serveFile(w, "containers.json")
	})
	mux.HandleFunc("GET /v1.44/containers/{name}/json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"State": {"Status": "running", "StartedAt": "2026-11-16T08:00:00.123Z"}}`))
	})
	mux.HandleFunc("GET /v1.44/containers/{name}/stats", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("stream") != "false" || q.Get("one-shot") == "true" {
			http.Error(w, `{"message":"want stream=false without one-shot"}`, http.StatusBadRequest)
			return
		}
		file, ok := stats[r.PathValue("name")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"No such container"}`))
			return
		}
		serveFile(w, file)
	})
	mux.HandleFunc("POST /v1.44/containers/{name}/{action}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("name") == "fleet" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.ServeHTTP(w, r)
}

func (e *engine) seen() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.requests...)
}

func serveFile(w http.ResponseWriter, name string) {
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

// newClient starts an engine and returns a client for it over tcp://.
func newClient(t *testing.T) (*docker.Client, *engine) {
	t.Helper()
	e := &engine{}
	return serve(t, e), e
}

// serve starts h as an engine and returns a client for it over tcp://.
func serve(t *testing.T, h http.Handler) *docker.Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return docker.New("tcp://"+strings.TrimPrefix(srv.URL, "http://"), srv.Client())
}
