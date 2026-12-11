package api

import "time"

type resourcesJSON struct {
	Window     string                  `json:"window"`
	Since      time.Time               `json:"since"`
	UpdatedAt  time.Time               `json:"updated_at"`
	Containers []resourceContainerJSON `json:"containers"`
	Agents     []resourceAgentJSON     `json:"agents"`
}

type resourceContainerJSON struct {
	Container string               `json:"container"`
	Name      string               `json:"name"`
	State     string               `json:"state,omitempty"`
	Current   *resourceSampleJSON  `json:"current"`
	Samples   []resourceSampleJSON `json:"samples"`
}

type resourceSampleJSON struct {
	At       time.Time `json:"at"`
	CPUMilli int       `json:"cpu_milli"`
	MemBytes int64     `json:"mem_bytes"`
	RxBytes  int64     `json:"rx_bytes"`
	TxBytes  int64     `json:"tx_bytes"`
}

type resourceAgentJSON struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	State       string `json:"state"`
	SpendMicros int64  `json:"spend_micros"`
	TokensIn    int64  `json:"tokens_in"`
	TokensOut   int64  `json:"tokens_out"`
	JobsRun     int    `json:"jobs_run"`
}
