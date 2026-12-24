package store

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lib/pq"
)

// One dedicated listener per API process, independent of the SQL pool.
// Events contain no titles, actor IDs or other personal data.
type ChangeScope string

const (
	ShoppingChanged  ChangeScope = "shopping"
	EntriesChanged   ChangeScope = "entries"
	CalendarsChanged ChangeScope = "calendars"
	FamilyChanged    ChangeScope = "family"
	RefreshAll       ChangeScope = "all"
)

type familyEvents struct {
	dsn         string
	mu          sync.Mutex
	listener    *pq.Listener
	closed      bool
	ready       bool
	connected   atomic.Bool
	subscribers map[chan ChangeScope]subscriber
}
type subscriber struct {
	family, user int64
	shoppingOnly bool
}

func (p *Postgres) SubscribeFamily(family, user int64, shoppingOnly bool) (<-chan ChangeScope, func()) {
	h := &p.events
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || h.dsn == "" || len(h.subscribers) >= 512 {
		return nil, nil
	}
	count := 0
	for _, s := range h.subscribers {
		if s.user == user {
			count++
		}
	}
	if count >= 8 {
		return nil, nil
	}
	if h.listener == nil {
		h.subscribers = make(map[chan ChangeScope]subscriber)
		h.listener = pq.NewListener(h.dsn, time.Second, 30*time.Second, func(event pq.ListenerEventType, _ error) {
			h.connected.Store(event == pq.ListenerEventConnected || event == pq.ListenerEventReconnected)
		})
		go h.run(h.listener)
	}
	ch := make(chan ChangeScope, 1)
	h.subscribers[ch] = subscriber{family, user, shoppingOnly}
	if h.ready && !shoppingOnly {
		ch <- RefreshAll
	}
	return ch, func() { h.mu.Lock(); delete(h.subscribers, ch); h.mu.Unlock() }
}

func (h *familyEvents) run(l *pq.Listener) {
	if l.Listen("shopping_changed") != nil || l.Listen("family_changed") != nil {
		return
	}
	// Cover the gap before LISTEN was established. nil means a reconnect,
	// so refresh every active family even if some notifications were missed.
	h.broadcast(0, RefreshAll)
	for n := range l.Notify {
		if n == nil {
			h.broadcast(0, RefreshAll)
			continue
		}
		id, scope := n.Extra, ShoppingChanged
		if n.Channel == "family_changed" {
			raw, name, ok := strings.Cut(n.Extra, ":")
			id, scope = raw, ChangeScope(name)
			if !ok || (scope != EntriesChanged && scope != CalendarsChanged && scope != FamilyChanged) {
				continue
			}
		}
		if family, err := strconv.ParseInt(id, 10, 64); err == nil && family > 0 {
			h.broadcast(family, scope)
		}
	}
}

// A slow browser needs at most one pending hint. If scopes differ the next
// snapshot must cover both, even if the previous hint is still buffered.
func (h *familyEvents) broadcast(family int64, scope ChangeScope) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if family == 0 {
		h.ready = true
	}
	for ch, s := range h.subscribers {
		if family != 0 && (family != s.family || (s.shoppingOnly && scope != ShoppingChanged)) {
			continue
		}
		next := scope
		select {
		case prev := <-ch:
			if prev != scope {
				next = RefreshAll
			}
		default:
		}
		ch <- next // Only the broadcaster sends while h.mu is held.
	}
}

func (h *familyEvents) close() {
	h.mu.Lock()
	h.closed = true
	l := h.listener
	for ch := range h.subscribers {
		delete(h.subscribers, ch)
		close(ch)
	}
	h.mu.Unlock()
	if l != nil {
		_ = l.Close()
	}
}

func (p *Postgres) StreamAccess(ctx context.Context, family, user int64, hash []byte) bool {
	if !p.events.connected.Load() {
		return false
	}
	var valid bool
	err := p.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM sessions s JOIN family_members m ON m.user_id=s.user_id
 WHERE s.token_hash=$1 AND s.revoked_at IS NULL AND s.expires_at>now() AND s.user_id=$2 AND m.family_id=$3 AND NOT m.removed)`, hash, user, family).Scan(&valid)
	return err == nil && valid
}
