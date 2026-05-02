// Package config loads application configuration from environment variables
// with sensible defaults and validation.
//
// All configuration is read via os.Getenv with clamping for worker pools,
// ports, and timeouts. See .env.example for the full list of variables.
package config
