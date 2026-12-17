package domain

import "testing"

func TestExecutionStatusTransitions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		from, to ExecutionStatus
		want     bool
	}{
		{StatusPending, StatusRunning, true},
		{StatusPending, StatusCancelled, true},
		{StatusPending, StatusCompleted, true},
		{StatusPending, StatusFailed, true},
		{StatusRunning, StatusWaiting, true},
		{StatusRunning, StatusCompensating, true},
		{StatusRunning, StatusCompleted, true},
		{StatusRunning, StatusFailed, true},
		{StatusWaiting, StatusRunning, true},
		{StatusWaiting, StatusCancelling, true},
		{StatusCancelling, StatusCompensating, true},
		{StatusCancelling, StatusCancelled, true},
		{StatusCancelling, StatusCompleted, false},
		{StatusCompensating, StatusFailed, true},
		{StatusCompleted, StatusRunning, false},
		{StatusFailed, StatusCompleted, false},
		{StatusCancelled, StatusRunning, false},
		{StatusRunning, StatusRunning, true}, // same status is always allowed
	}
	for _, tt := range tests {
		if got := tt.from.CanTransitionTo(tt.to); got != tt.want {
			t.Errorf("%s -> %s = %v, want %v", tt.from, tt.to, got, tt.want)
		}
	}
}

func TestExecutionStatusTerminal(t *testing.T) {
	t.Parallel()

	terminal := []ExecutionStatus{StatusCompleted, StatusFailed, StatusCancelled}
	for _, s := range terminal {
		if !s.Terminal() {
			t.Errorf("%s should be terminal", s)
		}
	}
	for _, s := range []ExecutionStatus{StatusPending, StatusRunning, StatusWaiting, StatusCompensating, StatusCancelling} {
		if s.Terminal() {
			t.Errorf("%s should not be terminal", s)
		}
	}
}

// TestStatusMachineProperties checks the invariants every transition table
// must satisfy: self-transitions are no-ops, terminal states are closed,
// and every reachable non-terminal state has a path to a terminal state.
func TestStatusMachineProperties(t *testing.T) {
	t.Parallel()

	all := []ExecutionStatus{
		StatusPending, StatusRunning, StatusWaiting, StatusCompensating,
		StatusCancelling, StatusCompleted, StatusFailed, StatusCancelled,
	}
	for _, from := range all {
		if !from.CanTransitionTo(from) {
			t.Errorf("%s -> itself should be allowed", from)
		}
		if from.Terminal() {
			for _, to := range all {
				if to != from && from.CanTransitionTo(to) {
					t.Errorf("terminal %s -> %s must not be allowed", from, to)
				}
			}
		}
	}

	// Graph reachability: every state can eventually reach a terminal state.
	for _, start := range all {
		seen := map[ExecutionStatus]bool{start: true}
		queue := []ExecutionStatus{start}
		reachesTerminal := start.Terminal()
		for len(queue) > 0 && !reachesTerminal {
			cur := queue[0]
			queue = queue[1:]
			for _, next := range all {
				if next == cur || !cur.CanTransitionTo(next) || seen[next] {
					continue
				}
				if next.Terminal() {
					reachesTerminal = true
					break
				}
				seen[next] = true
				queue = append(queue, next)
			}
		}
		if !reachesTerminal {
			t.Errorf("%s has no path to a terminal state", start)
		}
	}
}

func TestDecodePayload(t *testing.T) {
	t.Parallel()

	payload, err := EncodePayload(ActivityCompleted{Name: "greet", Result: []byte(`{"ok":true}`)})
	if err != nil {
		t.Fatalf("EncodePayload: %v", err)
	}
	e := Event{Type: EventActivityCompleted, Payload: payload}
	got, err := DecodePayload[ActivityCompleted](e)
	if err != nil {
		t.Fatalf("DecodePayload: %v", err)
	}
	if got.Name != "greet" || string(got.Result) != `{"ok":true}` {
		t.Fatalf("unexpected payload: %+v", got)
	}
}
