package engine

import (
	"fmt"
	"sort"
	"sync"

	"github.com/develoFavour/relay/sdk"
)

// WorkflowKey identifies a workflow implementation at a version.
type WorkflowKey struct {
	Name    string
	Version int
}

// Registry maps workflow and activity names to their implementations.
// It is populated at boot and read-only afterwards, so it is safe for
// concurrent use.
type Registry struct {
	mu         sync.RWMutex
	workflows  map[WorkflowKey]sdk.WorkflowFunc
	activities map[string]sdk.ActivityFunc
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{
		workflows:  make(map[WorkflowKey]sdk.WorkflowFunc),
		activities: make(map[string]sdk.ActivityFunc),
	}
}

// RegisterWorkflow adds a workflow implementation. Registering the same
// name and version twice is a programming error and fails loudly.
func (r *Registry) RegisterWorkflow(name string, version int, fn sdk.WorkflowFunc) error {
	if name == "" {
		return fmt.Errorf("register workflow: name is required")
	}
	if version < 1 {
		return fmt.Errorf("register workflow %q: version must be >= 1", name)
	}
	if fn == nil {
		return fmt.Errorf("register workflow %q: function is nil", name)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	key := WorkflowKey{Name: name, Version: version}
	if _, exists := r.workflows[key]; exists {
		return fmt.Errorf("register workflow %q v%d: already registered", name, version)
	}
	r.workflows[key] = fn
	return nil
}

// Workflow looks up a workflow implementation.
func (r *Registry) Workflow(name string, version int) (sdk.WorkflowFunc, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	fn, ok := r.workflows[WorkflowKey{Name: name, Version: version}]
	return fn, ok
}

// RegisterActivity adds an activity implementation.
func (r *Registry) RegisterActivity(name string, fn sdk.ActivityFunc) error {
	if name == "" {
		return fmt.Errorf("register activity: name is required")
	}
	if fn == nil {
		return fmt.Errorf("register activity %q: function is nil", name)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.activities[name]; exists {
		return fmt.Errorf("register activity %q: already registered", name)
	}
	r.activities[name] = fn
	return nil
}

// Activity looks up an activity implementation.
func (r *Registry) Activity(name string) (sdk.ActivityFunc, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	fn, ok := r.activities[name]
	return fn, ok
}

// Workflows returns registered workflow names and versions ordered by name
// then version. The slice is a snapshot: callers may retain it.
func (r *Registry) Workflows() []WorkflowKey {
	r.mu.RLock()
	defer r.mu.RUnlock()
	keys := make([]WorkflowKey, 0, len(r.workflows))
	for key := range r.workflows {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Name != keys[j].Name {
			return keys[i].Name < keys[j].Name
		}
		return keys[i].Version < keys[j].Version
	})
	return keys
}
