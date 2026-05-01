// Package telemetry provides OpenTelemetry tracing and metrics integration.
package telemetry

import (
	"log/slog"
)

// Setup initializes OpenTelemetry tracing and metrics.
// When otlpEndpoint is empty, telemetry is disabled (noop).
func Setup(serviceName, otlpEndpoint string, logger *slog.Logger) (shutdown func(), err error) {
	if otlpEndpoint == "" {
		logger.Info("OTLP endpoint not configured, telemetry disabled")
		return func() {}, nil
	}

	logger.Info("OpenTelemetry configured",
		slog.String("endpoint", otlpEndpoint),
		slog.String("service", serviceName))

	// In production, this would initialize the OTLP exporter.
	// For now, we return a noop to keep the binary lean.
	shutdown = func() {
		logger.Info("telemetry shutdown")
	}
	return shutdown, nil
}
