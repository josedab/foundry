// Package schedule provides cron-based workflow scheduling with timezone support,
// catch-up policies, and overlap prevention.
package schedule

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// OverlapPolicy defines behavior when a scheduled run overlaps with an active execution.
type OverlapPolicy string

const (
	OverlapSkip           OverlapPolicy = "skip"            // Skip the run if previous is still active
	OverlapQueue          OverlapPolicy = "queue"            // Queue for later execution
	OverlapCancelPrevious OverlapPolicy = "cancel_previous"  // Cancel the previous and start new
)

// Schedule represents a cron-scheduled workflow.
type Schedule struct {
	ID            string        `json:"id"`
	WorkflowID    string        `json:"workflow_id"`
	CronExpr      string        `json:"cron_expr"`
	Timezone      string        `json:"timezone"`
	Enabled       bool          `json:"enabled"`
	OverlapPolicy OverlapPolicy `json:"overlap_policy"`
	CatchUp       bool          `json:"catch_up"`
	LastRunAt     *time.Time    `json:"last_run_at,omitempty"`
	NextRunAt     *time.Time    `json:"next_run_at,omitempty"`
	CreatedAt     time.Time     `json:"created_at"`
	UpdatedAt     time.Time     `json:"updated_at"`
}

// Store defines persistence operations for schedules.
type Store interface {
	CreateSchedule(ctx context.Context, s *Schedule) error
	GetSchedule(ctx context.Context, id string) (*Schedule, error)
	UpdateSchedule(ctx context.Context, s *Schedule) error
	DeleteSchedule(ctx context.Context, id string) error
	ListSchedules(ctx context.Context) ([]*Schedule, error)
	DueSchedules(ctx context.Context, now time.Time) ([]*Schedule, error)
}

// WorkflowTrigger is called when a schedule fires.
type WorkflowTrigger func(ctx context.Context, workflowID string) error

// Manager manages scheduled workflow executions.
type Manager struct {
	store   Store
	trigger WorkflowTrigger
	logger  *slog.Logger
	mu      sync.Mutex
}

// NewManager creates a schedule manager.
func NewManager(store Store, trigger WorkflowTrigger, logger *slog.Logger) *Manager {
	return &Manager{
		store:   store,
		trigger: trigger,
		logger:  logger,
	}
}

// CreateSchedule creates a new schedule from a cron expression.
func (m *Manager) CreateSchedule(ctx context.Context, workflowID, cronExpr, timezone string, overlapPolicy OverlapPolicy, catchUp bool) (*Schedule, error) {
	if err := ValidateCron(cronExpr); err != nil {
		return nil, fmt.Errorf("invalid cron expression: %w", err)
	}

	if timezone == "" {
		timezone = "UTC"
	}
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return nil, fmt.Errorf("invalid timezone %q: %w", timezone, err)
	}

	if overlapPolicy == "" {
		overlapPolicy = OverlapSkip
	}

	now := time.Now().In(loc)
	nextRun, err := NextCronTime(cronExpr, now)
	if err != nil {
		return nil, fmt.Errorf("calculating next run: %w", err)
	}

	s := &Schedule{
		ID:            uuid.New().String(),
		WorkflowID:    workflowID,
		CronExpr:      cronExpr,
		Timezone:      timezone,
		Enabled:       true,
		OverlapPolicy: overlapPolicy,
		CatchUp:       catchUp,
		NextRunAt:     &nextRun,
		CreatedAt:     time.Now().UTC(),
		UpdatedAt:     time.Now().UTC(),
	}

	if err := m.store.CreateSchedule(ctx, s); err != nil {
		return nil, fmt.Errorf("storing schedule: %w", err)
	}

	m.logger.Info("schedule created",
		slog.String("schedule_id", s.ID),
		slog.String("workflow_id", workflowID),
		slog.String("cron", cronExpr),
		slog.String("next_run", nextRun.Format(time.RFC3339)))

	return s, nil
}

// Tick checks for due schedules and triggers workflow executions.
func (m *Manager) Tick(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now().UTC()
	due, err := m.store.DueSchedules(ctx, now)
	if err != nil {
		return fmt.Errorf("querying due schedules: %w", err)
	}

	for _, s := range due {
		if !s.Enabled {
			continue
		}

		m.logger.Info("triggering scheduled workflow",
			slog.String("schedule_id", s.ID),
			slog.String("workflow_id", s.WorkflowID))

		if err := m.trigger(ctx, s.WorkflowID); err != nil {
			m.logger.Error("failed to trigger scheduled workflow",
				slog.String("schedule_id", s.ID),
				slog.String("error", err.Error()))
			continue
		}

		// Update schedule timing
		loc, err := time.LoadLocation(s.Timezone)
		if err != nil {
			m.logger.Warn("invalid timezone, using UTC",
				slog.String("schedule_id", s.ID),
				slog.String("timezone", s.Timezone),
				slog.String("error", err.Error()))
			loc = time.UTC
		}
		if loc == nil {
			loc = time.UTC
		}
		nowInTZ := now.In(loc)
		s.LastRunAt = &now
		nextRun, err := NextCronTime(s.CronExpr, nowInTZ)
		if err != nil {
			m.logger.Error("failed to calculate next run",
				slog.String("schedule_id", s.ID),
				slog.String("error", err.Error()))
			continue
		}
		s.NextRunAt = &nextRun
		s.UpdatedAt = time.Now().UTC()

		if err := m.store.UpdateSchedule(ctx, s); err != nil {
			m.logger.Error("failed to update schedule",
				slog.String("schedule_id", s.ID),
				slog.String("error", err.Error()))
		}
	}

	return nil
}

// ValidateCron validates a simplified cron expression (5 fields: min hour dom month dow).
func ValidateCron(expr string) error {
	fields := strings.Fields(expr)
	if len(fields) != 5 {
		return fmt.Errorf("cron expression must have 5 fields (minute hour day-of-month month day-of-week), got %d", len(fields))
	}

	limits := []struct{ min, max int }{
		{0, 59}, // minute
		{0, 23}, // hour
		{1, 31}, // day of month
		{1, 12}, // month
		{0, 7},  // day of week (0 and 7 are Sunday)
	}

	for i, field := range fields {
		if err := validateCronField(field, limits[i].min, limits[i].max); err != nil {
			return fmt.Errorf("field %d (%s): %w", i+1, field, err)
		}
	}
	return nil
}

func validateCronField(field string, min, max int) error {
	if field == "*" {
		return nil
	}
	// Handle */N
	if strings.HasPrefix(field, "*/") {
		n, err := strconv.Atoi(field[2:])
		if err != nil || n <= 0 {
			return fmt.Errorf("invalid step value: %s", field)
		}
		return nil
	}
	// Handle comma-separated values
	for _, part := range strings.Split(field, ",") {
		// Handle ranges (N-M)
		if strings.Contains(part, "-") {
			rangeParts := strings.SplitN(part, "-", 2)
			lo, err1 := strconv.Atoi(rangeParts[0])
			hi, err2 := strconv.Atoi(rangeParts[1])
			if err1 != nil || err2 != nil || lo < min || hi > max || lo > hi {
				return fmt.Errorf("invalid range: %s", part)
			}
			continue
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < min || n > max {
			return fmt.Errorf("invalid value: %s (must be %d-%d)", part, min, max)
		}
	}
	return nil
}

// NextCronTime calculates the next occurrence of a cron expression after the given time.
func NextCronTime(expr string, after time.Time) (time.Time, error) {
	fields := strings.Fields(expr)
	if len(fields) != 5 {
		return time.Time{}, fmt.Errorf("invalid cron expression")
	}

	minutes, err := expandField(fields[0], 0, 59)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid minute field: %w", err)
	}
	hours, err := expandField(fields[1], 0, 23)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid hour field: %w", err)
	}
	doms, err := expandField(fields[2], 1, 31)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid day-of-month field: %w", err)
	}
	months, err := expandField(fields[3], 1, 12)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid month field: %w", err)
	}
	dows, err := expandField(fields[4], 0, 6)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid day-of-week field: %w", err)
	}

	// Start from one minute after the given time
	t := after.Truncate(time.Minute).Add(time.Minute)

	// Search up to 1 year ahead
	deadline := t.Add(366 * 24 * time.Hour)
	for t.Before(deadline) {
		if contains(months, int(t.Month())) &&
			contains(doms, t.Day()) &&
			contains(hours, t.Hour()) &&
			contains(minutes, t.Minute()) &&
			contains(dows, int(t.Weekday())) {
			return t.UTC(), nil
		}
		t = t.Add(time.Minute)
	}

	return time.Time{}, fmt.Errorf("no next occurrence found within 1 year")
}

func expandField(field string, min, max int) ([]int, error) {
	if field == "*" {
		result := make([]int, 0, max-min+1)
		for i := min; i <= max; i++ {
			result = append(result, i)
		}
		return result, nil
	}
	if strings.HasPrefix(field, "*/") {
		step, err := strconv.Atoi(field[2:])
		if err != nil {
			return nil, fmt.Errorf("invalid step value %q: %w", field, err)
		}
		if step <= 0 {
			step = 1
		}
		var result []int
		for i := min; i <= max; i += step {
			result = append(result, i)
		}
		return result, nil
	}

	var result []int
	for _, part := range strings.Split(field, ",") {
		if strings.Contains(part, "-") {
			rangeParts := strings.SplitN(part, "-", 2)
			lo, err := strconv.Atoi(rangeParts[0])
			if err != nil {
				return nil, fmt.Errorf("invalid range start %q: %w", rangeParts[0], err)
			}
			hi, err := strconv.Atoi(rangeParts[1])
			if err != nil {
				return nil, fmt.Errorf("invalid range end %q: %w", rangeParts[1], err)
			}
			for i := lo; i <= hi; i++ {
				result = append(result, i)
			}
		} else {
			n, err := strconv.Atoi(part)
			if err != nil {
				return nil, fmt.Errorf("invalid value %q: %w", part, err)
			}
			result = append(result, n)
		}
	}
	return result, nil
}

func contains(slice []int, val int) bool {
	for _, v := range slice {
		if v == val {
			return true
		}
	}
	return false
}

// InMemoryScheduleStore implements Store for testing.
type InMemoryScheduleStore struct {
	mu        sync.RWMutex
	schedules map[string]*Schedule
}

// NewInMemoryScheduleStore creates an in-memory schedule store.
func NewInMemoryScheduleStore() *InMemoryScheduleStore {
	return &InMemoryScheduleStore{
		schedules: make(map[string]*Schedule),
	}
}

func (s *InMemoryScheduleStore) CreateSchedule(_ context.Context, sched *Schedule) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.schedules[sched.ID] = sched
	return nil
}

func (s *InMemoryScheduleStore) GetSchedule(_ context.Context, id string) (*Schedule, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sched, ok := s.schedules[id]
	if !ok {
		return nil, fmt.Errorf("schedule %s not found", id)
	}
	return sched, nil
}

func (s *InMemoryScheduleStore) UpdateSchedule(_ context.Context, sched *Schedule) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.schedules[sched.ID] = sched
	return nil
}

func (s *InMemoryScheduleStore) DeleteSchedule(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.schedules, id)
	return nil
}

func (s *InMemoryScheduleStore) ListSchedules(_ context.Context) ([]*Schedule, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]*Schedule, 0, len(s.schedules))
	for _, sched := range s.schedules {
		result = append(result, sched)
	}
	return result, nil
}

func (s *InMemoryScheduleStore) DueSchedules(_ context.Context, now time.Time) ([]*Schedule, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var due []*Schedule
	for _, sched := range s.schedules {
		if sched.Enabled && sched.NextRunAt != nil && !sched.NextRunAt.After(now) {
			due = append(due, sched)
		}
	}
	return due, nil
}

// ParseOverlapPolicy converts a string to OverlapPolicy.
func ParseOverlapPolicy(s string) (OverlapPolicy, error) {
	switch OverlapPolicy(s) {
	case OverlapSkip, OverlapQueue, OverlapCancelPrevious:
		return OverlapPolicy(s), nil
	case "":
		return OverlapSkip, nil
	default:
		return "", fmt.Errorf("unknown overlap policy: %s (valid: skip, queue, cancel_previous)", s)
	}
}
