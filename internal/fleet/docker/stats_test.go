package docker_test

import (
	"net/http"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleet/docker"
)

func TestStatsComputesCPUFromTwoReadings(t *testing.T) {
	c, _ := newClient(t)

	got, err := c.Stats(t.Context(), "bot-1")
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	// cpu delta 200ms over a system delta of 1s across 4 cpus = 80% = 800 tenths.
	if got.CPUMilli != 800 {
		t.Errorf("CPUMilli = %d, want 800", got.CPUMilli)
	}
	// 100 MiB in use less 20 MiB of inactive file cache.
	if got.MemBytes != 83886080 {
		t.Errorf("MemBytes = %d, want 83886080", got.MemBytes)
	}

	// The engine answers a stopped container with an all-zero reading.
	stopped, err := c.Stats(t.Context(), "bot-2")
	if err == nil {
		t.Errorf("Stats of a stopped container = %+v, nil; want an error, not zeros", stopped)
	}
}

func TestStatsSumsNetworks(t *testing.T) {
	c, _ := newClient(t)

	got, err := c.Stats(t.Context(), "bot-1")
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if got.RxBytes != 1500 || got.TxBytes != 250 {
		t.Errorf("Rx, Tx = %d, %d; want 1500, 250", got.RxBytes, got.TxBytes)
	}
}

func TestStatsExcludesFileCache(t *testing.T) {
	cases := []struct {
		name, memory string
		want         int64
	}{
		{"cgroup v2 inactive_file", `{"usage": 1000, "stats": {"file": 400, "inactive_file": 300}}`, 700},
		{"cgroup v1 cache", `{"usage": 1000, "stats": {"cache": 250, "inactive_file": 100}}`, 750},
		{"no breakdown", `{"usage": 1000}`, 1000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"read": "2026-11-16T09:00:01Z",
				"cpu_stats": {"cpu_usage": {"total_usage": 2}, "system_cpu_usage": 20, "online_cpus": 1},
				"precpu_stats": {"cpu_usage": {"total_usage": 1}, "system_cpu_usage": 10, "online_cpus": 1},
				"memory_stats": ` + tc.memory + `}`
			c := statsClient(t, body)
			got, err := c.Stats(t.Context(), "bot-1")
			if err != nil {
				t.Fatalf("Stats: %v", err)
			}
			if got.MemBytes != tc.want {
				t.Errorf("MemBytes = %d, want %d", got.MemBytes, tc.want)
			}
		})
	}
}

func TestStatsCountsCPUsFromPercpuUsageWhenOnlineCPUsIsMissing(t *testing.T) {
	body := `{"read": "2026-11-16T09:00:01Z",
		"cpu_stats": {"cpu_usage": {"total_usage": 300, "percpu_usage": [150, 150]}, "system_cpu_usage": 2000},
		"precpu_stats": {"cpu_usage": {"total_usage": 200}, "system_cpu_usage": 1000},
		"memory_stats": {"usage": 1}}`
	c := statsClient(t, body)
	got, err := c.Stats(t.Context(), "bot-1")
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	// 100/1000 * 2 cpus = 20% = 200 tenths.
	if got.CPUMilli != 200 {
		t.Errorf("CPUMilli = %d, want 200", got.CPUMilli)
	}
}

func TestStatsOfUnknownContainerIsAnError(t *testing.T) {
	c, _ := newClient(t)

	if _, err := c.Stats(t.Context(), "bot-5"); err == nil {
		t.Error("Stats of a missing container = nil error, want an error")
	}
}

// statsClient returns a client whose engine answers every request with body.
func statsClient(t *testing.T, body string) *docker.Client {
	t.Helper()
	return serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
}
