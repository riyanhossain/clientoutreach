package api

import "time"

type publishingJSON struct {
	Installed        bool                      `json:"installed"`
	On               bool                      `json:"on"`
	Networks         []publishingNetworkJSON   `json:"networks"`
	Containers       []publishingContainerJSON `json:"containers"`
	AgentsPublishing int                       `json:"agents_publishing"`
	AgentCount       int                       `json:"agent_count"`
}

type publishingNetworkJSON struct {
	Name   string     `json:"name"`
	Server string     `json:"server,omitempty"`
	Set    bool       `json:"set"`
	SetAt  *time.Time `json:"set_at,omitempty"`
}

type publishingContainerJSON struct {
	Name     string `json:"name"`
	State    string `json:"state"`
	CPUMilli int    `json:"cpu_milli"`
	MemBytes int64  `json:"mem_bytes"`
}
