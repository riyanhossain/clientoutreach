package web

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// costDays is how many days, today included, the Costs screen covers.
const costDays = 30

type costsView struct {
	Today, Budget, Percent string
	Spent, LeftToday       string
	Calls                  int
	PerQualified           costPer
	PerPositive            costPer
	Chart                  spendChart
	Peak                   string // empty when nothing was spent
	Tasks, Models          []spendRow
}

type costPer struct{ Value, Note string }

type spendRow struct {
	Name, Detail string
	Calls        int
	Cost         string
}

func (s *Server) costs(w http.ResponseWriter, r *http.Request) {
	v, err := s.costsView(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "costs", v)
}

func (s *Server) costsView(ctx context.Context) (costsView, error) {
	now, err := s.now(ctx)
	if err != nil {
		return costsView{}, err
	}
	today := dayStart(now)
	since := today.AddDate(0, 0, 1-costDays)
	spentToday, err := llm.SpendSince(ctx, s.d.DB, today)
	if err != nil {
		return costsView{}, err
	}
	spent, err := llm.SpendSince(ctx, s.d.DB, since)
	if err != nil {
		return costsView{}, err
	}
	budget, err := s.d.Settings.DailyBudgetMicros(ctx)
	if err != nil {
		return costsView{}, err
	}
	perDay, err := s.spendPerDay(ctx, since)
	if err != nil {
		return costsView{}, err
	}
	v := costsView{Today: money(spentToday), Budget: money(budget), Spent: money(spent),
		LeftToday: money(max(budget-spentToday, 0)), Chart: drawSpend(perDay, since)}
	if budget > 0 {
		v.Percent = fmt.Sprintf("%d%%", spentToday*100/budget)
	}
	if peak := slices.Max(perDay); peak > 0 {
		v.Peak = fmt.Sprintf("Highest day %s, on %s", money(peak), since.AddDate(0, 0, slices.Index(perDay, peak)).Format("Mon 2 Jan"))
	}
	if v.Tasks, err = s.spendByTask(ctx, since); err != nil {
		return costsView{}, err
	}
	for _, t := range v.Tasks {
		v.Calls += t.Calls
	}
	if v.Models, err = s.spendByModel(ctx, since); err != nil {
		return costsView{}, err
	}
	qualified, positive, err := s.countStages(ctx, since)
	if err != nil {
		return costsView{}, err
	}
	v.PerQualified = per(spent, qualified, "qualified")
	v.PerPositive = per(spent, positive, "positive")
	return v, nil
}

// per divides spend by a count of leads, or shows "—" when there are none.
func per(spent int64, n int, stage string) costPer {
	if n == 0 {
		return costPer{Value: "—", Note: "none " + stage + " in 30 days"}
	}
	return costPer{Value: money(spent / int64(n)), Note: fmt.Sprintf("%s spent, %d %s", money(spent), n, stage)}
}

// spendPerDay totals spend for each of the costDays days starting at since,
// in since's timezone.
func (s *Server) spendPerDay(ctx context.Context, since time.Time) ([]int64, error) {
	rows, err := s.d.DB.QueryContext(ctx, `SELECT at, cost_micros FROM llm_calls WHERE at >= ?`, store.Ms(since))
	if err != nil {
		return nil, fmt.Errorf("reading spend per day: %w", err)
	}
	defer rows.Close()
	perDay := make([]int64, costDays)
	for rows.Next() {
		var at, cost int64
		if err := rows.Scan(&at, &cost); err != nil {
			return nil, fmt.Errorf("reading spend per day: %w", err)
		}
		// Rounding absorbs the 23- and 25-hour days of a clock change.
		i := int(math.Round(dayStart(store.FromMs(at).In(since.Location())).Sub(since).Hours() / 24))
		if i >= 0 && i < costDays {
			perDay[i] += cost
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading spend per day: %w", err)
	}
	return perDay, nil
}

func (s *Server) spendByTask(ctx context.Context, since time.Time) ([]spendRow, error) {
	rows, err := s.d.DB.QueryContext(ctx, `SELECT task, '', COUNT(*), SUM(cost_micros) FROM llm_calls
		WHERE at >= ? GROUP BY task ORDER BY SUM(cost_micros) DESC, task`, store.Ms(since))
	if err != nil {
		return nil, fmt.Errorf("reading spend by task: %w", err)
	}
	return scanSpend(rows, taskName)
}

// spendByModel lists each model with the tasks it was used for.
func (s *Server) spendByModel(ctx context.Context, since time.Time) ([]spendRow, error) {
	rows, err := s.d.DB.QueryContext(ctx, `SELECT model, GROUP_CONCAT(DISTINCT task), COUNT(*), SUM(cost_micros)
		FROM llm_calls WHERE at >= ? GROUP BY model ORDER BY SUM(cost_micros) DESC, model`, store.Ms(since))
	if err != nil {
		return nil, fmt.Errorf("reading spend by model: %w", err)
	}
	return scanSpend(rows, func(model string) string { return model })
}

// scanSpend reads rows of (name, comma-separated tasks, calls, cost).
func scanSpend(rows *sql.Rows, name func(string) string) ([]spendRow, error) {
	defer rows.Close()
	var out []spendRow
	for rows.Next() {
		var key, tasks string
		var calls int
		var cost int64
		if err := rows.Scan(&key, &tasks, &calls, &cost); err != nil {
			return nil, fmt.Errorf("reading spend: %w", err)
		}
		var used []string
		for _, t := range strings.Split(tasks, ",") {
			if t != "" {
				used = append(used, taskName(t))
			}
		}
		slices.Sort(used)
		out = append(out, spendRow{Name: name(key), Detail: strings.Join(used, ", "), Calls: calls, Cost: money(cost)})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading spend: %w", err)
	}
	return out, nil
}

// countStages counts the leads moved to qualified and to positive since since.
func (s *Server) countStages(ctx context.Context, since time.Time) (qualified, positive int, err error) {
	err = s.d.DB.QueryRowContext(ctx, `SELECT
			COUNT(*) FILTER (WHERE json_extract(detail_json, '$.to') = 'qualified'),
			COUNT(*) FILTER (WHERE json_extract(detail_json, '$.to') = 'positive')
		FROM actions WHERE type = ? AND at >= ?`, actionlog.LeadStageChanged, store.Ms(since)).Scan(&qualified, &positive)
	if err != nil {
		return 0, 0, fmt.Errorf("counting stage changes: %w", err)
	}
	return qualified, positive, nil
}

// money is millionths of a dollar as dollars and cents, rounded to the cent.
func money(micros int64) string {
	cents := (micros + 5_000) / 10_000
	return fmt.Sprintf("$%d.%02d", cents/100, cents%100)
}

// taskName is the owner's name for an llm.Task.
func taskName(task string) string {
	switch llm.Task(task) {
	case "score":
		return "Scoring leads"
	case "classify":
		return "Classifying replies"
	case "extract":
		return "Reading sites"
	case "draft":
		return "Drafting sequences"
	case "reply":
		return "Drafting replies"
	case "review":
		return "Reviewing drafts"
	case "plan":
		return "Planning strategies"
	default:
		return task
	}
}
