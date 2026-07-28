package orderbook

import "testing"

func TestNoMatchWhenPricesDontCross(t *testing.T) {
	b := NewBook()
	trades := b.Submit(&Order{ID: 1, Side: Buy, Price: 100, Qty: 10})
	if len(trades) != 0 {
		t.Fatalf("expected no trades, got %d", len(trades))
	}
	trades = b.Submit(&Order{ID: 2, Side: Sell, Price: 105, Qty: 10})
	if len(trades) != 0 {
		t.Fatalf("expected no trades (spread not crossed), got %d", len(trades))
	}

	bid, _ := b.BestBid()
	ask, _ := b.BestAsk()
	if bid != 100 || ask != 105 {
		t.Fatalf("expected best bid=100 ask=105, got bid=%d ask=%d", bid, ask)
	}
}

func TestSimpleMatch(t *testing.T) {
	b := NewBook()
	b.Submit(&Order{ID: 1, Side: Sell, Price: 100, Qty: 10})

	trades := b.Submit(&Order{ID: 2, Side: Buy, Price: 100, Qty: 10})
	if len(trades) != 1 {
		t.Fatalf("expected 1 trade, got %d", len(trades))
	}
	tr := trades[0]
	if tr.Price != 100 || tr.Qty != 10 || tr.BuyOrderID != 2 || tr.SellOrderID != 1 {
		t.Fatalf("unexpected trade: %+v", tr)
	}

	if _, ok := b.BestAsk(); ok {
		t.Fatalf("expected ask side empty after full fill")
	}
}

func TestPartialFillRestsRemainder(t *testing.T) {
	b := NewBook()
	b.Submit(&Order{ID: 1, Side: Sell, Price: 100, Qty: 5})

	trades := b.Submit(&Order{ID: 2, Side: Buy, Price: 100, Qty: 10})
	if len(trades) != 1 || trades[0].Qty != 5 {
		t.Fatalf("expected single 5-qty trade, got %+v", trades)
	}

	bid, ok := b.BestBid()
	if !ok || bid != 100 {
		t.Fatalf("expected remaining 5 qty resting as bid at 100, got bid=%d ok=%v", bid, ok)
	}
}

func TestPriceTimePriority(t *testing.T) {
	b := NewBook()
	// Two resting sell orders at the same price; order 1 arrives first
	// and must be filled before order 2 (time priority).
	b.Submit(&Order{ID: 1, Side: Sell, Price: 100, Qty: 5})
	b.Submit(&Order{ID: 2, Side: Sell, Price: 100, Qty: 5})

	trades := b.Submit(&Order{ID: 3, Side: Buy, Price: 100, Qty: 5})
	if len(trades) != 1 {
		t.Fatalf("expected 1 trade, got %d", len(trades))
	}
	if trades[0].SellOrderID != 1 {
		t.Fatalf("expected earliest resting order (ID 1) to fill first, got SellOrderID=%d", trades[0].SellOrderID)
	}

	// Next incoming buy should match the second resting order.
	trades = b.Submit(&Order{ID: 4, Side: Buy, Price: 100, Qty: 5})
	if len(trades) != 1 || trades[0].SellOrderID != 2 {
		t.Fatalf("expected second resting order (ID 2) to fill next, got %+v", trades)
	}
}

func TestPricePriorityBeatsTimePriority(t *testing.T) {
	b := NewBook()
	// Worse-priced sell arrives first, better-priced sell arrives second.
	// The better price must still win despite arriving later.
	b.Submit(&Order{ID: 1, Side: Sell, Price: 102, Qty: 5})
	b.Submit(&Order{ID: 2, Side: Sell, Price: 100, Qty: 5})

	trades := b.Submit(&Order{ID: 3, Side: Buy, Price: 102, Qty: 5})
	if len(trades) != 1 || trades[0].SellOrderID != 2 || trades[0].Price != 100 {
		t.Fatalf("expected best-priced order (ID 2 @ 100) to fill first, got %+v", trades)
	}
}

func TestOrderWalksMultipleLevels(t *testing.T) {
	b := NewBook()
	b.Submit(&Order{ID: 1, Side: Sell, Price: 100, Qty: 5})
	b.Submit(&Order{ID: 2, Side: Sell, Price: 101, Qty: 5})

	trades := b.Submit(&Order{ID: 3, Side: Buy, Price: 101, Qty: 10})
	if len(trades) != 2 {
		t.Fatalf("expected 2 trades walking both levels, got %d: %+v", len(trades), trades)
	}
	if trades[0].Price != 100 || trades[1].Price != 101 {
		t.Fatalf("expected fills in price order 100 then 101, got %+v", trades)
	}
}

func TestCancel(t *testing.T) {
	b := NewBook()
	b.Submit(&Order{ID: 1, Side: Buy, Price: 100, Qty: 10})

	if !b.Cancel(1) {
		t.Fatalf("expected cancel to succeed")
	}
	if _, ok := b.BestBid(); ok {
		t.Fatalf("expected no resting bids after cancel")
	}
	if b.Cancel(1) {
		t.Fatalf("expected second cancel of same ID to fail")
	}
}

func TestCancelThenLevelStillMatchesOthers(t *testing.T) {
	b := NewBook()
	b.Submit(&Order{ID: 1, Side: Sell, Price: 100, Qty: 5})
	b.Submit(&Order{ID: 2, Side: Sell, Price: 100, Qty: 5})

	if !b.Cancel(1) {
		t.Fatalf("expected cancel to succeed")
	}

	trades := b.Submit(&Order{ID: 3, Side: Buy, Price: 100, Qty: 5})
	if len(trades) != 1 || trades[0].SellOrderID != 2 {
		t.Fatalf("expected remaining order (ID 2) to fill, got %+v", trades)
	}
}
