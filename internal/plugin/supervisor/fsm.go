package supervisor

import (
	"fmt"
	"sync"
	"time"
)

// State represents the lifecycle state of a plugin subprocess.
type State string

const (
	StateInstalled State = "INSTALLED"
	StateStarting  State = "STARTING"
	StateEnabled   State = "ENABLED"
	StateStopping  State = "STOPPING"
	StateStopped   State = "STOPPED"
	StateCrashed   State = "CRASHED"
	StateDisabled  State = "DISABLED"
)

// StateListener is invoked on lifecycle transitions.
type StateListener func(pluginID string, oldState, newState State)

// FSM manages thread-safe lifecycle state transitions.
type FSM struct {
	mu          sync.RWMutex
	pluginID    string
	current     State
	lastChanged time.Time
	listeners   []StateListener
}

// NewFSM creates a new lifecycle state machine starting in initial state.
func NewFSM(pluginID string, initial State) *FSM {
	if initial == "" {
		initial = StateInstalled
	}
	return &FSM{
		pluginID:    pluginID,
		current:     initial,
		lastChanged: time.Now().UTC(),
	}
}

// AddListener registers a transition callback.
func (f *FSM) AddListener(l StateListener) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listeners = append(f.listeners, l)
}

// Current returns the current state and when it was entered.
func (f *FSM) Current() (State, time.Time) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.current, f.lastChanged
}

// IsRunning returns true if the process is starting or enabled.
func (f *FSM) IsRunning() bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.current == StateStarting || f.current == StateEnabled
}

// TransitionTo validates and performs a state transition.
func (f *FSM) TransitionTo(next State) error {
	f.mu.Lock()
	curr := f.current
	if curr == next {
		f.mu.Unlock()
		return nil
	}

	if !isValidTransition(curr, next) {
		f.mu.Unlock()
		return fmt.Errorf("invalid plugin state transition for %s: %s -> %s", f.pluginID, curr, next)
	}

	f.current = next
	f.lastChanged = time.Now().UTC()
	listeners := make([]StateListener, len(f.listeners))
	copy(listeners, f.listeners)
	f.mu.Unlock()

	for _, l := range listeners {
		l(f.pluginID, curr, next)
	}
	return nil
}

func isValidTransition(from, to State) bool {
	switch from {
	case StateInstalled:
		return to == StateStarting || to == StateDisabled
	case StateStarting:
		return to == StateEnabled || to == StateCrashed || to == StateStopping || to == StateStopped
	case StateEnabled:
		return to == StateStopping || to == StateCrashed
	case StateStopping:
		return to == StateStopped || to == StateCrashed
	case StateStopped:
		return to == StateStarting || to == StateDisabled || to == StateInstalled
	case StateCrashed:
		return to == StateStarting || to == StateDisabled || to == StateStopped
	case StateDisabled:
		return to == StateStarting || to == StateInstalled
	default:
		return false
	}
}
