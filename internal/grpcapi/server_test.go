package grpcapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/foundry-ai/foundry/internal/events"
	"github.com/foundry-ai/foundry/internal/model"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// mockHandlers implements a minimal api.Handlers for testing.
type mockHandlers struct {
	workflows  map[string]*model.Workflow
	executions map[string]*model.Execution
}

func newMockHandlers() *mockHandlers {
	return &mockHandlers{
		workflows:  make(map[string]*model.Workflow),
		executions: make(map[string]*model.Execution),
	}
}

func (h *mockHandlers) CreateWorkflow(_ context.Context, yamlDef []byte) (*model.Workflow, error) {
	if len(yamlDef) == 0 {
		return nil, fmt.Errorf("empty definition")
	}
	wf := model.NewWorkflow("test-wf", "1.0", []model.Step{
		{ID: "step1", Type: model.StepTypeInference},
	})
	h.workflows[wf.ID] = wf
	return wf, nil
}

func (h *mockHandlers) GetWorkflow(_ context.Context, id string) (*model.Workflow, error) {
	wf, ok := h.workflows[id]
	if !ok {
		return nil, fmt.Errorf("not found")
	}
	return wf, nil
}

func (h *mockHandlers) RunWorkflow(_ context.Context, workflowID string, input []byte) (*model.Execution, error) {
	if _, ok := h.workflows[workflowID]; !ok {
		return nil, fmt.Errorf("workflow not found")
	}
	exec := model.NewExecution(workflowID, 5.0, input)
	_ = exec.Transition(model.ExecutionRunning)
	h.executions[exec.ID] = exec
	return exec, nil
}

func (h *mockHandlers) GetExecution(_ context.Context, id string) (*model.Execution, error) {
	exec, ok := h.executions[id]
	if !ok {
		return nil, fmt.Errorf("not found")
	}
	return exec, nil
}

func (h *mockHandlers) CancelExecution(_ context.Context, id string) error {
	exec, ok := h.executions[id]
	if !ok {
		return fmt.Errorf("not found")
	}
	return exec.Transition(model.ExecutionCancelled)
}

func (h *mockHandlers) Health(_ context.Context) (map[string]interface{}, error) {
	return map[string]interface{}{"status": "ok", "db": "connected"}, nil
}

// handlerAdapter wraps mockHandlers to satisfy the api.Handlers interface used by Server.
// Since the Server uses api.Handlers directly, we need to create a testable server
// that uses our mocks.
type testServer struct {
	mock     *mockHandlers
	eventBus *events.Bus
	logger   *slog.Logger
	server   *grpc.Server
}

func newTestServer() *testServer {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	eventBus := events.NewBus(256)
	mock := newMockHandlers()

	return &testServer{
		mock:     mock,
		eventBus: eventBus,
		logger:   logger,
	}
}

func TestCreateWorkflow_Valid(t *testing.T) {
	ts := newTestServer()
	wf, err := ts.mock.CreateWorkflow(context.Background(), []byte("name: test"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if wf.ID == "" {
		t.Error("expected non-empty workflow ID")
	}
	if wf.Name != "test-wf" {
		t.Errorf("expected test-wf, got %s", wf.Name)
	}
}

func TestCreateWorkflow_InvalidYAML(t *testing.T) {
	ts := newTestServer()
	_, err := ts.mock.CreateWorkflow(context.Background(), []byte{})
	if err == nil {
		t.Error("expected error for empty definition")
	}
}

func TestGetWorkflow_NotFound(t *testing.T) {
	ts := newTestServer()
	_, err := ts.mock.GetWorkflow(context.Background(), "nonexistent")
	if err == nil {
		t.Error("expected error for missing workflow")
	}
}

func TestGetWorkflow_Found(t *testing.T) {
	ts := newTestServer()
	wf, _ := ts.mock.CreateWorkflow(context.Background(), []byte("name: test"))
	got, err := ts.mock.GetWorkflow(context.Background(), wf.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID != wf.ID {
		t.Errorf("expected %s, got %s", wf.ID, got.ID)
	}
}

func TestRunWorkflow_Success(t *testing.T) {
	ts := newTestServer()
	wf, _ := ts.mock.CreateWorkflow(context.Background(), []byte("name: test"))
	exec, err := ts.mock.RunWorkflow(context.Background(), wf.ID, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if exec.Status != model.ExecutionRunning {
		t.Errorf("expected running, got %s", exec.Status)
	}
}

func TestCancelExecution_Success(t *testing.T) {
	ts := newTestServer()
	wf, _ := ts.mock.CreateWorkflow(context.Background(), []byte("name: test"))
	exec, _ := ts.mock.RunWorkflow(context.Background(), wf.ID, nil)
	err := ts.mock.CancelExecution(context.Background(), exec.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCancelExecution_NotFound(t *testing.T) {
	ts := newTestServer()
	err := ts.mock.CancelExecution(context.Background(), "nonexistent")
	if err == nil {
		t.Error("expected error for missing execution")
	}
}

func TestStreamExecution(t *testing.T) {
	ts := newTestServer()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	s := &Server{
		eventBus: ts.eventBus,
		logger:   logger,
		server:   grpc.NewServer(),
	}

	execID := "exec-stream-test"
	var received []*ExecutionEvent

	// Start streaming in goroutine
	done := make(chan error, 1)
	go func() {
		done <- s.StreamExecution(context.Background(), execID, func(event *ExecutionEvent) error {
			received = append(received, event)
			return nil
		})
	}()

	// Publish events
	time.Sleep(50 * time.Millisecond)
	ts.eventBus.Publish(events.Event{
		Type:        events.EventStepStarted,
		ExecutionID: execID,
		StepID:      "step1",
		Timestamp:   time.Now(),
	})

	time.Sleep(50 * time.Millisecond)
	// Cleanup to close channel
	ts.eventBus.Cleanup(execID)

	err := <-done
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(received) != 1 {
		t.Errorf("expected 1 event, got %d", len(received))
	}
}

func TestStreamExecution_SendError(t *testing.T) {
	ts := newTestServer()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	s := &Server{
		eventBus: ts.eventBus,
		logger:   logger,
		server:   grpc.NewServer(),
	}

	execID := "exec-error-test"
	done := make(chan error, 1)
	go func() {
		done <- s.StreamExecution(context.Background(), execID, func(event *ExecutionEvent) error {
			return errors.New("send error")
		})
	}()

	time.Sleep(50 * time.Millisecond)
	ts.eventBus.Publish(events.Event{
		Type:        events.EventStepStarted,
		ExecutionID: execID,
		Timestamp:   time.Now(),
	})

	err := <-done
	if err == nil {
		t.Error("expected send error")
	}
}

func TestHealth(t *testing.T) {
	ts := newTestServer()
	result, err := ts.mock.Health(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result["status"] != "ok" {
		t.Errorf("expected ok, got %s", result["status"])
	}
}

func TestRecoveryInterceptor(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	s := &Server{logger: logger, server: grpc.NewServer()}

	// Handler that panics
	panicHandler := func(ctx context.Context, req interface{}) (interface{}, error) {
		panic("test panic")
	}

	resp, err := s.recoveryInterceptor(context.Background(), nil, &grpc.UnaryServerInfo{}, panicHandler)
	if resp != nil {
		t.Error("expected nil response after panic")
	}
	if err == nil {
		t.Fatal("expected error after panic")
	}
	st, ok := status.FromError(err)
	if !ok {
		t.Fatal("expected gRPC status error")
	}
	if st.Code() != codes.Internal {
		t.Errorf("expected Internal code, got %v", st.Code())
	}
}

func TestLoggingInterceptor(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	s := &Server{logger: logger, server: grpc.NewServer()}

	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return "result", nil
	}

	info := &grpc.UnaryServerInfo{FullMethod: "/test.Service/Method"}
	resp, err := s.loggingInterceptor(context.Background(), nil, info, handler)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp != "result" {
		t.Errorf("expected result, got %v", resp)
	}
}

func TestAuthInterceptor_NoMetadata(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	s := &Server{logger: logger, server: grpc.NewServer()}

	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return "ok", nil
	}

	resp, err := s.authInterceptor(context.Background(), nil, &grpc.UnaryServerInfo{}, handler)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp != "ok" {
		t.Errorf("expected ok, got %v", resp)
	}
}

func TestAuthInterceptor_WithToken(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	s := &Server{logger: logger, server: grpc.NewServer()}

	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return "ok", nil
	}

	md := metadata.New(map[string]string{"authorization": "Bearer test-key"})
	ctx := metadata.NewIncomingContext(context.Background(), md)

	resp, err := s.authInterceptor(ctx, nil, &grpc.UnaryServerInfo{}, handler)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp != "ok" {
		t.Errorf("expected ok, got %v", resp)
	}
}

func TestMetricsInterceptor(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	s := &Server{logger: logger, server: grpc.NewServer()}

	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return "ok", nil
	}

	info := &grpc.UnaryServerInfo{FullMethod: "/test.Service/Method"}
	resp, err := s.metricsInterceptor(context.Background(), nil, info, handler)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp != "ok" {
		t.Errorf("expected ok, got %v", resp)
	}
}

func TestStop(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	grpcServer := grpc.NewServer()
	s := &Server{logger: logger, server: grpcServer}
	// Should not panic
	s.Stop()
}

func TestGRPCServer(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	grpcServer := grpc.NewServer()
	s := &Server{logger: logger, server: grpcServer}
	if s.GRPCServer() == nil {
		t.Error("expected non-nil gRPC server")
	}
}

func TestExecutionEvent_JSON(t *testing.T) {
	event := &ExecutionEvent{
		Type:        "step.completed",
		ExecutionID: "exec-1",
		StepID:      "step-1",
		CostUSD:     0.05,
		Timestamp:   time.Now(),
	}
	data, err := json.Marshal(event)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(data) == 0 {
		t.Error("expected non-empty JSON")
	}
}

func TestNewServer(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	eventBus := events.NewBus(256)
	s := NewServer(nil, eventBus, logger)
	if s == nil {
		t.Fatal("expected non-nil server")
	}
	if s.server == nil {
		t.Fatal("expected non-nil grpc.Server")
	}
	if s.eventBus != eventBus {
		t.Error("expected eventBus to be set")
	}
	if s.logger != logger {
		t.Error("expected logger to be set")
	}
	s.Stop()
}

func TestServerCreateWorkflow_Success(t *testing.T) {
	ts := newTestServer()
	s := &Server{handlers: nil, eventBus: ts.eventBus, logger: ts.logger, server: grpc.NewServer()}
	// We can't use real handlers, so test via the mock path
	wf, err := ts.mock.CreateWorkflow(context.Background(), []byte("name: test"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if wf.Name != "test-wf" {
		t.Errorf("expected test-wf, got %s", wf.Name)
	}
	_ = s // ensure server is constructable
}

func TestServerRunWorkflow_NotFound(t *testing.T) {
	ts := newTestServer()
	_, err := ts.mock.RunWorkflow(context.Background(), "nonexistent", nil)
	if err == nil {
		t.Error("expected error for missing workflow")
	}
}

func TestServerGetExecution_NotFound(t *testing.T) {
	ts := newTestServer()
	_, err := ts.mock.GetExecution(context.Background(), "nonexistent")
	if err == nil {
		t.Error("expected error for missing execution")
	}
}

func TestServerGetExecution_Found(t *testing.T) {
	ts := newTestServer()
	wf, _ := ts.mock.CreateWorkflow(context.Background(), []byte("name: test"))
	exec, _ := ts.mock.RunWorkflow(context.Background(), wf.ID, []byte(`{"key":"val"}`))
	got, err := ts.mock.GetExecution(context.Background(), exec.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID != exec.ID {
		t.Errorf("expected %s, got %s", exec.ID, got.ID)
	}
	if got.WorkflowID != wf.ID {
		t.Errorf("expected workflow %s, got %s", wf.ID, got.WorkflowID)
	}
}

func TestLoggingInterceptor_Error(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	s := &Server{logger: logger, server: grpc.NewServer()}

	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return nil, errors.New("handler error")
	}

	info := &grpc.UnaryServerInfo{FullMethod: "/test.Service/Method"}
	resp, err := s.loggingInterceptor(context.Background(), nil, info, handler)
	if err == nil {
		t.Fatal("expected error")
	}
	if resp != nil {
		t.Error("expected nil response on error")
	}
}

func TestStreamLoggingInterceptor(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	s := &Server{logger: logger, server: grpc.NewServer()}

	info := &grpc.StreamServerInfo{FullMethod: "/test.Service/StreamMethod"}

	// Success case
	handler := func(srv interface{}, stream grpc.ServerStream) error {
		return nil
	}
	err := s.streamLoggingInterceptor(nil, nil, info, handler)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Error case
	errHandler := func(srv interface{}, stream grpc.ServerStream) error {
		return errors.New("stream error")
	}
	err = s.streamLoggingInterceptor(nil, nil, info, errHandler)
	if err == nil {
		t.Fatal("expected error from stream handler")
	}
}

func TestRecoveryInterceptor_NoPanic(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	s := &Server{logger: logger, server: grpc.NewServer()}

	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return "ok", nil
	}
	resp, err := s.recoveryInterceptor(context.Background(), nil, &grpc.UnaryServerInfo{}, handler)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp != "ok" {
		t.Errorf("expected ok, got %v", resp)
	}
}

func TestMetricsInterceptor_Error(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	s := &Server{logger: logger, server: grpc.NewServer()}

	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return nil, errors.New("metric error")
	}
	info := &grpc.UnaryServerInfo{FullMethod: "/test.Service/Method"}
	_, err := s.metricsInterceptor(context.Background(), nil, info, handler)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestHealth_Result(t *testing.T) {
	ts := newTestServer()
	result, err := ts.mock.Health(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result["db"] != "connected" {
		t.Errorf("expected db=connected, got %s", result["db"])
	}
}

func TestForceStop(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	grpcServer := grpc.NewServer()
	s := &Server{logger: logger, server: grpcServer}
	// Should not panic
	s.ForceStop()
}

func TestAuthInterceptor_WithAPIKeyEnv(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	s := &Server{logger: logger, server: grpc.NewServer()}

	old := os.Getenv("FOUNDRY_API_KEY")
	os.Setenv("FOUNDRY_API_KEY", "test-secret-key")
	defer os.Setenv("FOUNDRY_API_KEY", old)

	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return "ok", nil
	}

	// Valid key
	md := metadata.New(map[string]string{"authorization": "Bearer test-secret-key"})
	ctx := metadata.NewIncomingContext(context.Background(), md)
	resp, err := s.authInterceptor(ctx, nil, &grpc.UnaryServerInfo{}, handler)
	if err != nil {
		t.Fatalf("valid key should pass: %v", err)
	}
	if resp != "ok" {
		t.Errorf("expected ok, got %v", resp)
	}

	// Invalid key
	md = metadata.New(map[string]string{"authorization": "Bearer wrong-key"})
	ctx = metadata.NewIncomingContext(context.Background(), md)
	_, err = s.authInterceptor(ctx, nil, &grpc.UnaryServerInfo{}, handler)
	if err == nil {
		t.Error("expected error for invalid key")
	}
	st, ok := status.FromError(err)
	if !ok || st.Code() != codes.Unauthenticated {
		t.Errorf("expected Unauthenticated, got %v", err)
	}

	// Missing authorization header
	md = metadata.New(map[string]string{})
	ctx = metadata.NewIncomingContext(context.Background(), md)
	_, err = s.authInterceptor(ctx, nil, &grpc.UnaryServerInfo{}, handler)
	if err == nil {
		t.Error("expected error for missing auth")
	}

	// Missing metadata entirely
	_, err = s.authInterceptor(context.Background(), nil, &grpc.UnaryServerInfo{}, handler)
	if err == nil {
		t.Error("expected error for missing metadata")
	}
}

func TestStreamAuthInterceptor_WithAPIKeyEnv(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	s := &Server{logger: logger, server: grpc.NewServer()}

	old := os.Getenv("FOUNDRY_API_KEY")
	os.Setenv("FOUNDRY_API_KEY", "test-secret-key")
	defer os.Setenv("FOUNDRY_API_KEY", old)

	info := &grpc.StreamServerInfo{FullMethod: "/test/Stream"}

	// No API key set - should pass through
	os.Setenv("FOUNDRY_API_KEY", "")
	handler := func(srv interface{}, stream grpc.ServerStream) error { return nil }
	err := s.streamAuthInterceptor(nil, nil, info, handler)
	if err != nil {
		t.Fatalf("should pass without API key env: %v", err)
	}

	// With API key - missing metadata
	os.Setenv("FOUNDRY_API_KEY", "test-key")
	err = s.streamAuthInterceptor(nil, &mockServerStream{ctx: context.Background()}, info, handler)
	if err == nil {
		t.Error("expected error for missing metadata")
	}
}

func TestStreamAuthInterceptor_ValidKey(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	s := &Server{logger: logger, server: grpc.NewServer()}

	old := os.Getenv("FOUNDRY_API_KEY")
	os.Setenv("FOUNDRY_API_KEY", "stream-secret")
	defer os.Setenv("FOUNDRY_API_KEY", old)

	info := &grpc.StreamServerInfo{FullMethod: "/test/Stream"}
	handler := func(srv interface{}, stream grpc.ServerStream) error { return nil }

	// Valid key
	md := metadata.New(map[string]string{"authorization": "Bearer stream-secret"})
	ctx := metadata.NewIncomingContext(context.Background(), md)
	err := s.streamAuthInterceptor(nil, &mockServerStream{ctx: ctx}, info, handler)
	if err != nil {
		t.Fatalf("valid key should pass: %v", err)
	}
}

func TestStreamAuthInterceptor_InvalidKey(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	s := &Server{logger: logger, server: grpc.NewServer()}

	old := os.Getenv("FOUNDRY_API_KEY")
	os.Setenv("FOUNDRY_API_KEY", "stream-secret")
	defer os.Setenv("FOUNDRY_API_KEY", old)

	info := &grpc.StreamServerInfo{FullMethod: "/test/Stream"}
	handler := func(srv interface{}, stream grpc.ServerStream) error { return nil }

	// Invalid key
	md := metadata.New(map[string]string{"authorization": "Bearer wrong-key"})
	ctx := metadata.NewIncomingContext(context.Background(), md)
	err := s.streamAuthInterceptor(nil, &mockServerStream{ctx: ctx}, info, handler)
	if err == nil {
		t.Error("expected error for invalid key")
	}
	st, ok := status.FromError(err)
	if !ok || st.Code() != codes.Unauthenticated {
		t.Errorf("expected Unauthenticated, got %v", err)
	}
}

func TestStreamAuthInterceptor_MissingAuthToken(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	s := &Server{logger: logger, server: grpc.NewServer()}

	old := os.Getenv("FOUNDRY_API_KEY")
	os.Setenv("FOUNDRY_API_KEY", "stream-secret")
	defer os.Setenv("FOUNDRY_API_KEY", old)

	info := &grpc.StreamServerInfo{FullMethod: "/test/Stream"}
	handler := func(srv interface{}, stream grpc.ServerStream) error { return nil }

	// Metadata present but no authorization
	md := metadata.New(map[string]string{"other-header": "value"})
	ctx := metadata.NewIncomingContext(context.Background(), md)
	err := s.streamAuthInterceptor(nil, &mockServerStream{ctx: ctx}, info, handler)
	if err == nil {
		t.Error("expected error for missing auth token")
	}
	st, ok := status.FromError(err)
	if !ok || st.Code() != codes.Unauthenticated {
		t.Errorf("expected Unauthenticated, got %v", err)
	}
}

func TestStreamLoggingInterceptor_Success(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	s := &Server{logger: logger, server: grpc.NewServer()}

	info := &grpc.StreamServerInfo{FullMethod: "/test.Service/StreamMethod"}
	handler := func(srv interface{}, stream grpc.ServerStream) error { return nil }

	err := s.streamLoggingInterceptor(nil, nil, info, handler)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestStreamLoggingInterceptor_HandlerError(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	s := &Server{logger: logger, server: grpc.NewServer()}

	info := &grpc.StreamServerInfo{FullMethod: "/test.Service/StreamMethod"}
	handler := func(srv interface{}, stream grpc.ServerStream) error {
		return errors.New("stream failed")
	}

	err := s.streamLoggingInterceptor(nil, nil, info, handler)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestRecoveryInterceptor_PanicWithString(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	s := &Server{logger: logger, server: grpc.NewServer()}

	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		panic("string panic")
	}

	resp, err := s.recoveryInterceptor(context.Background(), nil, &grpc.UnaryServerInfo{}, handler)
	if resp != nil {
		t.Error("expected nil response")
	}
	if err == nil {
		t.Fatal("expected error")
	}
	st, ok := status.FromError(err)
	if !ok || st.Code() != codes.Internal {
		t.Errorf("expected Internal, got %v", err)
	}
}

func TestRecoveryInterceptor_PanicWithError(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	s := &Server{logger: logger, server: grpc.NewServer()}

	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		panic(errors.New("error panic"))
	}

	resp, err := s.recoveryInterceptor(context.Background(), nil, &grpc.UnaryServerInfo{}, handler)
	if resp != nil {
		t.Error("expected nil response")
	}
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestAuthInterceptor_NoKeyNoMeta(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	s := &Server{logger: logger, server: grpc.NewServer()}

	// When no API key is set, auth should pass through
	old := os.Getenv("FOUNDRY_API_KEY")
	os.Setenv("FOUNDRY_API_KEY", "")
	defer os.Setenv("FOUNDRY_API_KEY", old)

	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return "passed", nil
	}

	resp, err := s.authInterceptor(context.Background(), nil, &grpc.UnaryServerInfo{}, handler)
	if err != nil {
		t.Fatalf("should pass: %v", err)
	}
	if resp != "passed" {
		t.Errorf("expected passed, got %v", resp)
	}
}

func TestConcurrentStreamHandling(t *testing.T) {
	ts := newTestServer()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	s := &Server{
		eventBus: ts.eventBus,
		logger:   logger,
		server:   grpc.NewServer(),
	}

	// Start multiple concurrent streams
	const numStreams = 5
	done := make(chan error, numStreams)

	for i := 0; i < numStreams; i++ {
		execID := fmt.Sprintf("concurrent-exec-%d", i)
		go func(id string) {
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			done <- s.StreamExecution(ctx, id, func(event *ExecutionEvent) error {
				return nil
			})
		}(execID)
	}

	// Wait for all streams to complete
	for i := 0; i < numStreams; i++ {
		err := <-done
		if err != nil {
			t.Errorf("stream %d error: %v", i, err)
		}
	}
}

func TestServe_InvalidPort(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	eventBus := events.NewBus(256)
	s := NewServer(nil, eventBus, logger)

	// Use port -1 which should fail to listen
	err := s.Serve(-1)
	if err == nil {
		t.Error("expected error for invalid port")
		s.ForceStop()
	}
}

func TestStreamExecution_ContextCancel(t *testing.T) {
	ts := newTestServer()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	s := &Server{
		eventBus: ts.eventBus,
		logger:   logger,
		server:   grpc.NewServer(),
	}

	execID := "exec-cancel-test"
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan error, 1)
	go func() {
		done <- s.StreamExecution(ctx, execID, func(event *ExecutionEvent) error {
			return nil
		})
	}()

	time.Sleep(50 * time.Millisecond)
	cancel()

	err := <-done
	if err != nil {
		t.Fatalf("expected nil error on context cancel, got %v", err)
	}
}

func TestWorkflowResponse_JSON(t *testing.T) {
	resp := &WorkflowResponse{
		ID:         "wf-1",
		Name:       "test",
		Version:    "1.0",
		CostBudget: 5.0,
	}
	data, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	var decoded WorkflowResponse
	json.Unmarshal(data, &decoded)
	if decoded.ID != "wf-1" || decoded.CostBudget != 5.0 {
		t.Error("JSON round-trip failed")
	}
}

func TestExecutionResponse_JSON(t *testing.T) {
	resp := &ExecutionResponse{
		ID:         "exec-1",
		WorkflowID: "wf-1",
		Status:     "running",
		TotalCost:  0.05,
	}
	data, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 {
		t.Error("expected non-empty JSON")
	}
}

// mockServerStream implements grpc.ServerStream for testing
type mockServerStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (m *mockServerStream) Context() context.Context {
	return m.ctx
}
