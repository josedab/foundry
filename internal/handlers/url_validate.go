package handlers

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// skipURLValidation disables SSRF checks (testing only).
var skipURLValidation = false

// validateURL checks that a URL is safe to request, blocking private IPs,
// localhost, link-local addresses, and cloud metadata endpoints.
func validateURL(rawURL string) error {
	if skipURLValidation {
		return nil
	}

	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}

	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}

	hostname := u.Hostname()
	if hostname == "" {
		return fmt.Errorf("URL has no hostname")
	}

	lower := strings.ToLower(hostname)
	if lower == "localhost" {
		return fmt.Errorf("requests to localhost are not allowed")
	}

	// Block cloud metadata endpoints
	if hostname == "169.254.169.254" || lower == "metadata.google.internal" {
		return fmt.Errorf("requests to cloud metadata endpoints are not allowed")
	}

	ip := net.ParseIP(hostname)
	if ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return fmt.Errorf("requests to private/reserved IP addresses are not allowed")
		}
	}

	return nil
}
