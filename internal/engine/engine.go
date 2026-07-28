// Package engine layers concurrency on top of a single order book. Many
// goroutines can call Submit/Cancel concurrently; internally, every
// command is funneled through one channel into a single goroutine that
// owns the Book. That goroutine is the only thing that ever touches book
// state, so the matching core itself needs no locks at all — the channel
// is the synchronization primitive.
package engine

import (
	"context"
	"sync"
	"sync/atomic"

	"lobsim/internal/orderbook"
)

type commandKind uint8

const (
	cmdSubmit commandKind = iota
	cmdCancel
)

type command struct {
	kind    commandKind
	order   *orderbook.Order
	orderID uint64
	result  chan Result
}

// Result is what a caller gets back for a Submit or Cancel call.
type Result struct {
	Trades    []orderbook.Trade
	Cancelled bool // only meaningful for Cancel calls
}

// Engine wraps a Book with a command channel and a dedicated matching
// goroutine.
type Engine struct {
	commands chan command
	book     *orderbook.Book
	nextID   uint64 // atomically incremented, so concurrent Submit callers never collide on order IDs

	resultPool sync.Pool // reuse Result channels across calls to cut per-order allocations
}

func New(bufferSize int) *Engine {
	e := &Engine{
		commands: make(chan command, bufferSize),
		book:     orderbook.NewBook(),
	}
	e.resultPool.New = func() interface{} {
		return make(chan Result, 1)
	}
	return e
}

// Run is the single matching goroutine. Call it once, typically with
// `go engine.Run(ctx)`. It exits when ctx is cancelled or the command
// channel is closed.
func (e *Engine) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case cmd, ok := <-e.commands:
			if !ok {
				return
			}
			e.process(cmd)
		}
	}
}

func (e *Engine) process(cmd command) {
	switch cmd.kind {
	case cmdSubmit:
		trades := e.book.Submit(cmd.order)
		cmd.result <- Result{Trades: trades}
	case cmdCancel:
		ok := e.book.Cancel(cmd.orderID)
		cmd.result <- Result{Cancelled: ok}
	}
}

// Submit assigns the order a unique ID, sends it to the matching
// goroutine, and blocks until it has been processed. Safe to call from
// many goroutines concurrently — that concurrency is exactly what's being
// exercised in the benchmarks.
func (e *Engine) Submit(o *orderbook.Order) (Result, uint64) {
	id := atomic.AddUint64(&e.nextID, 1)
	o.ID = id

	resCh := e.resultPool.Get().(chan Result)
	defer e.resultPool.Put(resCh)

	e.commands <- command{kind: cmdSubmit, order: o, result: resCh}
	res := <-resCh
	return res, id
}

// Cancel requests cancellation of a resting order and blocks until the
// matching goroutine has processed it.
func (e *Engine) Cancel(orderID uint64) Result {
	resCh := e.resultPool.Get().(chan Result)
	defer e.resultPool.Put(resCh)

	e.commands <- command{kind: cmdCancel, orderID: orderID, result: resCh}
	return <-resCh
}
