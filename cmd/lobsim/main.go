// Command lobsim runs a simulated high-frequency order flow through the
// matching engine and reports throughput and latency percentiles. It's
// the runnable demo companion to `go test -bench` — useful for showing
// end-to-end behavior (fills happening, queue depth, etc.) rather than
// just a benchmark number.
package main

import (
	"context"
	"flag"
	"fmt"
	"math/rand"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"lobsim/internal/engine"
	"lobsim/internal/orderbook"
)

func main() {
	var (
		numOrders   = flag.Int("orders", 200_000, "total number of orders to submit")
		numTraders  = flag.Int("traders", 16, "number of concurrent goroutines submitting orders")
		priceSpread = flag.Int("spread", 20, "number of distinct price ticks around the mid price")
	)
	flag.Parse()

	e := engine.New(4096)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go e.Run(ctx)

	fmt.Printf("Simulating %d orders across %d concurrent traders (price spread: %d ticks)…\n\n",
		*numOrders, *numTraders, *priceSpread)

	latencies := make([]time.Duration, *numOrders)
	var nextIdx int64
	var totalTrades int64

	var wg sync.WaitGroup
	start := time.Now()

	for t := 0; t < *numTraders; t++ {
		wg.Add(1)
		go func(seed int64) {
			defer wg.Done()
			rng := rand.New(rand.NewSource(seed))
			for {
				i := atomic.AddInt64(&nextIdx, 1) - 1
				if i >= int64(*numOrders) {
					return
				}

				side := orderbook.Buy
				if rng.Intn(2) == 0 {
					side = orderbook.Sell
				}
				price := int64(100 + rng.Intn(*priceSpread))
				qty := uint64(1 + rng.Intn(50))

				t0 := time.Now()
				res, _ := e.Submit(&orderbook.Order{Side: side, Price: price, Qty: qty})
				latencies[i] = time.Since(t0)

				if len(res.Trades) > 0 {
					atomic.AddInt64(&totalTrades, int64(len(res.Trades)))
				}
			}
		}(int64(t) + 1)
	}

	wg.Wait()
	elapsed := time.Since(start)

	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	p50 := latencies[len(latencies)*50/100]
	p95 := latencies[len(latencies)*95/100]
	p99 := latencies[len(latencies)*99/100]
	max := latencies[len(latencies)-1]

	fmt.Printf("Done in %v\n", elapsed)
	fmt.Printf("Throughput: %.0f orders/sec\n", float64(*numOrders)/elapsed.Seconds())
	fmt.Printf("Trades executed: %d\n\n", totalTrades)
	fmt.Printf("Per-order latency (Submit call, end to end):\n")
	fmt.Printf("  p50: %v\n", p50)
	fmt.Printf("  p95: %v\n", p95)
	fmt.Printf("  p99: %v\n", p99)
	fmt.Printf("  max: %v\n", max)
}
