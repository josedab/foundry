package chaos

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestInjectorDisabledByDefault(t *testing.T) {
	fi := NewInjector(slog.Default())
	if fi.IsEnabled() {
		t.Error("injector should be disabled by default")
	}

	err := fi.MaybeInject(context.Background(), "step-1", "openai.chat", "exec-1")
	if err != nil {
		t.Errorf("disabled injector should not inject faults: %v", err)
	}
}

func TestEnableDisable(t *testing.T) {
	fi := NewInjector(slog.Default())

	profile := &ChaosProfile{
		Name: "test",
		Rules: []FaultRule{
			{Type: FaultError, Probability: 1.0, StepFilter: "*"},
		},
	}

	if err := fi.Enable(profile); err != nil {
		t.Fatal(err)
	}
	if !fi.IsEnabled() {
		t.Error("injector should be enabled")
	}

	fi.Disable()
	if fi.IsEnabled() {
		t.Error("injector should be disabled")
	}
}

func TestErrorInjection(t *testing.T) {
	fi := NewInjector(slog.Default())

	profile := &ChaosProfile{
		Name: "error-test",
		Rules: []FaultRule{
			{Type: FaultError, Probability: 1.0, StepFilter: "*", ErrorMessage: "test error"},
		},
	}
	_ = fi.Enable(profile)

	err := fi.MaybeInject(context.Background(), "step-1", "handler", "exec-1")
	if err == nil {
		t.Error("expected error injection")
	}
	if !strings.Contains(err.Error(), "test error") {
		t.Errorf("expected 'test error', got: %s", err.Error())
	}

	events := fi.GetEvents()
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if events[0].FaultType != FaultError {
		t.Errorf("expected error fault type, got %s", events[0].FaultType)
	}
}

func TestLatencyInjection(t *testing.T) {
	fi := NewInjector(slog.Default())

	profile := &ChaosProfile{
		Name: "latency-test",
		Rules: []FaultRule{
			{Type: FaultLatency, Probability: 1.0, Delay: "50ms", StepFilter: "*"},
		},
	}
	_ = fi.Enable(profile)

	start := time.Now()
	err := fi.MaybeInject(context.Background(), "step-1", "handler", "exec-1")
	elapsed := time.Since(start)

	if err != nil {
		t.Errorf("latency fault should not return error: %v", err)
	}
	if elapsed < 40*time.Millisecond {
		t.Errorf("expected at least 40ms delay, got %v", elapsed)
	}
}

func TestStepFilter(t *testing.T) {
	fi := NewInjector(slog.Default())

	profile := &ChaosProfile{
		Name: "filter-test",
		Rules: []FaultRule{
			{Type: FaultError, Probability: 1.0, StepFilter: "target-step", ErrorMessage: "targeted"},
		},
	}
	_ = fi.Enable(profile)

	// Should not inject for non-matching step
	err := fi.MaybeInject(context.Background(), "other-step", "handler", "exec-1")
	if err != nil {
		t.Error("should not inject for non-matching step")
	}

	// Should inject for matching step
	err = fi.MaybeInject(context.Background(), "target-step", "handler", "exec-1")
	if err == nil {
		t.Error("should inject for matching step")
	}
}

func TestHandlerFilter(t *testing.T) {
	fi := NewInjector(slog.Default())

	profile := &ChaosProfile{
		Name: "handler-filter-test",
		Rules: []FaultRule{
			{Type: FaultError, Probability: 1.0, HandlerFilter: "openai.chat", ErrorMessage: "openai fault"},
		},
	}
	_ = fi.Enable(profile)

	err := fi.MaybeInject(context.Background(), "step-1", "anthropic.chat", "exec-1")
	if err != nil {
		t.Error("should not inject for non-matching handler")
	}

	err = fi.MaybeInject(context.Background(), "step-1", "openai.chat", "exec-1")
	if err == nil {
		t.Error("should inject for matching handler")
	}
}

func TestResilienceReport(t *testing.T) {
	fi := NewInjector(slog.Default())

	profile := &ChaosProfile{
		Name: "report-test",
		Rules: []FaultRule{
			{Type: FaultError, Probability: 1.0, StepFilter: "*"},
		},
	}
	_ = fi.Enable(profile)

	// Inject some faults
	_ = fi.MaybeInject(context.Background(), "step-1", "h", "e1")
	_ = fi.MaybeInject(context.Background(), "step-2", "h", "e1")

	// Record recoveries
	fi.RecordRecovery(2 * time.Second)
	fi.RecordRecovery(4 * time.Second)
	fi.RecordRetryFailure()

	report := fi.GetReport()
	if report.TotalFaults != 2 {
		t.Errorf("expected 2 faults, got %d", report.TotalFaults)
	}
	if report.TotalRetries != 3 {
		t.Errorf("expected 3 retries, got %d", report.TotalRetries)
	}
	if report.SuccessfulRetries != 2 {
		t.Errorf("expected 2 successful retries, got %d", report.SuccessfulRetries)
	}
	expectedRate := 2.0 / 3.0
	if report.RetrySuccessRate < expectedRate-0.01 || report.RetrySuccessRate > expectedRate+0.01 {
		t.Errorf("expected retry success rate ~0.667, got %f", report.RetrySuccessRate)
	}
	if report.MTTR != 3.0 {
		t.Errorf("expected MTTR 3.0, got %f", report.MTTR)
	}
}

func TestReset(t *testing.T) {
	fi := NewInjector(slog.Default())

	profile := &ChaosProfile{
		Name: "reset-test",
		Rules: []FaultRule{
			{Type: FaultError, Probability: 1.0, StepFilter: "*"},
		},
	}
	_ = fi.Enable(profile)
	_ = fi.MaybeInject(context.Background(), "step-1", "h", "e1")

	fi.Reset()
	events := fi.GetEvents()
	if len(events) != 0 {
		t.Error("expected empty events after reset")
	}
	report := fi.GetReport()
	if report.TotalFaults != 0 {
		t.Error("expected zero faults after reset")
	}
}

func TestProfileValidation(t *testing.T) {
	tests := []struct {
		name    string
		profile ChaosProfile
		wantErr bool
	}{
		{name: "no name", profile: ChaosProfile{}, wantErr: true},
		{name: "bad probability", profile: ChaosProfile{Name: "test", Rules: []FaultRule{{Type: FaultError, Probability: 2.0}}}, wantErr: true},
		{name: "unknown type", profile: ChaosProfile{Name: "test", Rules: []FaultRule{{Type: "unknown", Probability: 0.5}}}, wantErr: true},
		{name: "bad delay", profile: ChaosProfile{Name: "test", Rules: []FaultRule{{Type: FaultLatency, Probability: 0.5, Delay: "invalid"}}}, wantErr: true},
		{name: "valid", profile: ChaosProfile{Name: "test", Rules: []FaultRule{{Type: FaultError, Probability: 0.5}}}, wantErr: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.profile.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestPredefinedProfiles(t *testing.T) {
	profiles := PredefinedProfiles()

	for name, profile := range profiles {
		if err := profile.Validate(); err != nil {
			t.Errorf("predefined profile %s is invalid: %v", name, err)
		}
	}

	if _, ok := profiles["gentle"]; !ok {
		t.Error("expected 'gentle' profile")
	}
	if _, ok := profiles["moderate"]; !ok {
		t.Error("expected 'moderate' profile")
	}
	if _, ok := profiles["aggressive"]; !ok {
		t.Error("expected 'aggressive' profile")
	}
}
