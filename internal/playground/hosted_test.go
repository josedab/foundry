package playground

import (
	"testing"
	"time"
)

func TestAuthSessionManager_CreateSession(t *testing.T) {
	config := DefaultAuthConfig()
	config.Enabled = true
	config.MaxSessionsPerUser = 2
	mgr := NewAuthSessionManager(config)

	session, err := mgr.CreateSession("user1", "user1@example.com")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if session.UserID != "user1" {
		t.Fatalf("expected user1, got %s", session.UserID)
	}
	if session.CreditLimit != config.FreeCreditsUSD {
		t.Fatalf("expected credit limit %f, got %f", config.FreeCreditsUSD, session.CreditLimit)
	}
	if !session.HasCredits() {
		t.Fatal("new session should have credits")
	}
}

func TestAuthSessionManager_SessionLimit(t *testing.T) {
	config := DefaultAuthConfig()
	config.MaxSessionsPerUser = 1
	mgr := NewAuthSessionManager(config)

	_, err := mgr.CreateSession("user1", "")
	if err != nil {
		t.Fatalf("first session should succeed: %v", err)
	}

	_, err = mgr.CreateSession("user1", "")
	if err == nil {
		t.Fatal("second session should fail due to limit")
	}
}

func TestAuthSessionManager_ValidateToken(t *testing.T) {
	mgr := NewAuthSessionManager(DefaultAuthConfig())

	session, _ := mgr.CreateSession("user1", "")

	valid, err := mgr.ValidateToken(session.APIToken)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if valid.UserID != "user1" {
		t.Fatal("token should resolve to user1")
	}

	_, err = mgr.ValidateToken("invalid-token")
	if err == nil {
		t.Fatal("invalid token should fail")
	}
}

func TestAuthSessionManager_RecordUsage(t *testing.T) {
	config := DefaultAuthConfig()
	config.FreeCreditsUSD = 1.0
	mgr := NewAuthSessionManager(config)

	session, _ := mgr.CreateSession("user1", "")

	err := mgr.RecordUsage(session.APIToken, 0.5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	err = mgr.RecordUsage(session.APIToken, 0.6)
	if err == nil {
		t.Fatal("should fail when exceeding credits")
	}
}

func TestPlaygroundRateLimiter(t *testing.T) {
	rl := NewPlaygroundRateLimiter(3)

	for i := 0; i < 3; i++ {
		if !rl.Allow("192.168.1.1") {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}

	if rl.Allow("192.168.1.1") {
		t.Fatal("4th request should be rate limited")
	}

	// Different IP should still be allowed
	if !rl.Allow("192.168.1.2") {
		t.Fatal("different IP should be allowed")
	}
}

func TestResourceLimits_Validate(t *testing.T) {
	limits := DefaultResourceLimits()

	err := limits.ValidateExecution(5, 0.5)
	if err != nil {
		t.Fatalf("valid execution should pass: %v", err)
	}

	err = limits.ValidateExecution(100, 0.5)
	if err == nil {
		t.Fatal("too many steps should fail")
	}

	err = limits.ValidateExecution(5, 100.0)
	if err == nil {
		t.Fatal("excessive cost should fail")
	}
}

func TestUserSession_Credits(t *testing.T) {
	session := &UserSession{
		CreditLimit: 5.0,
		CreditsUsed: 3.0,
		ExpiresAt:   time.Now().Add(1 * time.Hour),
	}

	if !session.HasCredits() {
		t.Fatal("should have credits")
	}
	if session.RemainingCredits() != 2.0 {
		t.Fatalf("expected 2.0 remaining, got %f", session.RemainingCredits())
	}
	if session.IsExpired() {
		t.Fatal("should not be expired")
	}
}

func TestMonacoConfig(t *testing.T) {
	config := DefaultMonacoConfig()
	if config.Language != "yaml" {
		t.Fatalf("expected yaml, got %s", config.Language)
	}
	if !config.LivePreview {
		t.Fatal("live preview should be enabled")
	}
	if len(config.AutocompleteFields) == 0 {
		t.Fatal("should have autocomplete fields")
	}
}
