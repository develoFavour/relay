# Benchmarks

These are **local regression benchmarks**, not production capacity numbers.
They exist to show where time goes in the replay path and the Postgres store,
and to make future changes comparable on the same machine.

## What is measured

| Benchmark | File | What it does |
| --- | --- | --- |
| `BenchmarkReplayComplete/...` | `internal/engine/bench_test.go` | Rebuilds replay state from recorded history (JSON decode) and runs the workflow to its completion command, for 10 / 100 / 1000 activities and a 50-activity + 50-timer mix. |
| `BenchmarkReplayBlockedNext` | `internal/engine/bench_test.go` | Replays 100 recorded activities and stops at a new activity call, producing one `scheduleActivity` decision. |
| `BenchmarkIdempotencyKey` | `internal/engine/bench_test.go` | One deterministic per-activity SHA-256 key derivation. |
| `BenchmarkStoreAppendEvent` | `internal/store/postgres/bench_test.go` | One optimistic event append transaction (sequence guard + event insert). |
| `BenchmarkStoreAppendEventWithProjection` | `internal/store/postgres/bench_test.go` | The same append plus the cached `executions` projection update. |
| `BenchmarkStoreLoadEvents/events=...` | `internal/store/postgres/bench_test.go` | Reading a full history of 10 / 100 / 1000 events. |
| `BenchmarkStoreTaskLifecycle` | `internal/store/postgres/bench_test.go` | Enqueue one activity task through `AppendEvents`, claim it with `SKIP LOCKED`, complete it — one full queue cycle through the `Store` port. |
| `BenchmarkHTTPExecutionEndToEnd` | `internal/store/postgres/http_bench_test.go` | In-process HTTP API over loopback: `POST /executions`, workflow + activity tasks through Postgres and a live worker pool, poll until completed. |

`ReplayComplete` includes history decoding, so it is the cost of a full replay,
not a single function call. It is still the useful number: that is what a
worker pays each time it wakes an execution. The blocked benchmark shows what a
replay pays before persisting its next decision.

## How to reproduce

```powershell
# Start the local database if it is not running: docker compose up -d db
$env:TEST_DATABASE_URL = "postgres://relay:relay@localhost:5544/relay?sslmode=disable"
go test ./internal/engine -run '^$' -bench . -benchmem -benchtime=1s -count=3
go test ./internal/store/postgres -run '^$' -bench . -benchmem -benchtime=1s -count=3
```

On Linux/macOS use `export TEST_DATABASE_URL=...`. `make bench` runs both
packages; the Postgres benchmarks skip when `TEST_DATABASE_URL` is unset.

Only run database benchmarks while no `relayd` is running against the same
database: the benchmark fixture migrates and truncates the tables.

## Environment

Recorded **2026-12-18** on the development laptop:

- CPU: Intel Core i5-8365U, 4 cores / 8 logical processors, 1.60 GHz
- OS: Windows 10 Pro 21H2 (build 22000), amd64
- Go 1.27.2
- PostgreSQL 16.14 (`postgres:16-alpine`) in Docker Desktop 29.9.2, port-forwarded
  to `127.0.0.1:5544`, default `synchronous_commit = on`, Docker volume storage
- Commands above, `-count=3`; tables report the **median of the three runs**
  with the observed range in parentheses.

## Results: engine replay (pure in-process Go)

| Benchmark | Time per op | Bytes / op | Allocs / op |
| --- | ---: | ---: | ---: |
| Replay complete, 10 activities | 82 µs (81–117) | 10.7 KB | 98 |
| Replay complete, 100 activities | 646 µs (616–866) | 52.9 KB | 848 |
| Replay complete, 1000 activities | 5.62 ms (5.55–7.11) | 494 KB | 9,766 |
| Replay complete, 50 activities + 50 timers | 537 µs (497–689) | 42.7 KB | 634 |
| Replay 100 recorded, blocked on new activity | 591 µs (574–741) | 52.4 KB | 857 |
| Idempotency key derivation | 1.59 µs (1.58–1.86) | 310 B | 5 |

Replay scales linearly with history length: roughly 3–4 µs per recorded
event/activity call at these sizes, including JSON decoding and allocation of
fresh replay state. That is the expected shape for rebuilding state from the
event log. There is no caching of folded state across replays in v0.1; see
the architecture doc for that tradeoff.

## Results: Postgres store and queue

Each sequential operation includes its own transaction commit. On this setup
every commit fsyncs the WAL, and that flush dominates the write benchmarks.

| Benchmark | Median | Range | Bytes / op | Allocs / op |
| --- | ---: | ---: | ---: | ---: |
| Append event (no projection) | 14.4 ms | 8.5–15.8 ms | 1.9 KB | 58 |
| Append event + projection | 8.72 ms | 8.69–9.05 ms | 2.7 KB | 82 |
| Load 10 events | 1.08 ms | 0.89–1.88 ms | 7.8 KB | 123 |
| Load 100 events | 2.64 ms | 0.97–2.71 ms | 62.5 KB | 936 |
| Load 1000 events | 4.07 ms | 3.03–7.93 ms | 673 KB | 9,042 |
| Task lifecycle (enqueue + claim + complete) | 28.1 ms | 21.5–40.3 ms | 5.5 KB | 146 |
| HTTP execution end-to-end | 71.3 ms | 70.3–145.9 ms | 774 KB | ~10,300 |

## Honest caveats

- **Docker Desktop on Windows is a slow commit environment.** The container's
  WAL fsync through Docker Desktop storage costs several milliseconds, and the
  machine is a shared laptop; the range column is wide for that reason. The
  append benchmarks are dominated by that flush, not by Relay's SQL. A bare
  Linux Postgres on local SSD, or Neon over a network, will have a different
  (and in production, network-bound) profile. Do not quote these as production
  capacity numbers.
- **Sequential single-client latency, not throughput.** Every loop iteration
  waits for the previous commit. It does not exercise `SKIP LOCKED` contention,
  group commit, multiple workers, or horizontal scaling, so these numbers do
  not describe the queue's throughput.
- **`BenchmarkHTTPExecutionEndToEnd` includes test polling.** The API handler
  and worker pool run in one process over `httptest` loopback; each iteration
  polls the execution endpoint every 250 µs and the worker polls the queue
  every 500 µs until completion. It excludes Vercel/Render/Neon network hops
  and free-tier cold starts, and includes the polling overhead. Treat it as a
  local end-to-end latency smoke check, not a serving benchmark.
- **Engine numbers include test scaffolding.** Plans are built with the same
  `propOp` helper used by the replay property tests, and `runWorkflow` is
  called directly without HTTP or storage. They measure CPU replay work; the
  wall time of a real wake-up is replay plus Postgres load/append.
- **No memory or long-history stress.** Replay benchmarks stop at 1000
  activities; Postgres benchmarks use a single execution and a single local
  database. They do not measure SSD wear, table bloat, or retention behavior.
- The idempotency-key benchmark currently shows 5 allocs/op from formatting;
  the key itself is still deterministic and collision-resistant. It is a
  known micro-optimization candidate, not a correctness issue.

If a change makes a number dramatically worse on the same machine, investigate
before assuming the environment. If you need throughput or p99 latency
evidence, run a concurrent load test with a representative database over its
real network path and record that separately.
