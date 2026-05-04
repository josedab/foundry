// Package cloud - Billing portal, Stripe integration, data plane isolation,
// and tenant lifecycle management for Foundry Cloud managed SaaS.
//
// Domain logic is organized across files:
//   - billing_portal.go: BillingPortal, subscriptions, invoices, payment methods
//   - data_plane.go: DataPlane, execution environments, edge regions
//   - api_key.go: APIKeyManager for tenant API key issuance and rotation
//   - handlers.go: HTTP handlers, middleware, and JSON helpers
package cloud
