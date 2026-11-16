package docker

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"time"
)

// Stats is one resource reading of a container. CPUMilli is in tenths of a
// percent of one core; MemBytes excludes file cache where the engine reports
// it; RxBytes and TxBytes are totals across the container's networks.
type Stats struct {
	CPUMilli                   int
	MemBytes, RxBytes, TxBytes int64
}

type cpuStats struct {
	CPUUsage struct {
		TotalUsage  uint64   `json:"total_usage"`
		PercpuUsage []uint64 `json:"percpu_usage"`
	} `json:"cpu_usage"`
	SystemCPUUsage uint64 `json:"system_cpu_usage"`
	OnlineCPUs     uint32 `json:"online_cpus"`
}

type statsResponse struct {
	Read        time.Time `json:"read"`
	CPUStats    cpuStats  `json:"cpu_stats"`
	PreCPUStats cpuStats  `json:"precpu_stats"`
	MemoryStats struct {
		Usage uint64            `json:"usage"`
		Stats map[string]uint64 `json:"stats"`
	} `json:"memory_stats"`
	Networks map[string]struct {
		RxBytes uint64 `json:"rx_bytes"`
		TxBytes uint64 `json:"tx_bytes"`
	} `json:"networks"`
}

// Stats reads one reading of a running container. It does not ask for
// one-shot: the engine then waits for a second cycle and fills precpu_stats,
// which the CPU figure needs. A container that is not running is an error.
func (c *Client) Stats(ctx context.Context, name string) (Stats, error) {
	var r statsResponse
	if err := c.get(ctx, "/containers/"+url.PathEscape(name)+"/stats?stream=false", &r); err != nil {
		return Stats{}, fmt.Errorf("reading stats of %s: %w", name, err)
	}
	// The engine answers a stopped container with an empty reading.
	if r.Read.IsZero() {
		return Stats{}, fmt.Errorf("reading stats of %s: container is not running", name)
	}
	s := Stats{CPUMilli: cpuMilli(r.CPUStats, r.PreCPUStats), MemBytes: memBytes(r)}
	for _, n := range r.Networks {
		s.RxBytes += int64(n.RxBytes)
		s.TxBytes += int64(n.TxBytes)
	}
	return s, nil
}

// cpuMilli applies the Engine API's formula, (cpu delta / system delta) ×
// number of cpus × 100, in tenths of a percent.
func cpuMilli(cur, pre cpuStats) int {
	if cur.CPUUsage.TotalUsage < pre.CPUUsage.TotalUsage || cur.SystemCPUUsage <= pre.SystemCPUUsage {
		return 0
	}
	cpus := float64(cur.OnlineCPUs)
	if cpus == 0 {
		cpus = float64(len(cur.CPUUsage.PercpuUsage))
	}
	cpuDelta := float64(cur.CPUUsage.TotalUsage - pre.CPUUsage.TotalUsage)
	systemDelta := float64(cur.SystemCPUUsage - pre.SystemCPUUsage)
	return int(math.Round(cpuDelta / systemDelta * cpus * 1000))
}

// memBytes is usage less file cache, as the Engine API reference defines used
// memory: "cache" on cgroup v1, which reports it, else "inactive_file" on
// cgroup v2.
func memBytes(r statsResponse) int64 {
	usage := r.MemoryStats.Usage
	cache, ok := r.MemoryStats.Stats["cache"]
	if !ok {
		cache = r.MemoryStats.Stats["inactive_file"]
	}
	if cache > usage {
		return int64(usage)
	}
	return int64(usage - cache)
}
