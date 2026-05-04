package versioning

import (
	"fmt"
	"net/http"
)

// HeaderRouter wraps a VersionStore to support HTTP header-based version overrides.
type HeaderRouter struct {
	store *VersionStore
}

// NewHeaderRouter creates a HeaderRouter backed by the given VersionStore.
func NewHeaderRouter(store *VersionStore) *HeaderRouter {
	return &HeaderRouter{store: store}
}

// RouteWithHeaders selects a workflow version using HTTP headers, falling back
// to canary routing when no override is present.
//
// Supported headers:
//   - X-Foundry-Version: pin a specific version (e.g. "v1.2.3")
//   - X-Foundry-Canary: "true" forces the canary version, "false" forces stable
func (hr *HeaderRouter) RouteWithHeaders(workflowName string, headers http.Header) (string, error) {
	// Explicit version pin takes highest priority.
	if v := headers.Get("X-Foundry-Version"); v != "" {
		wf, err := hr.store.GetVersion(workflowName, v)
		if err != nil {
			return "", fmt.Errorf("header version override: %w", err)
		}
		return wf.ID, nil
	}

	// Canary force flag.
	if c := headers.Get("X-Foundry-Canary"); c != "" {
		switch c {
		case "true":
			return hr.routeCanaryVersion(workflowName)
		case "false":
			return hr.routeStableVersion(workflowName)
		}
	}

	// Default: weighted canary routing.
	return hr.store.RouteCanary(workflowName)
}

// routeCanaryVersion returns the canary (lowest-weight non-primary) version ID.
func (hr *HeaderRouter) routeCanaryVersion(workflowName string) (string, error) {
	hr.store.mu.RLock()
	defer hr.store.mu.RUnlock()

	config, ok := hr.store.canaries[workflowName]
	if !ok || len(config.Versions) == 0 {
		return "", fmt.Errorf("no canary configured for workflow %s", workflowName)
	}

	// Pick the version with the lowest weight (the canary).
	best := config.Versions[0]
	for _, vw := range config.Versions[1:] {
		if vw.Weight < best.Weight {
			best = vw
		}
	}
	return best.WorkflowID, nil
}

// routeStableVersion returns the stable (highest-weight) version ID.
func (hr *HeaderRouter) routeStableVersion(workflowName string) (string, error) {
	hr.store.mu.RLock()
	defer hr.store.mu.RUnlock()

	config, ok := hr.store.canaries[workflowName]
	if !ok || len(config.Versions) == 0 {
		// No canary — latest version is stable.
		versions := hr.store.versions[workflowName]
		if len(versions) == 0 {
			return "", fmt.Errorf("no versions found for workflow %s", workflowName)
		}
		return versions[len(versions)-1].ID, nil
	}

	best := config.Versions[0]
	for _, vw := range config.Versions[1:] {
		if vw.Weight > best.Weight {
			best = vw
		}
	}
	return best.WorkflowID, nil
}
