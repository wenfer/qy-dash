package model

import (
	"testing"
	"time"
)

func TestCalculateNextDueDate(t *testing.T) {
	refTime := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name     string
		startAt  time.Time
		cycle    string
		expected time.Time
	}{
		{
			name:     "monthly from past advances to future",
			startAt:  time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC),
			cycle:    "monthly",
			expected: time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC),
		},
		{
			name:     "quarterly from past advances to future",
			startAt:  time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC),
			cycle:    "quarterly",
			expected: time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC),
		},
		{
			name:     "semi_annually advances 6 months",
			startAt:  time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
			cycle:    "semi_annually",
			expected: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name:     "annually from last year advances to next year",
			startAt:  time.Date(2025, 11, 20, 0, 0, 0, 0, time.UTC),
			cycle:    "annually",
			expected: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC),
		},
		{
			name:     "biennially advances 2 years",
			startAt:  time.Date(2025, 5, 1, 0, 0, 0, 0, time.UTC),
			cycle:    "biennially",
			expected: time.Date(2027, 5, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name:     "triennially advances 3 years",
			startAt:  time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
			cycle:    "triennially",
			expected: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CalculateNextDueDate(tt.startAt, tt.cycle, refTime)
			if got == nil {
				t.Fatalf("expected non-nil next due date")
			}
			if !got.Equal(tt.expected) {
				t.Errorf("got %v, want %v", got, tt.expected)
			}
		})
	}

	// permanent / once returns nil
	if got := CalculateNextDueDate(time.Now(), "once", refTime); got != nil {
		t.Errorf("expected nil for once/permanent, got %v", got)
	}
}

func TestDaysUntilExpiryAndIsExpiringSoon(t *testing.T) {
	now := time.Date(2026, 10, 28, 14, 0, 0, 0, time.UTC)

	// 1. Expiring in 3 days (within 7-day window)
	due3Days := time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)
	days, ok := DaysUntilExpiry(&due3Days, now)
	if !ok || days != 3 {
		t.Errorf("expected 3 days, got %d (ok=%v)", days, ok)
	}
	isSoon, _ := IsExpiringSoon(&due3Days, now)
	if !isSoon {
		t.Errorf("expected isSoon to be true for 3 days")
	}

	// 2. Expiring today
	dueToday := time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC)
	days, ok = DaysUntilExpiry(&dueToday, now)
	if !ok || days != 0 {
		t.Errorf("expected 0 days, got %d", days)
	}
	isSoon, _ = IsExpiringSoon(&dueToday, now)
	if !isSoon {
		t.Errorf("expected isSoon to be true for today")
	}

	// 3. Overdue by 2 days
	dueOverdue := time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC)
	days, ok = DaysUntilExpiry(&dueOverdue, now)
	if !ok || days != -2 {
		t.Errorf("expected -2 days, got %d", days)
	}
	isSoon, _ = IsExpiringSoon(&dueOverdue, now)
	if !isSoon {
		t.Errorf("expected isSoon to be true for overdue")
	}

	// 4. Normal, expiring in 30 days (outside 7-day window)
	dueNormal := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	days, ok = DaysUntilExpiry(&dueNormal, now)
	if !ok || days != 30 {
		t.Errorf("expected 30 days, got %d", days)
	}
	isSoon, _ = IsExpiringSoon(&dueNormal, now)
	if isSoon {
		t.Errorf("expected isSoon to be false for 30 days")
	}
}
