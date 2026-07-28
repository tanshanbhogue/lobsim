package orderbook

import "sync"

// indexEntry lets Cancel find and remove a resting order in O(1) without
// scanning any price level.
type indexEntry struct {
	level *PriceLevel
	idx   int
}

// Book is a single-instrument limit order book. It is NOT safe for
// concurrent use on its own — by design. See the engine package, which
// wraps a Book with a single-goroutine command loop so that all mutation
// happens on one goroutine while many callers can submit concurrently.
// This mirrors how real matching engines are built: a single
// authoritative core avoids lock contention on the hot path entirely
// and makes matching trivially deterministic and race-free.
type Book struct {
	bidHeap, askHeap     *priceHeap
	bidLevels, askLevels map[int64]*PriceLevel
	index                map[uint64]indexEntry
	seq                  uint64

	levelPool sync.Pool // recycles *PriceLevel objects as prices empty out and refill
}

func NewBook() *Book {
	b := &Book{
		bidHeap:   newBidHeap(),
		askHeap:   newAskHeap(),
		bidLevels: make(map[int64]*PriceLevel),
		askLevels: make(map[int64]*PriceLevel),
		index:     make(map[uint64]indexEntry),
	}
	b.levelPool.New = func() interface{} { return newPriceLevel(0) }
	return b
}

// releaseLevel returns an emptied PriceLevel to the pool for reuse
// instead of letting it (and its backing slice) be garbage collected.
func (b *Book) releaseLevel(lvl *PriceLevel) {
	b.levelPool.Put(lvl)
}

// acquireLevel gets a PriceLevel from the pool (or allocates one if the
// pool is empty) and resets it for the given price.
func (b *Book) acquireLevel(price int64) *PriceLevel {
	lvl := b.levelPool.Get().(*PriceLevel)
	lvl.reset(price)
	return lvl
}

// Submit matches an incoming order against the opposite side of the book
// using price-time priority, then rests any unfilled remainder on the
// book. Returns the trades generated (nil if none).
func (b *Book) Submit(o *Order) []Trade {
	b.seq++
	o.Seq = b.seq

	var trades []Trade

	if o.Side == Buy {
		trades = b.match(o, b.askHeap, b.askLevels, func(restPrice, incomingPrice int64) bool {
			return incomingPrice >= restPrice // buy crosses if bid >= best ask
		})
	} else {
		trades = b.match(o, b.bidHeap, b.bidLevels, func(restPrice, incomingPrice int64) bool {
			return incomingPrice <= restPrice // sell crosses if ask <= best bid
		})
	}

	if o.Qty > 0 {
		b.rest(o)
	}

	return trades
}

// match consumes resting orders from the opposite side's book while price
// still crosses and the incoming order has quantity left.
func (b *Book) match(incoming *Order, oppHeap *priceHeap, oppLevels map[int64]*PriceLevel, crosses func(restPrice, incomingPrice int64) bool) []Trade {
	var trades []Trade

	for incoming.Qty > 0 {
		bestPrice, ok := oppHeap.peekLive(oppLevels)
		if !ok || !crosses(bestPrice, incoming.Price) {
			break
		}

		level := oppLevels[bestPrice]
		for incoming.Qty > 0 && level.Len() > 0 {
			resting := level.front()

			fillQty := incoming.Qty
			if resting.Qty < fillQty {
				fillQty = resting.Qty
			}

			b.seq++
			var trade Trade
			if incoming.Side == Buy {
				trade = Trade{BuyOrderID: incoming.ID, SellOrderID: resting.ID, Price: bestPrice, Qty: fillQty, Seq: b.seq}
			} else {
				trade = Trade{BuyOrderID: resting.ID, SellOrderID: incoming.ID, Price: bestPrice, Qty: fillQty, Seq: b.seq}
			}
			trades = append(trades, trade)

			incoming.Qty -= fillQty
			resting.Qty -= fillQty

			if resting.Qty == 0 {
				level.removeFront()
				delete(b.index, resting.ID)
			}
		}

		if level.Len() == 0 {
			delete(oppLevels, bestPrice) // heap entry goes stale, lazily dropped later
			b.releaseLevel(level)
		}
	}

	return trades
}

// rest adds an order (with quantity remaining) onto its own side of the
// book at its limit price.
func (b *Book) rest(o *Order) {
	levels := b.bidLevels
	h := b.bidHeap
	if o.Side == Sell {
		levels = b.askLevels
		h = b.askHeap
	}

	level, exists := levels[o.Price]
	if !exists {
		level = b.acquireLevel(o.Price)
		levels[o.Price] = level
		h.pushPrice(o.Price)
	}

	idx := level.push(o)
	b.index[o.ID] = indexEntry{level: level, idx: idx}
}

// Cancel removes a resting order from the book. Returns false if the
// order wasn't found (already filled or already cancelled).
func (b *Book) Cancel(orderID uint64) bool {
	entry, ok := b.index[orderID]
	if !ok {
		return false
	}
	entry.level.removeAt(entry.idx)
	delete(b.index, orderID)
	return true
}

// BestBid and BestAsk report the current top of book, used for tests and
// for reporting/observability.
func (b *Book) BestBid() (price int64, ok bool) { return b.bidHeap.peekLive(b.bidLevels) }
func (b *Book) BestAsk() (price int64, ok bool) { return b.askHeap.peekLive(b.askLevels) }
