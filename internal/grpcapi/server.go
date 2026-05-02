// Package grpcapi provides the gRPC server implementation for Foundry,
// mirroring the REST API with additional streaming capabilities.
package grpcapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strings"
	"time"

	"github.com/foundry-ai/foundry/internal/api"
	"github.com/foundry-ai/foundry/internal/events"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// WorkflowRequest represents a workflow creation request.
type WorkflowRequest struct {
	Definition string `json:"definition"`
}

// WorkflowResponse represents a workflow in gRPC responses.
type WorkflowResponse struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Version     string  `json:"version"`
	Description string  `json:"description"`
	CostBudget  float64 `json:"cost_budget"`
}

// ExecutionRequest represents a workflow execution request.
type ExecutionRequest struct {
	WorkflowID string          `json:"workflow_id"`
	Input      json.RawMessage `json:"input,omitempty"`
}

// ExecutionResponse represents an execution in gRPC responses.
type ExecutionResponse struct {
	ID         string  `json:"id"`
	WorkflowID string  `json:"workflow_id"`
	Status     string  `json:"status"`
	TotalCost  float64 `json:"total_cost"`
	CostBudget float64 `json:"cost_budget"`
}

// ExecutionEvent represents a streaming execution event.
type ExecutionEvent struct {
	Type        string          `json:"type"`
	ExecutionID string          `json:"execution_id"`
	StepID      string          `json:"step_id,omitempty"`
	Data        json.RawMessage `json:"data,omitempty"`
	CostUSD     float64         `json:"cost_usd,omitempty"`
	Timestamp   time.Time       `json:"timestamp"`
}

// Server implements the Foundry gRPC service.
type Server struct {
	handlers *api.Handlers
	eventBus *events.Bus
	logger   *slog.Logger
	server   *grpc.Server
}

// NewServer creates a new gRPC server with interceptors.
func NewServer(handlers *api.Handlers, eventBus *events.Bus, logger *slog.Logger) *Server {
	s := &Server{
		handlers: handlers,
		eventBus: eventBus,
		logger:   logger,
	}

	grpcServer := grpc.NewServer(
		grpc.ChainUnaryInterceptor(
			s.loggingInterceptor,
			s.recoveryInterceptor,
			s.authInterceptor,
			s.metricsInterceptor,
		),
		grpc.ChainStreamInterceptor(
			s.streamLoggingInterceptor,
			s.streamAuthInterceptor,
		),
	)

	s.server = grpcServer
	return s
}

// Serve starts the gRPC server on the given port.
func (s *Server) Serve(port int) error {
	lis, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return fmt.Errorf("failed to listen: %w", err)
	}
	s.logger.Info("gRPC server starting", slog.Int("port", port))
	return s.server.Serve(lis)
}

// Stop gracefully stops the gRPC server.
func (s *Server) Stop() {
	s.server.GracefulStop()
}

// ForceStop immediately stops the gRPC server, terminating all in-flight RPCs.
func (s *Server) ForceStop() {
	s.server.Stop()
}

// GRPCServer returns the underlying grpc.Server for registration.
func (s *Server) GRPCServer() *grpc.Server {
	return s.server
}

// --- Service Method Implementations (using shared Handlers) ---

// CreateWorkflow creates a workflow from YAML definition.
func (s *Server) CreateWorkflow(ctx context.Context, definition []byte) (*WorkflowResponse, error) {
	wf, err := s.handlers.CreateWorkflow(ctx, definition)
	if err != nil {
		s.logger.Error("failed to create workflow", slog.String("error", err.Error()))
		return nil, status.Errorf(codes.InvalidArgument, "failed to create workflow")
	}
	return &WorkflowResponse{
		ID:          wf.ID,
		Name:        wf.Name,
		Version:     wf.Version,
		Description: wf.Description,
		CostBudget:  wf.CostBudget,
	}, nil
}

// GetWorkflow retrieves a workflow by ID.
func (s *Server) GetWorkflow(ctx context.Context, id string) (*WorkflowResponse, error) {
	wf, err := s.handlers.GetWorkflow(ctx, id)
	if err != nil {
		s.logger.Error("workflow not found", slog.String("id", id), slog.String("error", err.Error()))
		return nil, status.Errorf(codes.NotFound, "workflow not found")
	}
	return &WorkflowResponse{
		ID:          wf.ID,
		Name:        wf.Name,
		Version:     wf.Version,
		Description: wf.Description,
		CostBudget:  wf.CostBudget,
	}, nil
}

// RunWorkflow starts a workflow execution.
func (s *Server) RunWorkflow(ctx context.Context, workflowID string, input []byte) (*ExecutionResponse, error) {
	exec, err := s.handlers.RunWorkflow(ctx, workflowID, input)
	if err != nil {
		s.logger.Error("failed to run workflow", slog.String("workflow_id", workflowID), slog.String("error", err.Error()))
		return nil, status.Errorf(codes.Internal, "internal server error")
	}
	return &ExecutionResponse{
		ID:         exec.ID,
		WorkflowID: exec.WorkflowID,
		Status:     string(exec.Status),
		TotalCost:  exec.TotalCost,
		CostBudget: exec.CostBudget,
	}, nil
}

// GetExecution retrieves an execution by ID.
func (s *Server) GetExecution(ctx context.Context, id string) (*ExecutionResponse, error) {
	exec, err := s.handlers.GetExecution(ctx, id)
	if err != nil {
		s.logger.Error("execution not found", slog.String("id", id), slog.String("error", err.Error()))
		return nil, status.Errorf(codes.NotFound, "execution not found")
	}
	return &ExecutionResponse{
		ID:         exec.ID,
		WorkflowID: exec.WorkflowID,
		Status:     string(exec.Status),
		TotalCost:  exec.TotalCost,
		CostBudget: exec.CostBudget,
	}, nil
}

// CancelExecution cancels a running execution.
func (s *Server) CancelExecution(ctx context.Context, id string) error {
	if err := s.handlers.CancelExecution(ctx, id); err != nil {
		s.logger.Error("failed to cancel execution", slog.String("id", id), slog.String("error", err.Error()))
		return status.Errorf(codes.Internal, "internal server error")
	}
	return nil
}

// StreamExecution sends server-streaming execution events with a 30-minute timeout.
func (s *Server) StreamExecution(ctx context.Context, executionID string, sendFn func(*ExecutionEvent) error) error {
	streamCtx, streamCancel := context.WithTimeout(ctx, 30*time.Minute)
	defer streamCancel()

	ch := s.eventBus.Subscribe(executionID)
	if ch == nil {
		return status.Errorf(codes.ResourceExhausted, "too many subscribers for this execution")
	}
	defer s.eventBus.Unsubscribe(executionID, ch)

	for {
		select {
		case <-streamCtx.Done():
			return nil
		case event, ok := <-ch:
			if !ok {
				return nil
			}
			execEvent := &ExecutionEvent{
				Type:        string(event.Type),
				ExecutionID: event.ExecutionID,
				StepID:      event.StepID,
				Data:        event.Data,
				CostUSD:     event.CostUSD,
				Timestamp:   event.Timestamp,
			}
			if err := sendFn(execEvent); err != nil {
				return err
			}
		}
	}
}

// Health returns service health via gRPC.
func (s *Server) Health(ctx context.Context) (map[string]interface{}, error) {
	return s.handlers.Health(ctx)
}

// --- Interceptors ---

func (s *Server) loggingInterceptor(ctx context.Context, req interface{}, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
	start := time.Now()
	resp, err := handler(ctx, req)
	duration := time.Since(start)

	s.logger.Debug("gRPC request",
		slog.String("method", info.FullMethod),
		slog.Duration("duration", duration),
		slog.Bool("error", err != nil))

	return resp, err
}

func (s *Server) recoveryInterceptor(ctx context.Context, req interface{}, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp interface{}, err error) {
	defer func() {
		if r := recover(); r != nil {
			s.logger.Error("gRPC panic recovered", slog.Any("panic", r))
			err = status.Errorf(codes.Internal, "internal server error")
		}
	}()
	return handler(ctx, req)
}

func (s *Server) authInterceptor(ctx context.Context, req interface{}, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
	apiKey := os.Getenv("FOUNDRY_API_KEY")
	if apiKey == "" {
		return handler(ctx, req)
	}

	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing metadata")
	}

	tokens := md.Get("authorization")
	if len(tokens) == 0 {
		return nil, status.Error(codes.Unauthenticated, "missing authorization token")
	}

	token := strings.TrimPrefix(tokens[0], "Bearer ")
	if subtle.ConstantTimeCompare([]byte(token), []byte(apiKey)) != 1 {
		return nil, status.Error(codes.Unauthenticated, "invalid API key")
	}

	return handler(ctx, req)
}

func (s *Server) metricsInterceptor(ctx context.Context, req interface{}, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
	start := time.Now()
	resp, err := handler(ctx, req)
	duration := time.Since(start)
	s.logger.Debug("gRPC call completed",
		slog.String("method", info.FullMethod),
		slog.Duration("duration", duration),
		slog.Bool("error", err != nil))
	return resp, err
}

func (s *Server) streamAuthInterceptor(srv interface{}, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
	apiKey := os.Getenv("FOUNDRY_API_KEY")
	if apiKey == "" {
		return handler(srv, ss)
	}

	md, ok := metadata.FromIncomingContext(ss.Context())
	if !ok {
		return status.Error(codes.Unauthenticated, "missing metadata")
	}

	tokens := md.Get("authorization")
	if len(tokens) == 0 {
		return status.Error(codes.Unauthenticated, "missing authorization token")
	}

	token := strings.TrimPrefix(tokens[0], "Bearer ")
	if subtle.ConstantTimeCompare([]byte(token), []byte(apiKey)) != 1 {
		return status.Error(codes.Unauthenticated, "invalid API key")
	}

	return handler(srv, ss)
}

func (s *Server) streamLoggingInterceptor(srv interface{}, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
	s.logger.Debug("gRPC stream started", slog.String("method", info.FullMethod))
	err := handler(srv, ss)
	s.logger.Debug("gRPC stream ended",
		slog.String("method", info.FullMethod),
		slog.Bool("error", err != nil))
	return err
}
