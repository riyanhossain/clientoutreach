package safety

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// minGap is the shortest time NextSlot leaves between two sends.
const minGap = 90 * time.Second

// NextSlot returns when the next send for channel and action may go out: now,
// unless the last send was too recent. Inside working hours the gap after the
// last send is the working time left today divided by the sends left under
// today's cap, times a random factor from 0.6 to 1.4, and never under 90
// seconds, so sends spread across the day at irregular intervals. Outside
// working hours, with no cap left today, or when the gap runs past the end of
// today's window, it returns the start of the next working window. It counts
// every send on channel, as in version 1, even with a pool.
func (g *Guard) NextSlot(ctx context.Context, channel, action string) (time.Time, error) {
	return g.nextSlot(ctx, sender{channel: channel}, action)
}

// NextSlotFor is NextSlot for mailbox id of the pool: it counts only that
// mailbox's sends, against its own cap.
func (g *Guard) NextSlotFor(ctx context.Context, id int64, action string) (time.Time, error) {
	sd, err := g.mailboxSender(ctx, id)
	if err != nil {
		return time.Time{}, err
	}
	return g.nextSlot(ctx, sd, action)
}

func (g *Guard) nextSlot(ctx context.Context, sd sender, action string) (time.Time, error) {
	h, err := loadHours(ctx, g.settings)
	if err != nil {
		return time.Time{}, err
	}
	now := g.clock.Now()
	used, limit, err := usage(ctx, g.db, g.settings, sd, action, h, now)
	if err != nil {
		return time.Time{}, err
	}
	if used >= limit {
		return h.nextStart(h.at(now, 1, 0))
	}
	if !h.contains(now) {
		return h.nextStart(now)
	}
	last, err := g.lastSend(ctx, sd, action)
	if err != nil {
		return time.Time{}, err
	}
	end := h.at(now, 0, h.EndHour)
	factor := 0.6 + 0.8*g.random()
	gap := time.Duration(float64(end.Sub(now)) / float64(limit-used) * factor)
	slot := last.Add(max(gap, minGap))
	if slot.Before(now) {
		slot = now
	}
	if !slot.Before(end) {
		return h.nextStart(slot)
	}
	return slot, nil
}

// lastSend returns when sd's latest send of action that did not fail was
// begun, or the zero time when there is none.
func (g *Guard) lastSend(ctx context.Context, sd sender, action string) (time.Time, error) {
	cond, arg := sd.rows()
	var last sql.NullInt64
	err := g.db.QueryRowContext(ctx, `SELECT MAX(intent_at) FROM send_ledger
		WHERE `+cond+` AND action = ? AND failed_at IS NULL`, arg, action).Scan(&last)
	if err != nil {
		return time.Time{}, fmt.Errorf("reading the last %s/%s send: %w", sd, action, err)
	}
	return store.FromMs(last.Int64), nil
}

// hours is the owner's working hours with their time zone loaded. Days and
// windows are built with time.Date in that zone, never by adding 24 hours,
// so they stay right on the days daylight saving starts and ends.
type hours struct {
	settings.WorkingHours
	loc *time.Location
}

// loadHours reads the working hours from st and loads their time zone.
func loadHours(ctx context.Context, st *settings.Store) (hours, error) {
	w, err := st.WorkingHours(ctx)
	if err != nil {
		return hours{}, err
	}
	loc, err := time.LoadLocation(w.Timezone)
	if err != nil {
		return hours{}, fmt.Errorf("loading the working hours time zone: %w", err)
	}
	return hours{WorkingHours: w, loc: loc}, nil
}

// at returns hour o'clock on the local day that is days after t's.
func (h hours) at(t time.Time, days, hour int) time.Time {
	y, m, d := t.In(h.loc).Date()
	return time.Date(y, m, d+days, hour, 0, 0, 0, h.loc)
}

// contains reports whether t falls inside a working window.
func (h hours) contains(t time.Time) bool {
	return h.workday(t) && !t.Before(h.at(t, 0, h.StartHour)) && t.Before(h.at(t, 0, h.EndHour))
}

func (h hours) workday(t time.Time) bool {
	return slices.Contains(h.Weekdays, t.In(h.loc).Weekday())
}

// nextStart returns the earliest start of a working window at or after t.
// A week holds every weekday, so eight days always find one unless no listed
// weekday is real.
func (h hours) nextStart(t time.Time) (time.Time, error) {
	for days := range 8 {
		if start := h.at(t, days, h.StartHour); h.workday(start) && !start.Before(t) {
			return start, nil
		}
	}
	return time.Time{}, fmt.Errorf("working hours have no valid weekday in %v", h.Weekdays)
}

// daysBetween returns how many local calendar days b is after a.
func (h hours) daysBetween(a, b time.Time) int {
	ay, am, ad := a.In(h.loc).Date()
	by, bm, bd := b.In(h.loc).Date()
	days := time.Date(by, bm, bd, 0, 0, 0, 0, time.UTC).Sub(time.Date(ay, am, ad, 0, 0, 0, 0, time.UTC))
	return int(days / (24 * time.Hour))
}
