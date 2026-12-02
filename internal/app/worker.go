package app

import (
	"context"
	"log/slog"
	"time"
)

func (a *App) Work(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if e := a.Tick(ctx); e != nil {
				slog.Error("worker tick failed", "error", e)
			}
		}
	}
}
func (a *App) Tick(ctx context.Context) error {
	rows, e := a.DB.Query(ctx, "SELECT id::text FROM organizations ORDER BY id")
	if e != nil {
		return e
	}
	orgs := []string{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return e
		}
		orgs = append(orgs, id)
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return e
	}
	for _, org := range orgs {
		if e = a.tickOrg(ctx, org); e != nil {
			return e
		}
	}
	return nil
}
func (a *App) tickOrg(ctx context.Context, org string) error {
	tx, e := scoped(ctx, a.DB, org)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	// Lock assets before reservations everywhere, including recovery and waitlist offers.
	rows, e := tx.Query(ctx, "SELECT id::text FROM assets ORDER BY id FOR UPDATE SKIP LOCKED")
	if e != nil {
		return e
	}
	assets := []string{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return e
		}
		assets = append(assets, id)
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return e
	}
	for _, asset := range assets {
		expired, e := tx.Query(ctx, `UPDATE reservations SET status='expired',updated_at=now() WHERE asset_id=$1 AND ((status='offered' AND offer_expires_at<=now()) OR (status IN ('pending','confirmed','waitlisted') AND ends_at<=now())) RETURNING id::text`, asset)
		if e != nil {
			return e
		}
		ids := []string{}
		for expired.Next() {
			var id string
			if e = expired.Scan(&id); e != nil {
				expired.Close()
				return e
			}
			ids = append(ids, id)
		}
		expired.Close()
		if e = expired.Err(); e != nil {
			return e
		}
		for _, id := range ids {
			if e = event(ctx, tx, org, id, "", "expired"); e != nil {
				return e
			}
		}
		candidates, e := tx.Query(ctx, `SELECT w.id::text FROM reservations w WHERE w.asset_id=$1 AND w.status='waitlisted' AND w.starts_at>now() AND EXISTS(SELECT 1 FROM assets a WHERE a.id=w.asset_id AND a.enabled) AND NOT EXISTS(SELECT 1 FROM reservations r WHERE r.asset_id=w.asset_id AND ((r.status IN ('pending','confirmed','checked_out','offered') AND tstzrange(r.starts_at,r.ends_at,'[)') && tstzrange(w.starts_at,w.ends_at,'[)')) OR (r.status='checked_out' AND r.ends_at<now()))) ORDER BY w.created_at,w.id LIMIT 1`, asset)
		if e != nil {
			return e
		}
		ids = nil
		for candidates.Next() {
			var id string
			if e = candidates.Scan(&id); e != nil {
				candidates.Close()
				return e
			}
			ids = append(ids, id)
		}
		candidates.Close()
		if e = candidates.Err(); e != nil {
			return e
		}
		for _, id := range ids {
			_, e = tx.Exec(ctx, "UPDATE reservations SET status='offered',offer_expires_at=LEAST(now()+interval '30 minutes',starts_at),updated_at=now() WHERE id=$1", id)
			if e != nil {
				return e
			}
			if e = event(ctx, tx, org, id, "", "offered"); e != nil {
				return e
			}
		}
	}
	// Outbox delivery is transactional and deduplicated by event_id.
	_, e = tx.Exec(ctx, `INSERT INTO notifications(org_id,user_id,event_id,message) SELECT o.org_id,r.user_id,e.id,a.name || ': ' || replace(e.action,'_',' ') FROM outbox o JOIN events e ON e.id=o.event_id JOIN reservations r ON r.id=o.reservation_id JOIN assets a ON a.id=r.asset_id WHERE o.delivered_at IS NULL ON CONFLICT(event_id) DO NOTHING`)
	if e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, "UPDATE outbox SET delivered_at=now() WHERE delivered_at IS NULL"); e != nil {
		return e
	}
	return tx.Commit(ctx)
}
