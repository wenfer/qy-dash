package supervisor

import (
	"sync"
	"time"
)

// CircuitBreaker tracks crash frequency and throttles/blocks unstable plugins.
type CircuitBreaker struct {
	mu            sync.Mutex
	maxCrashes    int
	window        time.Duration
	crashes       []time.Time
	tripped       bool
	baseBackoff   time.Duration
	maxBackoff    time.Duration
	lastRecorded  time.Time
	lastWallClock time.Time
}

// NewCircuitBreaker creates a circuit breaker (default: max 5 crashes in 5 minutes).
func NewCircuitBreaker(maxCrashes int, window time.Duration) *CircuitBreaker {
	if maxCrashes <= 0 {
		maxCrashes = 5
	}
	if window <= 0 {
		window = 5 * time.Minute
	}
	return &CircuitBreaker{
		maxCrashes:  maxCrashes,
		window:      window,
		crashes:     make([]time.Time, 0, maxCrashes+1),
		baseBackoff: 1 * time.Second,
		maxBackoff:  30 * time.Second,
	}
}

// purgeExpiredLocked removes crashes outside the sliding window relative to now.
// If the remaining crashes in the window are fewer than maxCrashes, tripped is reset to false.
func (cb *CircuitBreaker) purgeExpiredLocked(now time.Time) {
	cutoff := now.Add(-cb.window)
	n := 0
	for _, t := range cb.crashes {
		if t.After(cutoff) {
			cb.crashes[n] = t
			n++
		}
	}
	cb.crashes = cb.crashes[:n]
	if len(cb.crashes) < cb.maxCrashes {
		cb.tripped = false
	}
}

// RecordCrash logs a crash timestamp, assesses if the breaker should trip,
// and returns exponential backoff delay before next restart.
func (cb *CircuitBreaker) RecordCrash(now time.Time) (tripped bool, backoff time.Duration) {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	cb.lastRecorded = now
	cb.lastWallClock = time.Now()

	// Purge entries outside sliding window
	cb.purgeExpiredLocked(now)
	cb.crashes = append(cb.crashes, now)

	count := len(cb.crashes)
	if count >= cb.maxCrashes {
		cb.tripped = true
		return true, 0
	}

	cb.tripped = false

	// Calculate exponential backoff: base * 2^(count-1), capped at maxBackoff
	backoff = cb.baseBackoff
	for i := 1; i < count; i++ {
		backoff *= 2
		if backoff >= cb.maxBackoff {
			backoff = cb.maxBackoff
			break
		}
	}
	return false, backoff
}

// IsTripped returns true if the breaker has tripped.
// It purges expired crashes against the effective current time and resets tripped = false if active crashes < maxCrashes.
func (cb *CircuitBreaker) IsTripped() bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	if len(cb.crashes) == 0 {
		return false
	}

	effectiveNow := time.Now()
	if !cb.lastRecorded.IsZero() && !cb.lastWallClock.IsZero() {
		elapsed := time.Since(cb.lastWallClock)
		effectiveNow = cb.lastRecorded.Add(elapsed)
	}

	cb.purgeExpiredLocked(effectiveNow)
	return cb.tripped
}

// IsTrippedAt returns true if the breaker is tripped at the given timestamp.
func (cb *CircuitBreaker) IsTrippedAt(now time.Time) bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	cb.purgeExpiredLocked(now)
	return cb.tripped
}

// Reset clears crash history and untrips the breaker.
func (cb *CircuitBreaker) Reset() {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.crashes = cb.crashes[:0]
	cb.tripped = false
	cb.lastRecorded = time.Time{}
	cb.lastWallClock = time.Time{}
}
