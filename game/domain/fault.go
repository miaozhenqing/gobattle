package domain

type Fault struct {
	Type            string `json:"type"`
	DurationSeconds int    `json:"durationSeconds"`
	Workers         int    `json:"workers,omitempty"`
	MemoryMB        int    `json:"memoryMB,omitempty"`
	Goroutines      int    `json:"goroutines,omitempty"`
	DelayMs         int    `json:"delayMs,omitempty"`
}

type FaultStatus struct {
	Running   bool   `json:"running"`
	Stopping  bool   `json:"stopping"`
	Fault     *Fault `json:"fault,omitempty"`
	StartedAt int64  `json:"startedAt,omitempty"`
	EndsAt    int64  `json:"endsAt,omitempty"`
}
