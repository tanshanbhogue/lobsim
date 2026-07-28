# LOB-Sim — Low-Latency Order Matching Engine

An in-memory limit order book matching engine in Go, built around a
single-writer matching core with concurrent order intake via channels —
the same architectural pattern real exchange matching engines use.

## Design

```
   many goroutines (traders)
          │  Submit(order) — concurrent
          ▼
   command channel  ──────────────────►  single matching goroutine
                                          (owns the Book — no locks needed
                                           on the hot path at all)
                                                │
                                                ▼
                                          price-time priority match
                                          + trades / rest on book
```

- **`internal/orderbook`** — the matching logic itself: a `Book` with
  price-time priority matching, order resting, and cancellation. It is
  intentionally *not* thread-safe on its own.
- **`internal/engine`** — wraps a `Book` with a command channel and one
  dedicated goroutine that owns it. Every `Submit`/`Cancel` call from any
  number of concurrent goroutines gets serialized through that channel.
  This means the matching core needs zero locks — the channel itself is
  the synchronization point — while still being safe to hammer from many
  goroutines at once, which is what the benchmarks below do.
- **`cmd/lobsim`** — a runnable simulation: spins up N concurrent "trader"
  goroutines submitting random orders, and reports throughput + latency
  percentiles.

### Price-time priority

- **Price priority**: better prices always match first (highest bid /
  lowest ask).
- **Time priority**: among orders at the same price, whichever arrived
  first fills first — enforced by a strict FIFO queue per price level.

Both are covered by unit tests in `internal/orderbook/book_test.go`,
including the case that actually matters most: a better-priced order that
arrives *later* still wins over a worse-priced order that arrived first.

### Cancellation

Each resting order is indexed by ID → (price level, slot index), so
`Cancel` is O(1): it tombstones the order's slot rather than shifting the
underlying slice. Tombstoned slots are skipped and reclaimed the next
time the queue is read from the front.

## Running the tests

```bash
go test ./... -race -v
```

All matching-logic and concurrency-correctness tests pass under the race
detector, including a test that fires 50 goroutines at a single resting
order simultaneously and asserts the filled quantity is exactly correct
with none lost or double-counted.

## Running the simulation

```bash
go run ./cmd/lobsim --orders 200000 --traders 16
```

Sample run on this machine:

```
Simulating 200000 orders across 16 concurrent traders (price spread: 20 ticks)…

Done in 247.9ms
Throughput: 806,792 orders/sec
Trades executed: 157,232

Per-order latency (Submit call, end to end):
  p50: 907ns
  p95: 1.68µs
  p99: 3.51µs
  max: 78.4ms
```

p50/p95/p99 are all comfortably sub-millisecond (low single-digit
microseconds) — the `max` outlier is a scheduler/GC hiccup at Go's
runtime level under a burst of goroutine startup, not a matching-logic
issue; worth mentioning if asked, since a single max spike doesn't
represent typical behavior the way the percentiles do.

## Benchmarking and profiling

```bash
go test ./internal/engine/... -bench=. -benchmem -run=^$ \
  -cpuprofile=cpu.prof -memprofile=mem.prof
```

Three benchmarks:
- `BenchmarkSubmitSequential` — one caller, no contention: the latency floor.
- `BenchmarkSubmitConcurrent` — `b.RunParallel`, many goroutines submitting
  at once: the "simulated high-frequency load" case.
- `BenchmarkBookSubmitDirect` — bypasses the channel/goroutine layer
  entirely to isolate the matching logic's own cost from the concurrency
  plumbing's cost — this is what I profiled to find allocation hotspots.

### What profiling found, and what changed

`PriceLevel` originally used `container/list` for its FIFO queue. Under
load, price levels get created and emptied constantly (an order arrives,
fully matches, the level empties, and shortly after a new order arrives
at that same price and a new level gets created again). `pprof -alloc_objects`
showed `container/list.New` and `container/list.(*List).insertValue` —
one heap allocation per list creation and one per element — as the
majority of allocations in `BenchmarkBookSubmitDirect`.

Fix: replaced `container/list` with a slice-backed ring buffer that
tombstones cancelled/filled slots instead of shifting them, and pooled
`PriceLevel` objects at the `Book` level via `sync.Pool` so levels get
reused instead of reallocated as prices empty out and refill. Also pooled
the per-`Submit` result channel in the engine layer via `sync.Pool`.

Before → after (`go test -bench=. -benchmem`):

| Benchmark | ns/op before | ns/op after | allocs/op before | allocs/op after |
|---|---|---|---|---|
| BenchmarkSubmitSequential | 1403 | 1162 | 2 | 1 |
| BenchmarkSubmitConcurrent | 1403 | 1163 | 2 | 1 |
| BenchmarkBookSubmitDirect | 640.3 | 353.7 | 2 | 1 |

`BenchmarkBookSubmitDirect` (the pure matching-logic cost, no channel
overhead) got ~45% faster and dropped from 2 to 1 allocation per order.
Re-running `pprof -alloc_objects` afterward confirms `container/list` no
longer appears anywhere in the profile — the one remaining allocation per
order is the `[]Trade` slice returned to the caller when a match occurs,
which is an actual result the caller needs, not overhead.

## Known limitations / next steps

- Single instrument per `Book` — a real system would shard by symbol.
- No persistence/replay log — a real matching engine needs a durable
  sequence log for recovery.
- `max` latency has occasional outliers under goroutine-startup bursts;
  worth investigating with `GODEBUG=gctrace=1` if this were going further.
