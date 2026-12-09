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
	activities []string
	result     json.RawMessage
}

func (f *fakeExecutor) Now() time.Time     { return time.Unix(0, 0).UTC() }
func (f *fakeExecutor) Rand() *rand.Rand   { return rand.New(rand.NewSource(1)) }
func (f *fakeExecutor) NewUUID() uuid.UUID { return uuid.Nil }
func (f *fakeExecutor) Activity(name string, input json.RawMessage) (json.RawMessage, error) {
	f.activities = append(f.activities, name)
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
