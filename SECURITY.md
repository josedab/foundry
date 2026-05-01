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
