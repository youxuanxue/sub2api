package admin

import (
	"testing"
	"time"
)

func TestParseOpsCalendarRange_ThisMonthAndMTD(t *testing.T) {
	// 2026-12-20 14:10:00 CST = 2026-12-20 06:10:00 UTC
	now := time.Date(2026, 12, 20, 6, 10, 0, 0, time.UTC)
	wantStart := time.Date(2026, 11, 30, 16, 0, 0, 0, time.UTC) // 2026-12-01 00:00:00 CST

	for _, tr := range []string{"this_month", "mtd", " THIS_MONTH "} {
		start, end, ok := parseOpsCalendarRange(tr, now)
		if !ok {
			t.Fatalf("expected %q to match calendar range", tr)
		}
		if !start.Equal(wantStart) {
			t.Fatalf("%q start = %s, want %s", tr, start, wantStart)
		}
		if !end.Equal(now) {
			t.Fatalf("%q end = %s, want %s", tr, end, now)
		}
	}

	// Day 31 of a 31-day month still resolves cleanly from Dec 1 00:00 CST to now.
	dec31 := time.Date(2026, 12, 31, 15, 30, 0, 0, time.UTC) // 2026-12-31 23:30 CST
	start, end, ok := parseOpsCalendarRange("this_month", dec31)
	if !ok {
		t.Fatalf("expected dec31 this_month ok")
	}
	if !start.Equal(wantStart) || !end.Equal(dec31) {
		t.Fatalf("unexpected dec31 range: %s .. %s", start, end)
	}

	if _, _, ok := parseOpsCalendarRange("7d", now); ok {
		t.Fatalf("7d must not be handled by calendar range")
	}
}

func TestParseOpsDuration_Supports14dAnd30d(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want time.Duration
	}{
		{"7d", 7 * 24 * time.Hour},
		{"14d", 14 * 24 * time.Hour},
		{"30d", 30 * 24 * time.Hour},
	} {
		got, ok := parseOpsDuration(tc.raw)
		if !ok || got != tc.want {
			t.Fatalf("parseOpsDuration(%q) = (%v, %v), want (%v, true)", tc.raw, got, ok, tc.want)
		}
	}
}
