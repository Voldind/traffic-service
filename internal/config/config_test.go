package config

import (
	"os"
	"strings"
	"testing"
	"time"
)

var allConfigEnvKeys = []string{
	"POSTGRES_HOST",
	"POSTGRES_PORT",
	"POSTGRES_USER",
	"POSTGRES_PASSWORD",
	"POSTGRES_DB",
	"POSTGRES_SSLMODE",
	"INGEST_API_KEY",
	"DEFAULT_ADMIN_USER",
	"DEFAULT_ADMIN_PASS",
	"HTTP_PORT",
	"INGEST_BUFFER_SIZE",
	"BATCH_SIZE",
	"BATCH_FLUSH_INTERVAL",
	"MAX_INGEST_BODY_BYTES",
	"MAX_IMPORT_FILE_BYTES",
	"SESSION_TTL",
	"SHUTDOWN_TIMEOUT",
}

func clearConfigEnv(t *testing.T) {
	t.Helper()
	for _, k := range allConfigEnvKeys {
		// t.Setenv регистрирует восстановление исходного значения после теста,
		// а os.Unsetenv убирает переменную на время самого теста.
		t.Setenv(k, "")
		if err := os.Unsetenv(k); err != nil {
			t.Fatalf("unset %s: %v", k, err)
		}
	}
}

func setRequiredEnv(t *testing.T) {
	t.Helper()
	clearConfigEnv(t)
	t.Setenv("POSTGRES_HOST", "127.0.0.1")
	t.Setenv("POSTGRES_PORT", "5433")
	t.Setenv("POSTGRES_USER", "traffic_user")
	t.Setenv("POSTGRES_PASSWORD", "p@ss:w/ord#1")
	t.Setenv("POSTGRES_DB", "traffic_db")
	t.Setenv("POSTGRES_SSLMODE", "disable")
	t.Setenv("INGEST_API_KEY", "secret-api-key")
	t.Setenv("DEFAULT_ADMIN_USER", "admin")
	t.Setenv("DEFAULT_ADMIN_PASS", "admin-pass-123")
}

func TestLoadDefaultsAndDatabaseURL(t *testing.T) {
	setRequiredEnv(t)

	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}

	if cfg.HTTPPort != defaultHTTPPort {
		t.Errorf("HTTPPort = %d, want %d", cfg.HTTPPort, defaultHTTPPort)
	}
	if cfg.BatchFlushInterval != defaultBatchFlushInterval {
		t.Errorf("BatchFlushInterval = %s, want %s", cfg.BatchFlushInterval, defaultBatchFlushInterval)
	}

	wantDSN := "postgres://traffic_user:p%40ss%3Aw%2Ford%231@127.0.0.1:5433/traffic_db?sslmode=disable"
	if got := cfg.DatabaseURL(); got != wantDSN {
		t.Errorf("DatabaseURL() = %q, want %q", got, wantDSN)
	}
}

func TestLoadCLIOverridesEnv(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("HTTP_PORT", "9090")
	t.Setenv("BATCH_FLUSH_INTERVAL", "2s")

	args := []string{
		"-port", "7070",
		"-db-host", "db.internal",
		"-db-port", "5434",
		"-db-user", "cli_user",
		"-db-password", "cli_pass",
		"-db-name", "cli_db",
	}

	cfg, err := Load(args)
	if err != nil {
		t.Fatalf("Load(args) unexpected error: %v", err)
	}

	if cfg.HTTPPort != 7070 {
		t.Errorf("HTTPPort = %d, want 7070", cfg.HTTPPort)
	}
	if cfg.PostgresHost != "db.internal" || cfg.PostgresPort != 5434 || cfg.PostgresUser != "cli_user" || cfg.PostgresDB != "cli_db" {
		t.Errorf("CLI flags did not override ENV: %+v", cfg)
	}
	if cfg.BatchFlushInterval != 2*time.Second {
		t.Errorf("BatchFlushInterval = %s, want 2s", cfg.BatchFlushInterval)
	}
}

func TestLoadFailFastMissingRequiredEnv(t *testing.T) {
	requiredKeys := []string{
		"POSTGRES_HOST",
		"POSTGRES_PORT",
		"POSTGRES_USER",
		"POSTGRES_PASSWORD",
		"POSTGRES_DB",
		"POSTGRES_SSLMODE",
		"INGEST_API_KEY",
		"DEFAULT_ADMIN_USER",
		"DEFAULT_ADMIN_PASS",
	}

	for _, missing := range requiredKeys {
		t.Run("missing_"+missing, func(t *testing.T) {
			setRequiredEnv(t)
			if err := os.Unsetenv(missing); err != nil {
				t.Fatalf("unset %s: %v", missing, err)
			}

			_, err := Load(nil)
			if err == nil {
				t.Fatalf("expected error when %s is missing, got nil", missing)
			}
			if !strings.Contains(err.Error(), missing) {
				t.Errorf("error %q does not mention missing key %s", err.Error(), missing)
			}
		})
	}
}

func TestLoadFailFastInvalidValues(t *testing.T) {
	cases := []struct {
		name string
		key  string
		val  string
	}{
		{name: "bad_postgres_port", key: "POSTGRES_PORT", val: "abc"},
		{name: "out_of_range_port", key: "POSTGRES_PORT", val: "70000"},
		{name: "bad_http_port", key: "HTTP_PORT", val: "not-a-port"},
		{name: "bad_batch_flush_interval", key: "BATCH_FLUSH_INTERVAL", val: "xyz"},
		{name: "negative_batch_size", key: "BATCH_SIZE", val: "-5"},
		{name: "bad_sslmode", key: "POSTGRES_SSLMODE", val: "invalid-mode"},
		{name: "bad_max_ingest_body", key: "MAX_INGEST_BODY_BYTES", val: "10mb"},
		{name: "zero_session_ttl", key: "SESSION_TTL", val: "0s"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setRequiredEnv(t)
			t.Setenv(tc.key, tc.val)

			if _, err := Load(nil); err == nil {
				t.Fatalf("expected Fail Fast error for %s=%q, got nil", tc.key, tc.val)
			}
		})
	}
}
