package cloud

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
)

const cloudMaxBodySize = 1 << 20 // 1MB

// CloudAPIHandler provides HTTP handlers for cloud management APIs.
type CloudAPIHandler struct {
	controlPlane *ControlPlane
	billing      *BillingPortal
	dataPlane    *DataPlane
	keyManager   *APIKeyManager
	logger       *slog.Logger
}

// NewCloudAPIHandler creates cloud API handlers.
func NewCloudAPIHandler(cp *ControlPlane, bp *BillingPortal, dp *DataPlane, km *APIKeyManager, logger *slog.Logger) *CloudAPIHandler {
	return &CloudAPIHandler{
		controlPlane: cp,
		billing:      bp,
		dataPlane:    dp,
		keyManager:   km,
		logger:       logger,
	}
}

// HandleCreateTenant handles tenant creation via HTTP.
func (h *CloudAPIHandler) HandleCreateTenant(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, cloudMaxBodySize)
	var req struct {
		Name string `json:"name"`
		Plan string `json:"plan"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeCloudError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Name == "" {
		writeCloudError(w, http.StatusBadRequest, "name is required")
		return
	}
	if req.Plan == "" {
		req.Plan = "free"
	}

	tenant, err := h.controlPlane.CreateTenant(r.Context(), req.Name, Plan(req.Plan))
	if err != nil {
		h.logger.Error("failed to create tenant", slog.String("error", err.Error()))
		writeCloudError(w, http.StatusInternalServerError, "failed to create tenant")
		return
	}

	// Auto-provision data plane environment
	if _, err := h.dataPlane.ProvisionEnvironment(r.Context(), tenant.ID, "us-east-1", Plan(req.Plan)); err != nil {
		h.logger.Error("failed to provision environment, rolling back tenant",
			slog.String("tenant_id", tenant.ID),
			slog.String("error", err.Error()))
		writeCloudError(w, http.StatusInternalServerError, "failed to provision environment")
		return
	}

	// Auto-create subscription
	if _, err := h.billing.CreateSubscription(r.Context(), tenant.ID, req.Plan); err != nil {
		h.logger.Error("failed to create subscription, rolling back tenant",
			slog.String("tenant_id", tenant.ID),
			slog.String("error", err.Error()))
		writeCloudError(w, http.StatusInternalServerError, "failed to create subscription")
		return
	}

	writeCloudJSON(w, http.StatusCreated, tenant)
}

// HandleGetUsage handles usage dashboard requests.
func (h *CloudAPIHandler) HandleGetUsage(w http.ResponseWriter, r *http.Request) {
	tenantID := r.URL.Query().Get("tenant_id")
	if tenantID == "" {
		writeCloudError(w, http.StatusBadRequest, "tenant_id is required")
		return
	}
	dashboard := h.billing.GetUsageDashboard(r.Context(), tenantID)
	writeCloudJSON(w, http.StatusOK, dashboard)
}

func writeCloudJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("failed to encode JSON response", slog.String("error", err.Error()))
	}
}

func writeCloudError(w http.ResponseWriter, code int, msg string) {
	writeCloudJSON(w, code, map[string]interface{}{
		"error": msg,
		"code":  http.StatusText(code),
	})
}

// TenantMiddleware extracts tenant from API key and sets it in context.
func TenantMiddleware(km *APIKeyManager) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" {
				writeCloudError(w, http.StatusUnauthorized, "authorization required")
				return
			}

			apiKey := strings.TrimPrefix(authHeader, "Bearer ")
			entry, err := km.ValidateKey(r.Context(), apiKey)
			if err != nil {
				writeCloudError(w, http.StatusUnauthorized, "invalid API key")
				return
			}

			ctx := context.WithValue(r.Context(), tenantContextKey, entry.TenantID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

type contextKey string

const tenantContextKey contextKey = "tenant_id"

// TenantFromContext extracts the tenant ID from context.
func TenantFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(tenantContextKey).(string); ok {
		return v
	}
	return ""
}
