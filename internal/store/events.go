package store

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/lib/pq"
)

// One dedicated listener per API process, independent of the SQL pool.
// Events contain no titles, actor IDs or other personal data.
type shoppingEvents struct {
	dsn         string
	mu          sync.Mutex
	listener    *pq.Listener
	closed      bool
	subscribers map[chan struct{}]subscriber
}
type subscriber struct{ family, user int64 }

func (p *Postgres) SubscribeShopping(family, user int64) (<-chan struct{}, func()) {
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
		h.subscribers = make(map[chan struct{}]subscriber)
		h.listener = pq.NewListener(h.dsn, time.Second, 30*time.Second, nil)
		go h.run(h.listener)
	}
	ch := make(chan struct{}, 1)
	h.subscribers[ch] = subscriber{family, user}
	return ch, func() { h.mu.Lock(); delete(h.subscribers, ch); h.mu.Unlock() }
}

func (h *shoppingEvents) run(l *pq.Listener) {
	if l.Listen("shopping_changed") != nil {
		return
	}
	// Cover the gap before LISTEN was established. nil means a reconnect,
	// so refresh every active family even if some notifications were missed.
	h.broadcast(0)
	for n := range l.Notify {
		if n == nil {
			h.broadcast(0)
			continue
		}
		if family, err := strconv.ParseInt(n.Extra, 10, 64); err == nil && family > 0 {
			h.broadcast(family)
		}
	}
}
func (h *shoppingEvents) broadcast(family int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch, s := range h.subscribers {
		if family == 0 || family == s.family {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
	}
}
func (h *shoppingEvents) close() {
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

func (p *Postgres) ShoppingAccess(ctx context.Context, family, user int64, hash []byte) bool {
	var valid bool
	err := p.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM sessions s JOIN family_members m ON m.user_id=s.user_id
 WHERE s.token_hash=$1 AND s.revoked_at IS NULL AND s.expires_at>now() AND s.user_id=$2 AND m.family_id=$3 AND NOT m.removed)`, hash, user, family).Scan(&valid)
	return err == nil && valid
}
