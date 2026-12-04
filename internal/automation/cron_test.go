package automation

import (
	"testing"
	"time"
)

func TestParseCronAndMatches(t *testing.T) {
	s, err := ParseCron("*/15 2-4 * * 1-5")
	if err != nil {
		t.Fatalf("ParseCron failed: %v", err)
	}

	// 2026-12-04 is Friday (dow=5)
	hit := time.Date(2026, 12, 4, 2, 30, 0, 0, time.UTC)
	if !s.Matches(hit) {
		t.Fatalf("expected %v to match", hit)
	}

	missHour := time.Date(2026, 12, 4, 5, 30, 0, 0, time.UTC)
	if s.Matches(missHour) {
		t.Fatalf("expected %v not to match hour", missHour)
	}

	// 2026-12-06 is Sunday (dow=0)
	missWeekend := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	if s.Matches(missWeekend) {
		t.Fatalf("expected weekend %v not to match", missWeekend)
	}
}

func TestParseCronSundayAndAliases(t *testing.T) {
	s, err := ParseCron("@daily")
	if err != nil {
		t.Fatalf("@daily parse failed: %v", err)
	}
	base := time.Date(2026, 12, 4, 15, 25, 40, 0, time.UTC)
	next := s.NextAfter(base)
	want := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	if !next.Equal(want) {
		t.Fatalf("NextAfter(@daily) = %v, want %v", next, want)
	}

	sun, err := ParseCron("30 4 * * 7")
	if err != nil {
		t.Fatalf("dow=7 parse failed: %v", err)
	}
	// 2026-12-06 is Sunday
	sunTime := time.Date(2026, 12, 6, 4, 30, 0, 0, time.UTC)
	if !sun.Matches(sunTime) {
		t.Fatalf("expected dow=7 to match Sunday %v", sunTime)
	}
}

func TestParseCronDOMAndDOWUnion(t *testing.T) {
	// Day 15 OR Monday
	s, err := ParseCron("0 12 15 * 1")
	if err != nil {
		t.Fatalf("ParseCron failed: %v", err)
	}
	// 2026-12-07 is Monday (not 15th)
	if !s.Matches(time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("expected Monday to match")
	}
	// 2026-12-15 is Tuesday (15th)
	if !s.Matches(time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("expected 15th to match")
	}
}

func TestParseCronInvalid(t *testing.T) {
	invalid := []string{
		"",
		"* * *",
		"60 * * * *",
		"* 24 * * *",
		"* * 0 * *",
		"*/0 * * * *",
		"10-5 * * * *",
		"abc * * * *",
	}
	for _, expr := range invalid {
		if _, err := ParseCron(expr); err == nil {
			t.Fatalf("expected error for invalid cron %q", expr)
		}
	}
}
