package circuit

import (
	"sync"
	"time"
)

type state struct {
	failures  int
	openUntil time.Time
}

// Breaker tracks consecutive failures per target ID and fails fast during cooldown.
type Breaker struct {
	mu        sync.Mutex
	threshold int
	cooldown  time.Duration
	states    map[string]*state
}

// NewBreaker constructs a per-target circuit breaker.
func NewBreaker(threshold int, cooldown time.Duration) *Breaker {
	if threshold <= 0 {
		threshold = 3
	}
	if cooldown <= 0 {
		cooldown = 30 * time.Second
	}
	return &Breaker{
		threshold: threshold,
		cooldown:  cooldown,
		states:    make(map[string]*state),
	}
}

// Allow reports whether a call to targetID is permitted right now.
func (b *Breaker) Allow(targetID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	st, ok := b.states[targetID]
	if !ok {
		return true
	}
	if st.failures < b.threshold {
		return true
	}
	if time.Now().After(st.openUntil) {
		// Half-open: permit one probe attempt by keeping failures at threshold-1.
		st.failures = b.threshold - 1
		return true
	}
	return false
}

// RecordSuccess resets failure state for targetID.
func (b *Breaker) RecordSuccess(targetID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.states, targetID)
}

// RecordFailure increments failure counter and opens the circuit when threshold is reached.
func (b *Breaker) RecordFailure(targetID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	st, ok := b.states[targetID]
	if !ok {
		st = &state{}
		b.states[targetID] = st
	}
	st.failures++
	if st.failures >= b.threshold {
		st.openUntil = time.Now().Add(b.cooldown)
	}
}
