package identity

import (
	"crypto/rand"
	"encoding/hex"
)

// OIDCConfig configures OIDC identity provider integration.
type OIDCConfig struct {
	Issuer        string   `json:"issuer"`
	ClientID      string   `json:"client_id"`
	ClientSecret  string   `json:"client_secret"`
	RedirectURL   string   `json:"redirect_url"`
	Scopes        []string `json:"scopes"`
	UsernameClaim string   `json:"username_claim,omitempty"` // default: "email"
	GroupsClaim   string   `json:"groups_claim,omitempty"`   // default: "groups"
}

// SAMLConfig configures SAML 2.0 identity provider integration.
type SAMLConfig struct {
	EntityID             string `json:"entity_id"`
	SSOURL               string `json:"sso_url"`
	Certificate          string `json:"certificate"`
	NameIDFormat         string `json:"name_id_format,omitempty"`
	AssertionConsumerURL string `json:"assertion_consumer_url"`
}

// ConfigureOIDC sets up OIDC authentication.
func (m *Manager) ConfigureOIDC(config OIDCConfig) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if config.UsernameClaim == "" {
		config.UsernameClaim = "email"
	}
	if config.GroupsClaim == "" {
		config.GroupsClaim = "groups"
	}
	if len(config.Scopes) == 0 {
		config.Scopes = []string{"openid", "profile", "email"}
	}
	m.oidcConfig = &config
	m.logger.Info("OIDC configured", "issuer", config.Issuer)
}

// ConfigureSAML sets up SAML 2.0 authentication.
func (m *Manager) ConfigureSAML(config SAMLConfig) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.samlConfig = &config
	m.logger.Info("SAML configured", "entity_id", config.EntityID)
}

func generateToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand.Read failed: " + err.Error())
	}
	return hex.EncodeToString(b)
}

func generateAPIKey() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand.Read failed: " + err.Error())
	}
	return "fnd_" + hex.EncodeToString(b)
}
