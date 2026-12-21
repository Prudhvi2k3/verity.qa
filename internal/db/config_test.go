package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadConfigFromEnv_Valid(t *testing.T) {
	t.Setenv("DB_HOST", "localhost")
	t.Setenv("DB_PORT", "5432")
	t.Setenv("DB_NAME", "qa_management")
	t.Setenv("DB_USER", "postgres")
	t.Setenv("DB_PASSWORD", "secret")
	t.Setenv("DB_SSLMODE", "")

	cfg, err := LoadConfigFromEnv()
	if err != nil {
		t.Fatalf("expected valid config, got error: %v", err)
	}
	if cfg.SSLMode != "disable" {
		t.Errorf("expected default SSLMode 'disable', got %q", cfg.SSLMode)
	}
	if got := cfg.ConnString(); got != "postgres://postgres:secret@localhost:5432/qa_management?sslmode=disable" {
		t.Errorf("unexpected ConnString: %s", got)
	}
}

func TestLoadConfigFromEnv_MissingFields(t *testing.T) {
	t.Setenv("DB_HOST", "")
	t.Setenv("DB_PORT", "")
	t.Setenv("DB_NAME", "")
	t.Setenv("DB_USER", "")
	t.Setenv("DB_PASSWORD", "")
	t.Setenv("DB_SSLMODE", "")

	_, err := LoadConfigFromEnv()
	if err == nil {
		t.Fatal("expected error for missing fields, got nil")
	}
	for _, field := range []string{"DB_HOST", "DB_PORT", "DB_NAME", "DB_USER"} {
		if !strings.Contains(err.Error(), field) {
			t.Errorf("expected error to mention %s, got: %v", field, err)
		}
	}
}

func TestLoadConfigFromEnv_InvalidPortAndSSLMode(t *testing.T) {
	t.Setenv("DB_HOST", "localhost")
	t.Setenv("DB_NAME", "qa_management")
	t.Setenv("DB_USER", "postgres")

	t.Setenv("DB_PORT", "not-a-number")
	if _, err := LoadConfigFromEnv(); err == nil || !strings.Contains(err.Error(), "DB_PORT") {
		t.Errorf("expected DB_PORT parse error, got %v", err)
	}

	t.Setenv("DB_PORT", "70000")
	if _, err := LoadConfigFromEnv(); err == nil || !strings.Contains(err.Error(), "between 1 and 65535") {
		t.Errorf("expected DB_PORT range error, got %v", err)
	}

	t.Setenv("DB_PORT", "5432")
	t.Setenv("DB_SSLMODE", "invalid-mode")
	if _, err := LoadConfigFromEnv(); err == nil || !strings.Contains(err.Error(), "DB_SSLMODE") {
		t.Errorf("expected DB_SSLMODE error, got %v", err)
	}
}

func TestLoadDotEnv(t *testing.T) {
	// Missing file should not error.
	if err := LoadDotEnv(filepath.Join(t.TempDir(), "missing.env")); err != nil {
		t.Fatalf("expected nil for missing file, got: %v", err)
	}

	envPath := filepath.Join(t.TempDir(), ".env")
	content := "# comment\nDB_HOST=127.0.0.1\nDB_NAME=\"qa_management\"\nDB_USER='postgres'\n"
	if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	// Pre-set DB_HOST should not be overwritten by .env.
	t.Setenv("DB_HOST", "db.internal")
	t.Setenv("DB_NAME", "")
	t.Setenv("DB_USER", "")
	os.Unsetenv("DB_NAME")
	os.Unsetenv("DB_USER")

	if err := LoadDotEnv(envPath); err != nil {
		t.Fatalf("LoadDotEnv failed: %v", err)
	}
	if got := os.Getenv("DB_HOST"); got != "db.internal" {
		t.Errorf("expected existing DB_HOST to be preserved, got %q", got)
	}
	if got := os.Getenv("DB_NAME"); got != "qa_management" {
		t.Errorf("expected DB_NAME 'qa_management', got %q", got)
	}
	if got := os.Getenv("DB_USER"); got != "postgres" {
		t.Errorf("expected DB_USER 'postgres', got %q", got)
	}
}
