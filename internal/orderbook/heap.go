package orderbook

import "container/heap"

// priceHeap tracks candidate best prices for one side of the book. It uses
// lazy deletion: when a price level empties out we don't eagerly remove it
// from the heap (that would require O(log n) index tracking per level for
// little benefit at this scale) — we just leave the stale price in the
// heap and skip over it the next time we peek, discarding it then. The
// book's levels map is always the source of truth for whether a price is
// actually live.
type priceHeap struct {
	prices []int64
	less   func(a, b int64) bool
}

func newBidHeap() *priceHeap {
	// Bids: highest price is "best", so it's a max-heap.
	return &priceHeap{less: func(a, b int64) bool { return a > b }}
}

func newAskHeap() *priceHeap {
	// Asks: lowest price is "best", so it's a min-heap.
	return &priceHeap{less: func(a, b int64) bool { return a < b }}
}

func (h *priceHeap) Len() int           { return len(h.prices) }
func (h *priceHeap) Less(i, j int) bool { return h.less(h.prices[i], h.prices[j]) }
func (h *priceHeap) Swap(i, j int)      { h.prices[i], h.prices[j] = h.prices[j], h.prices[i] }
func (h *priceHeap) Push(x interface{}) { h.prices = append(h.prices, x.(int64)) }
func (h *priceHeap) Pop() interface{} {
	old := h.prices
	n := len(old)
	v := old[n-1]
	h.prices = old[:n-1]
	return v
}

func (h *priceHeap) pushPrice(p int64) { heap.Push(h, p) }

// peekLive returns the best price that still has a live (non-empty) level,
// discarding any stale entries it encounters along the way. ok is false if
// there is no live price left on this side.
func (h *priceHeap) peekLive(levels map[int64]*PriceLevel) (price int64, ok bool) {
	for h.Len() > 0 {
		top := h.prices[0]
		if lvl, exists := levels[top]; exists && lvl.Len() > 0 {
			return top, true
		}
		heap.Pop(h) // stale: level is gone or empty, drop it
	}
	return 0, false
}
