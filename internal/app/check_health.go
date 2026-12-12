package app

import (
	"context"
	"sync"
)

// HealthReport is the reply of /healthz.
type HealthReport struct {
	OK     bool              `json:"ok"`
	Checks map[string]string `json:"checks"`
}

// CheckHealth queries every probe in parallel.
type CheckHealth struct {
	Probes []HealthProbe
}

func (uc CheckHealth) Execute(ctx context.Context) HealthReport {
	report := HealthReport{OK: true, Checks: make(map[string]string, len(uc.Probes))}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, probe := range uc.Probes {
		wg.Go(func() {
			status := "ok"
			if err := probe.Check(ctx); err != nil {
				status = "error"
			}
			mu.Lock()
			defer mu.Unlock()
			report.Checks[probe.Name()] = status
			if status != "ok" {
				report.OK = false
			}
		})
	}
	wg.Wait()
	return report
}
