package engine

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func benchOps(activities, timers int) []propOp {
	ops := make([]propOp, 0, activities+timers)
	for a, t := 0, 0; a < activities || t < timers; {
		if a < activities {
			ops = append(ops, propOp{kind: "activity", name: propNames[a%len(propNames)]})
			a++
		}
		if t < timers {
			ops = append(ops, propOp{kind: "sleep", dur: time.Duration(t+1) * time.Second})
			t++
		}
	}
	return ops
}

// BenchmarkReplayComplete measures a full replay of a completed execution:
// rebuilding replay state from history and running workflow code against it
// until it returns a completion command.
func BenchmarkReplayComplete(b *testing.B) {
	cases := []struct {
		name               string
		activities, timers int
	}{
		{"activities=10", 10, 0},
		{"activities=100", 100, 0},
		{"activities=1000", 1000, 0},
		{"mixed=50+50", 50, 50},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			ops := benchOps(tc.activities, tc.timers)
			exec := propExecution(8000 + tc.activities*10 + tc.timers)
			history := planHistory(b, exec.ID, replayBase, ops)
			workflow := planWorkflow(ops)

			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				r, err := newReplay(exec, history)
				if err != nil {
					b.Fatalf("newReplay: %v", err)
				}
				cmds := runWorkflow(workflow, r, nil)
				if len(cmds) != 1 {
					b.Fatalf("got %d commands, want one completion", len(cmds))
				}
				if _, ok := cmds[0].(completeWorkflow); !ok {
					b.Fatalf("command = %T, want completeWorkflow", cmds[0])
				}
			}
		})
	}
}

// BenchmarkReplayBlockedNext measures re-replaying an execution with 100
// recorded activities before it reaches a new activity not in history and
// blocks on the new schedule decision.
func BenchmarkReplayBlockedNext(b *testing.B) {
	ops := benchOps(101, 0)
	exec := propExecution(9000)
	history := planHistory(b, exec.ID, replayBase, ops[:100])
	workflow := planWorkflow(ops)

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		r, err := newReplay(exec, history)
		if err != nil {
			b.Fatalf("newReplay: %v", err)
		}
		cmds := runWorkflow(workflow, r, nil)
		if len(cmds) != 1 {
			b.Fatalf("got %d commands, want one schedule", len(cmds))
		}
		sched, ok := cmds[0].(scheduleActivity)
		if !ok {
			b.Fatalf("command = %T, want scheduleActivity", cmds[0])
		}
		if want := idempotencyKey(exec.ID, 100, sched.name); sched.idempotencyKey != want {
			b.Fatalf("idempotency key = %q, want %q", sched.idempotencyKey, want)
		}
	}
}

var benchKeySink string

// BenchmarkIdempotencyKey measures deriving the per-activity SHA-256 key.
func BenchmarkIdempotencyKey(b *testing.B) {
	execID := uuid.MustParse("11111111-1111-1111-1111-111111111111")

	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		benchKeySink = idempotencyKey(execID, i%1000, "bench.activity")
	}
}
