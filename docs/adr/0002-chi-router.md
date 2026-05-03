# ADR-0002: Chi as HTTP Router

## Status

Accepted

## Context

Foundry's REST API needs a router that supports path parameters (`{id}`), middleware chaining, route grouping, and request throttling. Options considered:

1. **`net/http` (stdlib)** — minimal dependencies, verbose for complex routing
2. **Chi** — lightweight, idiomatic, compatible with `net/http` middleware
3. **Gin / Echo** — full frameworks with custom context types

## Decision

Use **[go-chi/chi](https://github.com/go-chi/chi)** as the HTTP router.

Chi was chosen because:
- It is fully compatible with `net/http.Handler`, so all standard middleware works unchanged
- Built-in middleware for request ID, throttling, heartbeat, and recovery matches Foundry's needs
- Route grouping allows clean separation of mutation (throttled at 100) and read-only (throttled at 200) endpoints
- No custom context — handlers receive standard `http.Request`, simplifying testing

## Consequences

**Positive:**
- Standard `net/http` handler signatures everywhere — no framework lock-in
- Chi's `middleware.Throttle` provides per-group concurrency limits without custom code
- Route groups make it straightforward to apply authentication or rate limits to subsets of endpoints

**Negative:**
- External dependency (though Chi has zero transitive dependencies itself)
- Team members unfamiliar with Chi must learn its `r.Route`/`r.Group` patterns

**Mitigations:**
- Chi's API surface is small; the entire route setup fits in a single `setupRoutes()` function
- If ever needed, migrating to stdlib or another router requires only changing route registration — handlers remain pure `net/http`
