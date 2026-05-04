package webhooks

import (
	"net"
	"testing"
)

func TestValidateWebhookURL_Schemes(t *testing.T) {
	tests := []struct {
		url     string
		wantErr bool
	}{
		{"https://example.com/hook", false},
		{"http://example.com/hook", false},
		{"ftp://example.com/hook", true},
		{"ssh://example.com/hook", true},
		{"file:///etc/passwd", true},
		{"javascript:alert(1)", true},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			err := validateWebhookURL(tt.url)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateWebhookURL(%q) err=%v, wantErr=%v", tt.url, err, tt.wantErr)
			}
		})
	}
}

func TestValidateWebhookURL_PrivateIPs(t *testing.T) {
	privateURLs := []string{
		"http://127.0.0.1/hook",
		"http://10.0.0.1/hook",
		"http://10.255.255.255/hook",
		"http://192.168.0.1/hook",
		"http://192.168.1.100/hook",
		"http://172.16.0.1/hook",
		"http://172.31.255.255/hook",
		"http://169.254.169.254/latest/meta-data/", // AWS metadata SSRF
		"http://0.0.0.0/hook",
	}
	for _, u := range privateURLs {
		t.Run(u, func(t *testing.T) {
			err := validateWebhookURL(u)
			if err == nil {
				t.Errorf("expected rejection for private IP URL %q", u)
			}
		})
	}
}

func TestValidateWebhookURL_LocalhostBlocking(t *testing.T) {
	localhostURLs := []string{
		"http://localhost/hook",
		"http://LOCALHOST/hook",
		"http://ip6-localhost/hook",
		"http://ip6-loopback/hook",
	}
	for _, u := range localhostURLs {
		t.Run(u, func(t *testing.T) {
			err := validateWebhookURL(u)
			if err == nil {
				t.Errorf("expected rejection for localhost URL %q", u)
			}
		})
	}
}

func TestValidateWebhookURL_EmptyHostname(t *testing.T) {
	err := validateWebhookURL("http:///path")
	if err == nil {
		t.Error("expected error for empty hostname")
	}
}

func TestValidateWebhookURL_InvalidURL(t *testing.T) {
	err := validateWebhookURL("://invalid")
	if err == nil {
		t.Error("expected error for invalid URL")
	}
}

func TestIsPrivateIP(t *testing.T) {
	tests := []struct {
		ip      string
		private bool
	}{
		{"127.0.0.1", true},     // loopback
		{"127.0.0.2", true},     // loopback
		{"10.0.0.1", true},      // private
		{"172.16.0.1", true},    // private
		{"172.31.0.1", true},    // private
		{"192.168.0.1", true},   // private
		{"169.254.1.1", true},   // link-local unicast
		{"0.0.0.0", true},       // unspecified
		{"::1", true},           // IPv6 loopback
		{"fe80::1", true},       // IPv6 link-local
		{"::", true},            // IPv6 unspecified
		{"8.8.8.8", false},      // public
		{"1.1.1.1", false},      // public
		{"203.0.113.1", false},  // public
	}
	for _, tt := range tests {
		t.Run(tt.ip, func(t *testing.T) {
			ip := net.ParseIP(tt.ip)
			if ip == nil {
				t.Fatalf("failed to parse IP %q", tt.ip)
			}
			got := isPrivateIP(ip)
			if got != tt.private {
				t.Errorf("isPrivateIP(%s) = %v, want %v", tt.ip, got, tt.private)
			}
		})
	}
}

func TestSanitizeURL(t *testing.T) {
	tests := []struct {
		input    string
		contains string
	}{
		{"https://example.com/hook", "example.com/hook"},
		{"https://example.com/hook?secret=abc&token=xyz", "REDACTED"},
		{"https://user:pass@example.com/hook", "%2A%2A%2A@example.com"},
		{"://invalid", "***"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := sanitizeURL(tt.input)
			if got == "" {
				t.Error("empty result")
			}
			found := false
			if len(tt.contains) > 0 {
				for i := 0; i <= len(got)-len(tt.contains); i++ {
					if got[i:i+len(tt.contains)] == tt.contains {
						found = true
						break
					}
				}
			}
			if !found {
				t.Errorf("sanitizeURL(%q) = %q, expected to contain %q", tt.input, got, tt.contains)
			}
		})
	}
}

func TestSanitizeURL_NoQueryNoUser(t *testing.T) {
	got := sanitizeURL("https://example.com/hook")
	if got != "https://example.com/hook" {
		t.Errorf("expected unchanged URL, got %q", got)
	}
}
