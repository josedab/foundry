package schedule

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"
)

func TestValidateCron(t *testing.T) {
	tests := []struct {
		expr    string
		wantErr bool
	}{
		{"* * * * *", false},
		{"0 */6 * * *", false},
		{"30 2 * * 1-5", false},
		{"0 0 1 1 *", false},
		{"*/15 * * * *", false},
		{"0 0 * * 0,6", false},
		{"bad", true},
		{"* * *", true},
		{"60 * * * *", true},     // minute > 59
		{"* 24 * * *", true},     // hour > 23
		{"* * 32 * *", true},     // day > 31
		{"* * * 13 *", true},     // month > 12
	}
	for _, tt := range tests {
		err := ValidateCron(tt.expr)
		if (err != nil) != tt.wantErr {
			t.Errorf("ValidateCron(%q) error = %v, wantErr %v", tt.expr, err, tt.wantErr)
		}
	}
}

func TestNextCronTime(t *testing.T) {
	base := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)

	tests := []struct {
		expr string
		want time.Time
	}{
		// Every hour at minute 0 → next is 11:00
		{"0 * * * *", time.Date(2026, 5, 1, 11, 0, 0, 0, time.UTC)},
		// Every 15 minutes → next is 10:15
		{"*/15 * * * *", time.Date(2026, 5, 1, 10, 15, 0, 0, time.UTC)},
	}

	for _, tt := range tests {
		got, err := NextCronTime(tt.expr, base)
		if err != nil {
			t.Errorf("NextCronTime(%q) error: %v", tt.expr, err)
			continue
		}
		if !got.Equal(tt.want) {
			t.Errorf("NextCronTime(%q) = %v, want %v", tt.expr, got, tt.want)
		}
	}
}

func TestScheduleManager(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryScheduleStore()
	triggered := make([]string, 0)

	trigger := func(_ context.Context, workflowID string) error {
		triggered = append(triggered, workflowID)
		return nil
	}

	mgr := NewManager(store, trigger, logger)

	// Create a schedule that's due now
	s, err := mgr.CreateSchedule(context.Background(), "wf-1", "* * * * *", "UTC", OverlapSkip, false)
	if err != nil {
		t.Fatalf("CreateSchedule failed: %v", err)
	}
	if s.ID == "" {
		t.Error("expected non-empty schedule ID")
	}

	// Force next_run to past so it triggers
	past := time.Now().Add(-1 * time.Minute)
	s.NextRunAt = &past
	store.UpdateSchedule(context.Background(), s)

	// Tick
	if err := mgr.Tick(context.Background()); err != nil {
		t.Fatalf("Tick failed: %v", err)
	}
	if len(triggered) != 1 || triggered[0] != "wf-1" {
		t.Errorf("expected wf-1 triggered, got %v", triggered)
	}
}

func TestParseOverlapPolicy(t *testing.T) {
	tests := []struct {
		input   string
		want    OverlapPolicy
		wantErr bool
	}{
		{"skip", OverlapSkip, false},
		{"queue", OverlapQueue, false},
		{"cancel_previous", OverlapCancelPrevious, false},
		{"", OverlapSkip, false},
		{"invalid", "", true},
	}
	for _, tt := range tests {
		got, err := ParseOverlapPolicy(tt.input)
		if (err != nil) != tt.wantErr {
			t.Errorf("ParseOverlapPolicy(%q) error = %v", tt.input, err)
		}
		if got != tt.want {
			t.Errorf("ParseOverlapPolicy(%q) = %v, want %v", tt.input, got, tt.want)
		}
	}
}

func TestGetSchedule(t *testing.T) {
	store := NewInMemoryScheduleStore()
	ctx := context.Background()

	// Not found
	_, err := store.GetSchedule(ctx, "nonexistent")
	if err == nil {
		t.Error("expected error for missing schedule")
	}

	// Found
	sched := &Schedule{ID: "s1", WorkflowID: "wf-1", CronExpr: "* * * * *"}
	_ = store.CreateSchedule(ctx, sched)
	got, err := store.GetSchedule(ctx, "s1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.WorkflowID != "wf-1" {
		t.Errorf("expected wf-1, got %s", got.WorkflowID)
	}
}

func TestDeleteSchedule(t *testing.T) {
	store := NewInMemoryScheduleStore()
	ctx := context.Background()

	sched := &Schedule{ID: "s1", WorkflowID: "wf-1"}
	_ = store.CreateSchedule(ctx, sched)
	_ = store.DeleteSchedule(ctx, "s1")

	_, err := store.GetSchedule(ctx, "s1")
	if err == nil {
		t.Error("expected error after deletion")
	}
}

func TestListSchedules(t *testing.T) {
	store := NewInMemoryScheduleStore()
	ctx := context.Background()

	_ = store.CreateSchedule(ctx, &Schedule{ID: "s1"})
	_ = store.CreateSchedule(ctx, &Schedule{ID: "s2"})
	_ = store.CreateSchedule(ctx, &Schedule{ID: "s3"})

	list, err := store.ListSchedules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Errorf("expected 3, got %d", len(list))
	}
}

func TestListSchedules_Empty(t *testing.T) {
	store := NewInMemoryScheduleStore()
	list, err := store.ListSchedules(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Errorf("expected 0, got %d", len(list))
	}
}

func TestCreateSchedule_InvalidCron(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryScheduleStore()
	mgr := NewManager(store, func(_ context.Context, _ string) error { return nil }, logger)

	_, err := mgr.CreateSchedule(context.Background(), "wf-1", "bad cron", "UTC", OverlapSkip, false)
	if err == nil {
		t.Error("expected error for invalid cron")
	}
}

func TestCreateSchedule_InvalidTimezone(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryScheduleStore()
	mgr := NewManager(store, func(_ context.Context, _ string) error { return nil }, logger)

	_, err := mgr.CreateSchedule(context.Background(), "wf-1", "* * * * *", "Invalid/Zone", OverlapSkip, false)
	if err == nil {
		t.Error("expected error for invalid timezone")
	}
}

func TestCreateSchedule_DefaultOverlapPolicy(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryScheduleStore()
	mgr := NewManager(store, func(_ context.Context, _ string) error { return nil }, logger)

	s, err := mgr.CreateSchedule(context.Background(), "wf-1", "0 * * * *", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if s.OverlapPolicy != OverlapSkip {
		t.Errorf("expected default skip, got %s", s.OverlapPolicy)
	}
}

func TestTick_DisabledSchedule(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryScheduleStore()
	triggered := make([]string, 0)
	mgr := NewManager(store, func(_ context.Context, wfID string) error {
		triggered = append(triggered, wfID)
		return nil
	}, logger)

	past := time.Now().Add(-1 * time.Minute)
	sched := &Schedule{
		ID:         "s1",
		WorkflowID: "wf-1",
		CronExpr:   "* * * * *",
		Timezone:   "UTC",
		Enabled:    false,
		NextRunAt:  &past,
	}
	_ = store.CreateSchedule(context.Background(), sched)

	_ = mgr.Tick(context.Background())
	if len(triggered) != 0 {
		t.Errorf("expected no triggers for disabled schedule, got %d", len(triggered))
	}
}

func TestTick_TriggerError(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	store := NewInMemoryScheduleStore()
	mgr := NewManager(store, func(_ context.Context, _ string) error {
		return fmt.Errorf("trigger failed")
	}, logger)

	past := time.Now().Add(-1 * time.Minute)
	sched := &Schedule{
		ID: "s1", WorkflowID: "wf-1", CronExpr: "* * * * *",
		Timezone: "UTC", Enabled: true, NextRunAt: &past,
	}
	_ = store.CreateSchedule(context.Background(), sched)

	err := mgr.Tick(context.Background())
	if err != nil {
		t.Fatalf("Tick itself should not return error: %v", err)
	}
}

func TestExpandField(t *testing.T) {
	tests := []struct {
		field    string
		min, max int
		want     int // length of result
	}{
		{"*", 0, 59, 60},
		{"*/15", 0, 59, 4},
		{"1-5", 0, 59, 5},
		{"1,3,5", 0, 59, 3},
		{"0", 0, 59, 1},
	}
	for _, tt := range tests {
		result, err := expandField(tt.field, tt.min, tt.max)
		if err != nil {
			t.Errorf("expandField(%q, %d, %d): unexpected error: %v", tt.field, tt.min, tt.max, err)
			continue
		}
		if len(result) != tt.want {
			t.Errorf("expandField(%q, %d, %d): expected %d values, got %d: %v",
				tt.field, tt.min, tt.max, tt.want, len(result), result)
		}
	}
}

func TestDueSchedules(t *testing.T) {
	store := NewInMemoryScheduleStore()
	ctx := context.Background()

	past := time.Now().Add(-1 * time.Minute)
	future := time.Now().Add(1 * time.Hour)

	_ = store.CreateSchedule(ctx, &Schedule{ID: "s1", Enabled: true, NextRunAt: &past})
	_ = store.CreateSchedule(ctx, &Schedule{ID: "s2", Enabled: true, NextRunAt: &future})
	_ = store.CreateSchedule(ctx, &Schedule{ID: "s3", Enabled: false, NextRunAt: &past})

	due, err := store.DueSchedules(ctx, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 1 {
		t.Errorf("expected 1 due schedule, got %d", len(due))
	}
}
