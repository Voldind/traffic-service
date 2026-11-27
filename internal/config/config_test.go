package config

import (
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("APP_PORT", "")
	t.Setenv("APP_DATA_DIR", "")
	t.Setenv("APP_WORKERS", "")
	t.Setenv("APP_BACKUP_INTERVAL", "")

	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Port != defaultPort {
		t.Errorf("Port = %q, want %q", cfg.Port, defaultPort)
	}
	if cfg.DataDir != defaultDataDir {
		t.Errorf("DataDir = %q, want %q", cfg.DataDir, defaultDataDir)
	}
	if cfg.Workers != defaultWorkers {
		t.Errorf("Workers = %d, want %d", cfg.Workers, defaultWorkers)
	}
	if cfg.BackupInterval != defaultBackupInterval {
		t.Errorf("BackupInterval = %v, want %v", cfg.BackupInterval, defaultBackupInterval)
	}
}

func TestLoadFromEnvAndFlags(t *testing.T) {
	t.Setenv("APP_PORT", "9090")
	t.Setenv("APP_DATA_DIR", "/tmp/traffic-data")
	t.Setenv("APP_WORKERS", "8")
	t.Setenv("APP_BACKUP_INTERVAL", "30m")

	cfg, err := Load([]string{"-port", "7070"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Port != "7070" {
		t.Errorf("Port = %q, want %q (flag should override env)", cfg.Port, "7070")
	}
	if cfg.DataDir != "/tmp/traffic-data" {
		t.Errorf("DataDir = %q, want %q", cfg.DataDir, "/tmp/traffic-data")
	}
	if cfg.Workers != 8 {
		t.Errorf("Workers = %d, want 8", cfg.Workers)
	}
	if cfg.BackupInterval != 30*time.Minute {
		t.Errorf("BackupInterval = %v, want 30m", cfg.BackupInterval)
	}
}

func TestLoadValidationErrors(t *testing.T) {
	t.Setenv("APP_WORKERS", "0")

	if _, err := Load(nil); err == nil {
		t.Fatal("expected error for zero workers, got nil")
	}
}
