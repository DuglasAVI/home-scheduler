package store

import (
	"context"
	"strconv"
	"time"
)

// Only the private owner command can issue a probe. No bot secrets or
// Telegram launch payloads are transferred between the worker and the API.
func ProbeKey(owner int64) string { return "miniapp_probe:" + strconv.FormatInt(owner, 10) }

func (p *Postgres) PendingProbe(ctx context.Context, owner int64) (int64, time.Time, error) {
	var bot int64
	var issued time.Time
	err := p.db.QueryRowContext(ctx, "SELECT value,updated_at FROM worker_state WHERE key=$1 AND updated_at>now()-interval '5 minutes'", ProbeKey(owner)).Scan(&bot, &issued)
	return bot, issued, err
}

func (p *Postgres) ConsumeProbe(ctx context.Context, owner int64, issued time.Time) error {
	var ok bool
	return p.db.QueryRowContext(ctx, `DELETE FROM worker_state WHERE key=$1 AND updated_at=$2 AND updated_at>now()-interval '5 minutes'
 AND EXISTS (SELECT 1 FROM dictation_links JOIN family_members USING(family_id,user_id) WHERE telegram_id=$3 AND NOT removed)
 RETURNING true`, ProbeKey(owner), issued, owner).Scan(&ok)
}
