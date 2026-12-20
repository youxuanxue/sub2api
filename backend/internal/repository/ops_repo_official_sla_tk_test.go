package repository

import (
	"testing"
	"time"
)

func TestOfficialSLASealCutoff_CoversHourlyAggregationCadence(t *testing.T) {
	// At 06:10:20 UTC (14:10:20 CST), the 05:00-06:00 UTC hour only closed 10m ago
	// and ops_preaggregation_hourly (10m interval + 5m safe delay) may not have run
	// for it yet. Sealed cutoff must remain 05:00 UTC so 05:00-06:00 is not falsely
	// flagged incomplete.
	at10 := time.Date(2026, 12, 20, 6, 10, 20, 0, time.UTC)
	if got, want := officialSLASealCutoff(at10), time.Date(2026, 12, 20, 5, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("at 06:10:20 UTC: got %s, want %s", got, want)
	}

	// At 06:21:00 UTC (>20m past hour close), 05:00-06:00 UTC is sealed and must
	// reconcile against ops_metrics_hourly.
	at21 := time.Date(2026, 12, 20, 6, 21, 0, 0, time.UTC)
	if got, want := officialSLASealCutoff(at21), time.Date(2026, 12, 20, 6, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("at 06:21:00 UTC: got %s, want %s", got, want)
	}
}
