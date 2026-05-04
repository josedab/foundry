// Package telemetry provides OpenTelemetry tracing and metrics integration
// with full OTLP gRPC exporter, span enrichment, and context propagation.
package telemetry

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"
)

// Tracer returns the global Foundry tracer.
func Tracer() trace.Tracer {
	return otel.Tracer("foundry")
}

// Setup initializes OpenTelemetry tracing with an OTLP gRPC exporter.
// When otlpEndpoint is empty, telemetry is disabled (noop).
func Setup(serviceName, otlpEndpoint string, logger *slog.Logger) (shutdown func(), err error) {
	if otlpEndpoint == "" {
		logger.Info("OTLP endpoint not configured, telemetry disabled")
		return func() {}, nil
	}

	ctx := context.Background()

	// Create OTLP gRPC exporter
	opts := []otlptracegrpc.Option{
		otlptracegrpc.WithEndpoint(otlpEndpoint),
	}
	if strings.EqualFold(os.Getenv("OTEL_EXPORTER_OTLP_INSECURE"), "true") {
		opts = append(opts, otlptracegrpc.WithInsecure())
	}
	exporter, err := otlptracegrpc.New(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("creating OTLP exporter: %w", err)
	}

	// Create resource with service information
	res, err := resource.Merge(
		resource.Default(),
		resource.NewWithAttributes(
			semconv.SchemaURL,
			semconv.ServiceName(serviceName),
			attribute.String("service.version", "0.1.0"),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("creating resource: %w", err)
	}

	// Create trace provider with batching
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter,
			sdktrace.WithBatchTimeout(5*time.Second),
			sdktrace.WithMaxExportBatchSize(512),
		),
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
	)

	// Set global providers
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	logger.Info("OpenTelemetry configured",
		slog.String("endpoint", otlpEndpoint),
		slog.String("service", serviceName))

	shutdown = func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := tp.Shutdown(shutdownCtx); err != nil {
			logger.Error("telemetry shutdown error", slog.String("error", err.Error()))
		}
		logger.Info("telemetry shutdown complete")
	}
	return shutdown, nil
}

// StartSpan creates a new span with the given name and step-related attributes.
func StartSpan(ctx context.Context, name string, attrs ...attribute.KeyValue) (context.Context, trace.Span) {
	return Tracer().Start(ctx, name,
		trace.WithAttributes(attrs...),
		trace.WithSpanKind(trace.SpanKindInternal),
	)
}

// StepAttributes returns common span attributes for a step execution.
func StepAttributes(stepID, stepType, handler string, costUSD float64) []attribute.KeyValue {
	return []attribute.KeyValue{
		attribute.String("foundry.step.id", stepID),
		attribute.String("foundry.step.type", stepType),
		attribute.String("foundry.step.handler", handler),
		attribute.Float64("foundry.step.cost_usd", costUSD),
	}
}

// ExecutionAttributes returns span attributes for a workflow execution.
func ExecutionAttributes(executionID, workflowID string) []attribute.KeyValue {
	return []attribute.KeyValue{
		attribute.String("foundry.execution.id", executionID),
		attribute.String("foundry.workflow.id", workflowID),
	}
}

// RecordError records an error on the current span.
func RecordError(span trace.Span, err error) {
	if err != nil {
		span.RecordError(err)
		span.SetAttributes(attribute.Bool("foundry.error", true))
	}
}

// SetStepCost adds cost information to the span after step completion.
func SetStepCost(span trace.Span, costUSD float64, model string) {
	span.SetAttributes(
		attribute.Float64("foundry.step.cost_usd", costUSD),
		attribute.String("foundry.step.model", model),
	)
}
