package engine

import (
	"context"
	"sync"
	"testing"

	"lobsim/internal/orderbook"
)

func startEngine(t *testing.T) (*Engine, context.CancelFunc) {
	t.Helper()
	e := New(1024)
	ctx, cancel := context.WithCancel(context.Background())
	go e.Run(ctx)
	return e, cancel
}

func TestEngineBasicMatch(t *testing.T) {
	e, cancel := startEngine(t)
	defer cancel()

	_, sellID := e.Submit(&orderbook.Order{Side: orderbook.Sell, Price: 100, Qty: 10})
	res, _ := e.Submit(&orderbook.Order{Side: orderbook.Buy, Price: 100, Qty: 10})

	if len(res.Trades) != 1 {
		t.Fatalf("expected 1 trade, got %d", len(res.Trades))
	}
	if res.Trades[0].SellOrderID != sellID {
		t.Fatalf("expected trade against resting sell order %d, got %d", sellID, res.Trades[0].SellOrderID)
	}
}

func TestEngineCancel(t *testing.T) {
	e, cancel := startEngine(t)
	defer cancel()

	_, id := e.Submit(&orderbook.Order{Side: orderbook.Buy, Price: 100, Qty: 10})
	res := e.Cancel(id)
	if !res.Cancelled {
		t.Fatalf("expected cancel to succeed")
	}
}

// TestConcurrentSubmitNoLostOrRepeatedFills is the key correctness test:
// many goroutines hammer Submit concurrently, and every single unit of
// quantity must be accounted for exactly once — no double-fills, no lost
// quantity — despite the concurrent callers. This is what justifies the
// single-writer-goroutine design: the engine serializes everything
// through one channel, so this must hold no matter how many callers race
// to submit at once.
func TestConcurrentSubmitNoLostOrRepeatedFills(t *testing.T) {
	e, cancel := startEngine(t)
	defer cancel()

	const sellQty = 1000
	e.Submit(&orderbook.Order{Side: orderbook.Sell, Price: 100, Qty: sellQty})

	const numBuyers = 50
	const qtyPerBuyer = 20 // 50 * 20 = 1000, exactly matches the resting sell

	var wg sync.WaitGroup
	var mu sync.Mutex
	var totalFilled uint64

	for i := 0; i < numBuyers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, _ := e.Submit(&orderbook.Order{Side: orderbook.Buy, Price: 100, Qty: qtyPerBuyer})
			var filled uint64
			for _, tr := range res.Trades {
				filled += tr.Qty
			}
			mu.Lock()
			totalFilled += filled
			mu.Unlock()
		}()
	}
	wg.Wait()

	if totalFilled != sellQty {
		t.Fatalf("expected total filled quantity to equal resting sell qty %d, got %d", sellQty, totalFilled)
	}
}
