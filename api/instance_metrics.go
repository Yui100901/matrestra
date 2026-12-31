package api

// InstanceMetrics contains process-wide counters. No host, tenant,
// installation, product, user or device identifiers are exported.
type InstanceMetrics struct {
	At            int64          `json:"at"`
	UptimeSeconds int64          `json:"uptimeSeconds"`
	HeapBytes     int64          `json:"heapBytes"`
	Goroutines    int64          `json:"goroutines"`
	Reads         ConnectionPool `json:"reads"`
	Writes        ConnectionPool `json:"writes"`
	FailedWrites  int64          `json:"failedWrites"`
	Devices       ExchangeTotals `json:"devices"`
	ScrapeEnabled bool           `json:"scrapeEnabled"`
}

type ConnectionPool struct {
	Limit       int     `json:"limit"`
	InUse       int     `json:"inUse"`
	Open        int     `json:"open"`
	Waits       int64   `json:"waits"`
	WaitSeconds float64 `json:"waitSeconds"`
}

type ExchangeTotals struct {
	Active      int64 `json:"active"`
	Accepted    int64 `json:"accepted"`
	Rejected    int64 `json:"rejected"`
	Unavailable int64 `json:"unavailable"`
	Failed      int64 `json:"failed"`
}
