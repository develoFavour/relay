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
		{StatusPending, StatusCompleted, false},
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
