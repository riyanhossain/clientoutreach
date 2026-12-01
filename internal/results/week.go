package results

import (
	"context"
	"fmt"
	"time"
)

// WeekStart returns Monday 00:00 of t's week in working_hours' time zone,
// the owner's local week that reviews follow.
func (s *Service) WeekStart(ctx context.Context, t time.Time) (time.Time, error) {
	w, err := s.settings.WorkingHours(ctx)
	if err != nil {
		return time.Time{}, err
	}
	loc, err := time.LoadLocation(w.Timezone)
	if err != nil {
		return time.Time{}, fmt.Errorf("loading the working hours time zone: %w", err)
	}
	t = t.In(loc)
	back := (int(t.Weekday()) + 6) % 7 // days since Monday
	return time.Date(t.Year(), t.Month(), t.Day()-back, 0, 0, 0, 0, loc), nil
}
