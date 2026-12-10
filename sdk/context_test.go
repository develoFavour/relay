package sdk

import (
	"encoding/json"
	"math/rand"
	"testing"
	"time"

	"github.com/google/uuid"
)

// fakeExecutor is a minimal Executor for SDK-level tests.
type fakeExecutor struct {
	activities   []string
	compensation []bool
	result       json.RawMessage
	signal       json.RawMessage
	slept        []time.Duration
	cancelled    bool
}

func (f *fakeExecutor) Now() time.Time     { return time.Unix(0, 0).UTC() }
func (f *fakeExecutor) Rand() *rand.Rand   { return rand.New(rand.NewSource(1)) }
func (f *fakeExecutor) NewUUID() uuid.UUID { return uuid.Nil }
func (f *fakeExecutor) Cancelled() bool    { return f.cancelled }
func (f *fakeExecutor) Sleep(d time.Duration) error {
	f.slept = append(f.slept, d)
	return nil
}
func (f *fakeExecutor) Signal(string) (json.RawMessage, error) { return f.signal, nil }
func (f *fakeExecutor) Activity(name string, _ json.RawMessage, compensation bool) (json.RawMessage, error) {
	f.activities = append(f.activities, name)
	f.compensation = append(f.compensation, compensation)
	return f.result, nil
}

func TestContextActivityDecodesResult(t *testing.T) {
	t.Parallel()

	exec := &fakeExecutor{result: json.RawMessage(`{"message":"hi"}`)}
	ctx := NewContext(exec)

	var out struct {
		Message string `json:"message"`
	}
	if err := ctx.Activity("greet", map[string]string{"name": "favour"}).Get(&out); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if out.Message != "hi" {
		t.Fatalf("message = %q, want %q", out.Message, "hi")
	}
	if len(exec.activities) != 1 || exec.activities[0] != "greet" {
		t.Fatalf("unexpected activity calls: %v", exec.activities)
	}
}

func TestContextActivityNilResult(t *testing.T) {
	t.Parallel()

	ctx := NewContext(&fakeExecutor{})
	if err := ctx.Activity("noop", nil).Get(nil); err != nil {
		t.Fatalf("Get: %v", err)
	}
}

func TestContextSleepRejectsNegativeDuration(t *testing.T) {
	t.Parallel()

	ctx := NewContext(&fakeExecutor{})
	if err := ctx.Sleep(-time.Second); err == nil {
		t.Fatal("expected an error for a negative duration")
	}
}

func TestContextWaitForSignalDecodes(t *testing.T) {
	t.Parallel()

	ctx := NewContext(&fakeExecutor{signal: json.RawMessage(`{"approved":true}`)})
	var out struct {
		Approved bool `json:"approved"`
	}
	if err := ctx.WaitForSignal("approval").Get(&out); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !out.Approved {
		t.Fatal("approved = false, want true")
	}
}

func TestDecode(t *testing.T) {
	t.Parallel()

	type request struct {
		Name string `json:"name"`
	}
	got, err := Decode[request](json.RawMessage(`{"name":"x"}`))
	if err != nil || got.Name != "x" {
		t.Fatalf("Decode = %+v, %v", got, err)
	}
	if empty, err := Decode[request](nil); err != nil || empty.Name != "" {
		t.Fatalf("Decode(nil) = %+v, %v", empty, err)
	}
	if _, err := Decode[request](json.RawMessage(`{`)); err == nil {
		t.Fatal("expected an error for invalid JSON")
	}
}

func TestMarshalInput(t *testing.T) {
	t.Parallel()

	raw := json.RawMessage(`{"a":1}`)
	got, err := marshalInput(raw)
	if err != nil || string(got) != string(raw) {
		t.Fatalf("raw message should pass through, got %s err %v", got, err)
	}

	got, err = marshalInput(struct {
		Name string `json:"name"`
	}{Name: "x"})
	if err != nil || string(got) != `{"name":"x"}` {
		t.Fatalf("struct should marshal, got %s err %v", got, err)
	}

	if got, err := marshalInput(nil); err != nil || got != nil {
		t.Fatalf("nil input = %v, %v", got, err)
	}
}
