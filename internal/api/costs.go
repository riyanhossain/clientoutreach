package api

import (
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

const costsDays = 30

type costsResponse struct {
	TodayMicros     int64             `json:"today_micros"`
	BudgetMicros    int64             `json:"budget_micros"`
	Spent30dMicros  int64             `json:"spent_30d_micros"`
	LeftTodayMicros int64             `json:"left_today_micros"`
	TodayPercent    int               `json:"today_percent"`
	Calls           int               `json:"calls"`
	PerQualified    costCountResponse `json:"per_qualified"`
	PerPositive     costCountResponse `json:"per_positive"`
	Peak            *costDayResponse  `json:"peak,omitempty"`
	Days            []costDayResponse `json:"days"`
	Tasks           []spendResponse   `json:"tasks"`
	Models          []spendResponse   `json:"models"`
	// CostUnknownCalls counts the calls whose reply carried no cost: each is
	// stored as zero, so the budget cannot count it.
	CostUnknownCalls int `json:"cost_unknown_calls"`
}

type costCountResponse struct {
	Count      int   `json:"count"`
	CostMicros int64 `json:"cost_micros"`
}

type costDayResponse struct {
	Date       string `json:"date"`
	CostMicros int64  `json:"cost_micros"`
}

type spendResponse struct {
	Name             string `json:"name"`
	Detail           string `json:"detail,omitempty"`
	Task             string `json:"task,omitempty"`
	Calls            int    `json:"calls"`
	CostMicros       int64  `json:"cost_micros"`
	CostUnknownCalls int    `json:"cost_unknown_calls"`
}

func (s *server) costs(w http.ResponseWriter, r *http.Request, a *app.App, svc app.Services) {
	now, err := screenNow(r, svc)
	if err != nil {
		internalError(w, r, err)
		return
	}
	today := dayStart(now)
	since := today.AddDate(0, 0, 1-costsDays)
	spentToday, err := llm.SpendSince(r.Context(), svc.DB, today)
	if err != nil {
		internalError(w, r, err)
		return
	}
	spent, err := llm.SpendSince(r.Context(), svc.DB, since)
	if err != nil {
		internalError(w, r, err)
		return
	}
	budget, err := svc.Settings.DailyBudgetMicros(r.Context())
	if err != nil {
		internalError(w, r, err)
		return
	}
	perDay, err := costsPerDay(r, svc, since, now.Location())
	if err != nil {
		internalError(w, r, err)
		return
	}
	tasks, calls, err := costsByTask(r, svc, since)
	if err != nil {
		internalError(w, r, err)
		return
	}
	models, err := costsByModel(r, svc, since)
	if err != nil {
		internalError(w, r, err)
		return
	}
	qualified, positive, err := costStageCounts(r, svc, since)
	if err != nil {
		internalError(w, r, err)
		return
	}

	response := costsResponse{
		TodayMicros: spentToday, BudgetMicros: budget, Spent30dMicros: spent,
		LeftTodayMicros: max(budget-spentToday, 0), Calls: calls,
		PerQualified: costCountResponse{Count: qualified, CostMicros: spent},
		PerPositive:  costCountResponse{Count: positive, CostMicros: spent},
		Days:         perDay, Tasks: tasks, Models: models, Peak: peakDay(perDay),
	}
	if budget > 0 {
		response.TodayPercent = int(spentToday * 100 / budget)
	}
	if err := markCostUnknown(r, svc, since, &response); err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func peakDay(days []costDayResponse) *costDayResponse {
	var peak *costDayResponse
	for _, day := range days {
		if day.CostMicros > 0 && (peak == nil || day.CostMicros > peak.CostMicros) {
			peakDay := day
			peak = &peakDay
		}
	}
	return peak
}

func screenNow(r *http.Request, svc app.Services) (time.Time, error) {
	hours, err := svc.Settings.WorkingHours(r.Context())
	if err != nil {
		return time.Time{}, fmt.Errorf("reading the owner's timezone: %w", err)
	}
	loc, err := time.LoadLocation(hours.Timezone)
	if err != nil {
		return time.Time{}, fmt.Errorf("loading timezone: %w", err)
	}
	return svc.Clock.Now().In(loc), nil
}

func dayStart(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func costsPerDay(r *http.Request, svc app.Services, since time.Time, loc *time.Location) ([]costDayResponse, error) {
	rows, err := svc.DB.QueryContext(r.Context(),
		`SELECT at, cost_micros FROM llm_calls WHERE at >= ?`, store.Ms(since))
	if err != nil {
		return nil, fmt.Errorf("reading spend per day: %w", err)
	}
	defer rows.Close()
	days := make([]costDayResponse, costsDays)
	for i := range days {
		days[i].Date = since.AddDate(0, 0, i).Format("2006-01-02")
	}
	for rows.Next() {
		var at, cost int64
		if err := rows.Scan(&at, &cost); err != nil {
			return nil, fmt.Errorf("reading spend per day: %w", err)
		}
		i := int(math.Round(dayStart(store.FromMs(at).In(loc)).Sub(since).Hours() / 24))
		if i >= 0 && i < len(days) {
			days[i].CostMicros += cost
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading spend per day: %w", err)
	}
	return days, nil
}

func costsByTask(r *http.Request, svc app.Services, since time.Time) ([]spendResponse, int, error) {
	rows, err := svc.DB.QueryContext(r.Context(), `SELECT task, COUNT(*), SUM(cost_micros) FROM llm_calls
		WHERE at >= ? GROUP BY task ORDER BY SUM(cost_micros) DESC, task`, store.Ms(since))
	if err != nil {
		return nil, 0, fmt.Errorf("reading spend by task: %w", err)
	}
	defer rows.Close()
	out := make([]spendResponse, 0)
	calls := 0
	for rows.Next() {
		var task string
		var row spendResponse
		if err := rows.Scan(&task, &row.Calls, &row.CostMicros); err != nil {
			return nil, 0, fmt.Errorf("reading spend by task: %w", err)
		}
		row.Task, row.Name = task, taskName(task)
		calls += row.Calls
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("reading spend by task: %w", err)
	}
	return out, calls, nil
}

func costsByModel(r *http.Request, svc app.Services, since time.Time) ([]spendResponse, error) {
	rows, err := svc.DB.QueryContext(r.Context(), `SELECT model, GROUP_CONCAT(DISTINCT task), COUNT(*), SUM(cost_micros)
		FROM llm_calls WHERE at >= ? GROUP BY model ORDER BY SUM(cost_micros) DESC, model`, store.Ms(since))
	if err != nil {
		return nil, fmt.Errorf("reading spend by model: %w", err)
	}
	defer rows.Close()
	out := make([]spendResponse, 0)
	for rows.Next() {
		var tasks string
		var row spendResponse
		if err := rows.Scan(&row.Name, &tasks, &row.Calls, &row.CostMicros); err != nil {
			return nil, fmt.Errorf("reading spend by model: %w", err)
		}
		var labels []string
		for _, task := range strings.Split(tasks, ",") {
			if task != "" {
				labels = append(labels, taskName(task))
			}
		}
		slices.Sort(labels)
		row.Detail = strings.Join(labels, ", ")
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading spend by model: %w", err)
	}
	return out, nil
}

// markCostUnknown counts, in total and on each task and model row, the
// calls since since whose reply carried no cost. llm_calls stores their cost
// as zero; their llm.call action says the cost was unknown.
func markCostUnknown(r *http.Request, svc app.Services, since time.Time, response *costsResponse) error {
	rows, err := svc.DB.QueryContext(r.Context(), `SELECT json_extract(detail_json, '$.task'), model, COUNT(*)
		FROM actions WHERE type = ? AND at >= ? AND json_extract(detail_json, '$.cost_unknown')
		GROUP BY 1, 2`, actionlog.LLMCall, store.Ms(since))
	if err != nil {
		return fmt.Errorf("counting calls of unknown cost: %w", err)
	}
	defer rows.Close()
	byTask, byModel := map[string]int{}, map[string]int{}
	for rows.Next() {
		var task, model string
		var n int
		if err := rows.Scan(&task, &model, &n); err != nil {
			return fmt.Errorf("counting calls of unknown cost: %w", err)
		}
		byTask[task] += n
		byModel[model] += n
		response.CostUnknownCalls += n
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("counting calls of unknown cost: %w", err)
	}
	for i := range response.Tasks {
		response.Tasks[i].CostUnknownCalls = byTask[response.Tasks[i].Task]
	}
	for i := range response.Models {
		response.Models[i].CostUnknownCalls = byModel[response.Models[i].Name]
	}
	return nil
}

func costStageCounts(r *http.Request, svc app.Services, since time.Time) (qualified, positive int, err error) {
	err = svc.DB.QueryRowContext(r.Context(), `SELECT
		COUNT(*) FILTER (WHERE json_extract(detail_json, '$.to') = 'qualified'),
		COUNT(*) FILTER (WHERE json_extract(detail_json, '$.to') = 'positive')
		FROM actions WHERE type = ? AND at >= ?`, actionlog.LeadStageChanged, store.Ms(since)).Scan(&qualified, &positive)
	if err != nil {
		return 0, 0, fmt.Errorf("counting stage changes: %w", err)
	}
	return qualified, positive, nil
}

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
