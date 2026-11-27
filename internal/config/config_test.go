package config

import (
	"strings"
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

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name        string
		env         map[string]string
		args        []string
		wantErrPart string
	}{
		{
			name:        "invalid APP_WORKERS",
			env:         map[string]string{"APP_WORKERS": "abc"},
			wantErrPart: "invalid APP_WORKERS",
		},
		{
			name:        "invalid APP_BACKUP_INTERVAL",
			env:         map[string]string{"APP_BACKUP_INTERVAL": "not-a-duration"},
			wantErrPart: "invalid APP_BACKUP_INTERVAL",
		},
		{
			name:        "unknown flag",
			args:        []string{"-unknown-flag"},
			wantErrPart: "parse flags",
		},
		{
			name:        "empty port via flag",
			args:        []string{"-port", ""},
			wantErrPart: "port must not be empty",
		},
		{
			name:        "empty data-dir via flag",
			args:        []string{"-data-dir", ""},
			wantErrPart: "data-dir must not be empty",
		},
		{
			name:        "zero workers",
			env:         map[string]string{"APP_WORKERS": "0"},
			wantErrPart: "workers must be greater than zero",
		},
		{
			name:        "non-positive backup-interval",
			env:         map[string]string{"APP_BACKUP_INTERVAL": "-5s"},
			wantErrPart: "backup-interval must be greater than zero",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.env {
				t.Setenv(k, v)
			}

			_, err := Load(tc.args)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErrPart)
			}
			if !strings.Contains(err.Error(), tc.wantErrPart) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.wantErrPart)
			}
		})
	}
}
