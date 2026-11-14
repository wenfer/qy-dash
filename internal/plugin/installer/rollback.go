package installer

import (
	"sync"
)

// RollbackStack manages a LIFO stack of compensation actions for atomic installation transactions.
type RollbackStack struct {
	mu      sync.Mutex
	actions []func() error
}

// NewRollbackStack creates an empty rollback stack.
func NewRollbackStack() *RollbackStack {
	return &RollbackStack{actions: make([]func() error, 0)}
}

// Add pushes a compensation action onto the stack.
func (r *RollbackStack) Add(action func() error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.actions = append(r.actions, action)
}

// Rollback executes all pushed compensation actions in reverse order (LIFO).
func (r *RollbackStack) Rollback() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.actions) - 1; i >= 0; i-- {
		_ = r.actions[i]()
	}
	r.actions = nil
}

// Commit clears all compensation actions after successful transaction completion.
func (r *RollbackStack) Commit() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.actions = nil
}
