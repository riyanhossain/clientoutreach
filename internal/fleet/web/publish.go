package web

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet/docker"
	"github.com/riyanhossain/clientoutreach/internal/fleet/publish"
)

// recentReading is how old a service's last reading may be and still count
// as now: the sampler reads every 15 seconds, and a stopped service has none.
const recentReading = time.Minute

// publishingView is the Publishing screen (design fleet-publishing.html).
type publishingView struct {
	Installed, On bool
	Notice        string
	Strip         []kpi
	Services      []serviceRow
	Total         serviceRow
	Mastodon      networkView
	LinkedIn      networkView
}

// serviceRow is one publishing service, named in plain words.
type serviceRow struct {
	Name, Does, State, CPU, Mem string
	Running                     bool
}

// networkView is one network's setup as the page shows it: never a client ID
// or secret (invariant R5-6).
type networkView struct {
	Server string // Mastodon's server address
	SetOn  string // "Set on 2 Dec", or "" when not set up
}

func (s *server) publishingPage(w http.ResponseWriter, r *http.Request) {
	p, err := s.load(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	st, err := s.app.Publisher().State(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := publishingView{Installed: st.Installed, On: st.On, Notice: publishingNotice(r.URL.Query())}
	if st.Installed {
		if err := s.fillServices(r.Context(), &v, st.Containers, p.now); err != nil {
			s.fail(w, r, err)
			return
		}
		for _, n := range st.Networks {
			nv := networkView{Server: n.Server}
			if n.Set {
				nv.SetOn = "Set on " + n.SetAt.In(p.now.Location()).Format("2 Jan")
			}
			if n.Name == "mastodon" {
				v.Mastodon = nv
			} else if n.Name == "linkedin" {
				v.LinkedIn = nv
			}
		}
		v.Strip = publishingStrip(v)
	}
	s.render(w, r, p, "publishing", "publishing", v)
}

// fillServices lists the publishing services, the publisher first, with
// their CPU and memory now.
func (s *server) fillServices(ctx context.Context, v *publishingView, cts []docker.Container, now time.Time) error {
	var cpuMilli, memBytes int64
	for i := len(cts) - 1; i >= 0; i-- {
		ct := cts[i]
		row := serviceRow{State: "Stopped", CPU: dash, Mem: dash, Running: ct.State == "running"}
		row.Name, row.Does = serviceWords(ct.Labels["com.docker.compose.service"])
		if row.Running {
			row.State = "Running"
		}
		samples, err := s.app.Samples(ctx, ct.Name, now.Add(-recentReading))
		if err != nil {
			return err
		}
		if n := len(samples); n > 0 && row.Running {
			last := samples[n-1]
			row.CPU, row.Mem = cpu(last.CPUMilli), mb(last.MemBytes)
			cpuMilli, memBytes = cpuMilli+int64(last.CPUMilli), memBytes+last.MemBytes
		}
		v.Services = append(v.Services, row)
	}
	v.Total = serviceRow{Name: "All publishing services", CPU: cpu(int(cpuMilli)), Mem: mb(memBytes)}
	return nil
}

// serviceWords names a publishing service, by its Compose service, in plain
// words: no container names on screen.
func serviceWords(svc string) (name, does string) {
	switch svc {
	case "postiz":
		return "The publisher (Postiz)", "Web screen for connecting accounts, and the workspace API bots hand posts to"
	case "temporal":
		return "Workflow engine", "Runs and tracks publishing hand-offs"
	case "postiz-postgres":
		return "Publisher database", "Stores workspaces and connected accounts"
	case "temporal-postgresql":
		return "Workflow database", "Stores workflow history and schedules"
	case "postiz-redis":
		return "Publisher cache", "Keeps sessions and rate limits"
	}
	return "Publishing service", ""
}

func publishingStrip(v publishingView) []kpi {
	on := kpi{Lead: true, Label: "Publishing", Value: "Off", Note: "off by default; uses no memory when off"}
	if v.On {
		on.Value = "On"
	}
	ready, notes := 1, []string{"Bluesky ready"}
	for _, n := range []struct {
		name string
		nv   networkView
	}{{"Mastodon", v.Mastodon}, {"LinkedIn", v.LinkedIn}} {
		if n.nv.SetOn != "" {
			ready++
			notes = append(notes, n.name+" set up")
		} else {
			notes = append(notes, n.name+" not set up")
		}
	}
	return []kpi{
		on,
		{Label: "Memory used now", Value: v.Total.Mem, Note: "about 1.6 GB while on, " + v.Total.CPU + " CPU now"},
		{Label: "Networks ready here", Value: strconv.Itoa(ready), Note: strings.Join(notes, "; ")},
	}
}

func (s *server) publishingOn(w http.ResponseWriter, r *http.Request) {
	s.published(w, r, "on", s.app.Publisher().On(r.Context()))
}

func (s *server) publishingOff(w http.ResponseWriter, r *http.Request) {
	s.published(w, r, "off", s.app.Publisher().Off(r.Context()))
}

// setNetwork saves Mastodon's server, for which the fleet registers an app,
// or LinkedIn's client ID and secret. Neither is ever sent back to a page.
func (s *server) setNetwork(w http.ResponseWriter, r *http.Request) {
	n := publish.Network{Name: r.PathValue("network"), Server: r.PostFormValue("server"),
		ClientID: r.PostFormValue("client_id"), ClientSecret: r.PostFormValue("client_secret")}
	if n.Name != "mastodon" && n.Name != "linkedin" {
		http.NotFound(w, r)
		return
	}
	s.published(w, r, n.Name, s.app.Publisher().SetNetwork(r.Context(), n))
}

// published sends the browser back to the Publishing screen, which names the
// outcome. An error is logged here and never shown, since it may name a file.
func (s *server) published(w http.ResponseWriter, r *http.Request, action string, err error) {
	q := url.Values{}
	if err != nil {
		slog.ErrorContext(r.Context(), "publishing action failed", "action", action, "err", err)
		q.Set("failed", action)
	} else {
		q.Set("done", action)
	}
	http.Redirect(w, r, "/publishing?"+q.Encode(), http.StatusSeeOther)
}

// publishingNotice is the result line a publishing action's redirect asked
// for, or "".
func publishingNotice(q url.Values) string {
	if q.Has("failed") {
		switch q.Get("failed") {
		case "on":
			return "Turning publishing on did not work. The details are in the log."
		case "off":
			return "Turning publishing off did not work. The details are in the log."
		case "mastodon":
			return "Saving the Mastodon server did not work. Check that it is a public https address you can open in your browser. The details are in the log."
		case "linkedin":
			return "Saving the LinkedIn app did not work. Paste both the client ID and the client secret. The details are in the log."
		}
		return ""
	}
	switch q.Get("done") {
	case "on":
		return "Publishing is on. The publisher may take a minute to open."
	case "off":
		return "Publishing is off. Its memory is free again."
	case "mastodon":
		return "The Mastodon server is saved."
	case "linkedin":
		return "The LinkedIn app is saved."
	}
	return ""
}
