package engine_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/develoFavour/relay/internal/engine"
	"github.com/develoFavour/relay/sdk"
)

func TestRegistryWorkflowsAreSortedSnapshots(t *testing.T) {
	t.Parallel()

	reg := engine.NewRegistry()
	noop := func(*sdk.Context, json.RawMessage) (any, error) { return nil, nil }
	for _, wf := range []struct {
		name string
		ver  int
	}{{"zeta", 2}, {"alpha", 2}, {"alpha", 1}, {"zeta", 1}} {
		if err := reg.RegisterWorkflow(wf.name, wf.ver, noop); err != nil {
			t.Fatalf("register %s v%d: %v", wf.name, wf.ver, err)
		}
	}

	got := reg.Workflows()
	want := []engine.WorkflowKey{
		{Name: "alpha", Version: 1},
		{Name: "alpha", Version: 2},
		{Name: "zeta", Version: 1},
		{Name: "zeta", Version: 2},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("Workflows() = %v, want %v", got, want)
	}

	// The returned slice must not mutate registry state when edited.
	got[0].Name = "mutated"
	if again := reg.Workflows(); again[0].Name != "alpha" {
		t.Fatalf("registry snapshot was mutated: %v", again)
	}
}
