package schedule

import (
	"context"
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
