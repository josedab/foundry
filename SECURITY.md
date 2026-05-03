# Security Policy

## Supported Versions

| Version | Supported          |
| ------- | ------------------ |
| latest  | :white_check_mark: |
| < latest | :x:               |

## Reporting a Vulnerability

We take security issues seriously. If you discover a security vulnerability in
Foundry, please report it responsibly.

**Do NOT open a public GitHub issue for security vulnerabilities.**

### How to Report

1. **Email**: Send a detailed report to **security@foundry-ai.dev**
2. **Subject line**: `[SECURITY] Brief description of the vulnerability`
3. **Include**:
   - Description of the vulnerability
   - Steps to reproduce
   - Potential impact
   - Suggested fix (if any)

### What to Expect

- **Acknowledgment**: We will acknowledge receipt within **48 hours**
- **Assessment**: We will assess the vulnerability and determine its severity within **5 business days**
- **Resolution**: We aim to release a fix within **30 days** for critical issues
- **Disclosure**: We will coordinate disclosure timing with you

### Scope

The following are in scope for security reports:

- Authentication and authorization bypasses
- SQL injection or other injection attacks
- Secrets or credentials exposed in code or logs
- Denial of service vulnerabilities
- Dependency vulnerabilities with a known exploit

### Out of Scope

- Issues in dependencies without a known exploit path in Foundry
- Social engineering attacks
- Issues requiring physical access

## Security Best Practices

When deploying Foundry in production:

- Always set `FOUNDRY_API_KEY` to enable API authentication
- Use TLS termination (via reverse proxy) for all traffic
- Set `FOUNDRY_DEV_MODE=false` in production
- Rotate API keys regularly
- Keep Foundry and its dependencies up to date

## Security Headers

Foundry sets the following HTTP security headers on **all** responses via middleware:

| Header | Value | Purpose |
|--------|-------|---------|
| `Strict-Transport-Security` | `max-age=63072000; includeSubDomains` | Enforce HTTPS (HSTS) |
| `Content-Security-Policy` | `default-src 'self'; script-src 'self'; style-src 'self'` | Restrict content loading to same origin (dashboard SPA) |
| `X-Frame-Options` | `DENY` | Prevent clickjacking |
| `X-Content-Type-Options` | `nosniff` | Prevent MIME-type sniffing |
| `Referrer-Policy` | `no-referrer` | Suppress referrer headers |
| `Cache-Control` | `no-store` | Prevent response caching |
| `Permissions-Policy` | `camera=(), microphone=(), geolocation=()` | Disable access to camera, microphone, and geolocation APIs |

> **Reverse proxy deployments:** If Foundry runs behind nginx, Caddy, or another reverse proxy, these headers are already set by Foundry. Configure your proxy to avoid duplicating them (e.g., use `proxy_pass_header` in nginx or let Caddy's `header` directive only add headers Foundry doesn't set). Duplicate or conflicting `Strict-Transport-Security` values can cause browser warnings.
