package store

import "testing"

func TestScopedHintsCoalesce(t *testing.T) {
	ch, legacy, foreign := make(chan ChangeScope, 1), make(chan ChangeScope, 1), make(chan ChangeScope, 1)
	h := familyEvents{subscribers: map[chan ChangeScope]subscriber{
		ch: {family: 1}, legacy: {family: 1, shoppingOnly: true}, foreign: {family: 2},
	}}
	h.broadcast(1, EntriesChanged)
	h.broadcast(1, EntriesChanged)
	if len(legacy) != 0 || len(foreign) != 0 || len(ch) != 1 {
		t.Fatal("unexpected fanout")
	}
	h.broadcast(1, ShoppingChanged)
	if <-ch != RefreshAll || <-legacy != ShoppingChanged || len(foreign) != 0 {
		t.Fatal("lost coalesced change")
	}
	h.broadcast(0, RefreshAll)
	if <-ch != RefreshAll || <-legacy != RefreshAll || <-foreign != RefreshAll {
		t.Fatal("reconnect")
	}
}
