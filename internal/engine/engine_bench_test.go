package engine

import (
	"context"
	"math/rand"
	"testing"

	"lobsim/internal/orderbook"
)

// BenchmarkSubmitSequential measures the cost of a single Submit call end
// to end (channel send + matching + channel receive) with one caller —
// this is the pure per-order latency floor with no contention.
func BenchmarkSubmitSequential(b *testing.B) {
	e := New(1024)
	ctx, cancel := context.WithCancel(context.Background())
	go e.Run(ctx)
	defer cancel()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		side := orderbook.Buy
		if i%2 == 1 {
			side = orderbook.Sell
		}
		e.Submit(&orderbook.Order{Side: side, Price: int64(100 + i%5), Qty: 10})
	}
}

// BenchmarkSubmitConcurrent simulates high-frequency load: many goroutines
// submitting orders to the engine at once. b.RunParallel spins up
// GOMAXPROCS goroutines by default, each hammering Submit — this is the
// "simulated high-frequency load" the resume bullet refers to.
func BenchmarkSubmitConcurrent(b *testing.B) {
	e := New(4096)
	ctx, cancel := context.WithCancel(context.Background())
	go e.Run(ctx)
	defer cancel()

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		rng := rand.New(rand.NewSource(1))
		i := 0
		for pb.Next() {
			side := orderbook.Buy
			if i%2 == 1 {
				side = orderbook.Sell
			}
			price := int64(95 + rng.Intn(10))
			e.Submit(&orderbook.Order{Side: side, Price: price, Qty: 10})
			i++
		}
	})
}

// BenchmarkBookSubmitDirect bypasses the channel/goroutine layer entirely
// and benchmarks orderbook.Book.Submit directly. This isolates matching-
// logic cost from concurrency-plumbing cost, which is exactly what you
// want when using pprof to find allocation hotspots in the matching path
// itself rather than in the engine's channel handoff.
func BenchmarkBookSubmitDirect(b *testing.B) {
	book := orderbook.NewBook()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		side := orderbook.Buy
		if i%2 == 1 {
			side = orderbook.Sell
		}
		book.Submit(&orderbook.Order{ID: uint64(i), Side: side, Price: int64(100 + i%5), Qty: 10})
	}
}
