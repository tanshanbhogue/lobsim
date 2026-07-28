package orderbook

// PriceLevel holds all resting orders at a single price, in strict
// arrival order (FIFO) — this is what gives "time priority" among orders
// that tie on price. New orders are appended at the back; matching always
// consumes from the front.
//
// This started out backed by container/list (one heap allocation per
// order for the list.Element, plus one for list.New() every time a level
// was created). Profiling BenchmarkBookSubmitDirect with pprof showed
// container/list accounted for the majority of allocations in the hot
// path — price levels get created and emptied constantly under matching
// load, so list.New() was firing on almost every order at a busy price.
// Swapping to a slice-backed ring with tombstoned cancellation, plus
// pooling PriceLevel objects at the Book level (see book.go), removes
// both of those allocation sources.
type PriceLevel struct {
	Price int64
	buf   []*Order // nil entries are tombstones (cancelled orders)
	head  int      // index of the first live order in buf
}

func newPriceLevel(price int64) *PriceLevel {
	return &PriceLevel{Price: price, buf: make([]*Order, 0, 8)}
}

// reset prepares a pooled PriceLevel for reuse at a new price without
// reallocating its backing array.
func (l *PriceLevel) reset(price int64) {
	l.Price = price
	l.buf = l.buf[:0]
	l.head = 0
}

// Len reports the number of live (non-tombstoned) orders. O(1) via a
// running count would be marginally faster, but Len is only called
// off the hot matching path (peekLive, tests), so this stays simple.
func (l *PriceLevel) Len() int {
	l.compactHead()
	return len(l.buf) - l.head
}

// compactHead advances head past any tombstoned (cancelled) entries at
// the front, and resets the slice to empty once fully drained so its
// capacity can be reused instead of growing unbounded.
func (l *PriceLevel) compactHead() {
	for l.head < len(l.buf) && l.buf[l.head] == nil {
		l.head++
	}
	if l.head == len(l.buf) {
		l.buf = l.buf[:0]
		l.head = 0
	}
}

// push appends an order to the back of the queue and returns its index,
// which the book's order index stores for O(1) cancellation later.
func (l *PriceLevel) push(o *Order) int {
	l.buf = append(l.buf, o)
	return len(l.buf) - 1
}

// front returns the oldest live resting order without removing it, or
// nil if the level has none left.
func (l *PriceLevel) front() *Order {
	l.compactHead()
	if l.head >= len(l.buf) {
		return nil
	}
	return l.buf[l.head]
}

// removeFront removes the current front order (used once it's fully
// filled during matching).
func (l *PriceLevel) removeFront() {
	if l.head < len(l.buf) {
		l.buf[l.head] = nil
		l.head++
	}
}

// removeAt tombstones the order at the given index (used for Cancel).
// O(1): we don't shift the slice, matching front()/compactHead() just
// skip over it.
func (l *PriceLevel) removeAt(idx int) {
	if idx >= 0 && idx < len(l.buf) {
		l.buf[idx] = nil
	}
}
