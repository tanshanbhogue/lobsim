// Package orderbook implements an in-memory limit order book with
// price-time priority matching. It is deliberately single-threaded
// internally (see the engine package for how concurrency is layered on
// top) — that mirrors how real matching engines work: a single
// authoritative core guarantees deterministic, race-free matching, while
// concurrency lives at the intake/output boundary.
package orderbook

// Side is which side of the book an order rests on.
type Side uint8

const (
	Buy Side = iota
	Sell
)

func (s Side) String() string {
	if s == Buy {
		return "BUY"
	}
	return "SELL"
}

// Order is a limit order. Price is expressed in integer ticks (e.g.
// cents) rather than float64 to avoid floating-point rounding issues in
// price comparisons — standard practice in matching engines.
type Order struct {
	ID    uint64
	Side  Side
	Price int64
	Qty   uint64 // remaining quantity; mutated as the order fills
	Seq   uint64 // arrival sequence number, assigned by the book
}

// Trade is a single match between a resting order and an incoming order.
type Trade struct {
	BuyOrderID  uint64
	SellOrderID uint64
	Price       int64 // trades execute at the resting order's price
	Qty         uint64
	Seq         uint64 // sequence number of the trade itself
}
