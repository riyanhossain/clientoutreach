package web

import (
	"net/http"
)

type resourcesView struct {
	Window     string // "24 hours" or "7 days"
	Week       bool
	Containers []containerCharts
}

// containerCharts is one container's CPU and memory over the window.
type containerCharts struct {
	Name, Runs  string
	CPU, Memory lineChart
}

func (s *server) resourcesPage(w http.ResponseWriter, r *http.Request) {
	p, err := s.load(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	win := dayWindow()
	if r.URL.Query().Get("window") == "7d" {
		win = weekWindow()
	}
	v := resourcesView{Window: win.Name, Week: win.Name == weekWindow().Name}
	containers := []containerCharts{{Name: fleetContainer, Runs: "Main screen and shared lists"}}
	for _, row := range p.rows {
		containers = append(containers, containerCharts{Name: row.Container, Runs: row.Name})
	}
	for _, c := range containers {
		samples, err := s.app.Samples(r.Context(), c.Name, win.since(p.now))
		if err != nil {
			s.fail(w, r, err)
			return
		}
		c.CPU = drawLine("CPU of "+c.Name+" over "+win.Name, series(samples, win, p.now, cpuOf), win, p.now, cpuUnit)
		c.Memory = drawLine("Memory of "+c.Name+" over "+win.Name, series(samples, win, p.now, memOf), win, p.now, memUnit)
		v.Containers = append(v.Containers, c)
	}
	s.render(w, r, p, "resources", "resources", v)
}
