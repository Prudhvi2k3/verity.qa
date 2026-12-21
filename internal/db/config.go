package db

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// Config holds the PostgreSQL connection parameters loaded from environment variables.
type Config struct {
	Host     string
	Port     int
	Name     string
	User     string
	Password string
	SSLMode  string
}

var validSSLModes = map[string]bool{
	"disable":     true,
	"allow":       true,
	"prefer":      true,
	"require":     true,
	"verify-ca":   true,
	"verify-full": true,
}

// LoadConfigFromEnv reads database configuration from DB_* environment variables
// and validates that all required settings are present and well-formed.
func LoadConfigFromEnv() (Config, error) {
	portStr := strings.TrimSpace(os.Getenv("DB_PORT"))
	var port int
	if portStr != "" {
		parsed, err := strconv.Atoi(portStr)
		if err != nil {
			return Config{}, fmt.Errorf("invalid DB_PORT %q: must be a number", portStr)
		}
		port = parsed
	}

	sslMode := strings.TrimSpace(os.Getenv("DB_SSLMODE"))
	if sslMode == "" {
		sslMode = "disable"
	}

	cfg := Config{
		Host:     strings.TrimSpace(os.Getenv("DB_HOST")),
		Port:     port,
		Name:     strings.TrimSpace(os.Getenv("DB_NAME")),
		User:     strings.TrimSpace(os.Getenv("DB_USER")),
		Password: os.Getenv("DB_PASSWORD"),
		SSLMode:  sslMode,
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate checks that required database settings are present and within valid ranges.
func (c Config) Validate() error {
	var missing []string
	if c.Host == "" {
		missing = append(missing, "DB_HOST")
	}
	if c.Port == 0 {
		missing = append(missing, "DB_PORT")
	}
	if c.Name == "" {
		missing = append(missing, "DB_NAME")
	}
	if c.User == "" {
		missing = append(missing, "DB_USER")
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required database configuration: %s", strings.Join(missing, ", "))
	}

	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("invalid DB_PORT %d: must be between 1 and 65535", c.Port)
	}
	if !validSSLModes[c.SSLMode] {
		return fmt.Errorf("invalid DB_SSLMODE %q: must be one of disable, allow, prefer, require, verify-ca, verify-full", c.SSLMode)
	}
	return nil
}

// ConnString returns a PostgreSQL connection URL suitable for pgxpool.ParseConfig.
func (c Config) ConnString() string {
	u := &url.URL{
		Scheme: "postgres",
		Host:   net.JoinHostPort(c.Host, strconv.Itoa(c.Port)),
		Path:   "/" + c.Name,
	}
	if c.Password != "" {
		u.User = url.UserPassword(c.User, c.Password)
	} else {
		u.User = url.User(c.User)
	}
	q := u.Query()
	q.Set("sslmode", c.SSLMode)
	u.RawQuery = q.Encode()
	return u.String()
}
