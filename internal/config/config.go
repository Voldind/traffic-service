// Package config отвечает за загрузку и валидацию параметров приложения.
package config

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"time"
)

const (
	defaultPort           = "8080"
	defaultDataDir        = "data"
	defaultWorkers        = 4
	defaultBackupInterval = 10 * time.Minute
)

// Config хранит основные настройки запуска приложения.
type Config struct {
	Port           string
	DataDir        string
	Workers        int
	BackupInterval time.Duration
}

// Load считывает конфигурацию из переменных окружения и аргументов командной строки.
// Флаги имеют более высокий приоритет, чем переменные окружения.
func Load(args []string) (Config, error) {
	cfg := Config{
		Port:           getEnvString("APP_PORT", defaultPort),
		DataDir:        getEnvString("APP_DATA_DIR", defaultDataDir),
		Workers:        defaultWorkers,
		BackupInterval: defaultBackupInterval,
	}

	if v, ok := os.LookupEnv("APP_WORKERS"); ok && v != "" {
		workers, err := strconv.Atoi(v)
		if err != nil {
			return Config{}, fmt.Errorf("invalid APP_WORKERS: %w", err)
		}
		cfg.Workers = workers
	}

	if v, ok := os.LookupEnv("APP_BACKUP_INTERVAL"); ok && v != "" {
		interval, err := time.ParseDuration(v)
		if err != nil {
			return Config{}, fmt.Errorf("invalid APP_BACKUP_INTERVAL: %w", err)
		}
		cfg.BackupInterval = interval
	}

	fs := flag.NewFlagSet("traffic-coursework", flag.ContinueOnError)
	fs.StringVar(&cfg.Port, "port", cfg.Port, "HTTP server port")
	fs.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "path to binary data directory")
	fs.IntVar(&cfg.Workers, "workers", cfg.Workers, "number of background workers")
	fs.DurationVar(&cfg.BackupInterval, "backup-interval", cfg.BackupInterval, "backup interval (e.g. 5m, 1h)")

	if err := fs.Parse(args); err != nil {
		return Config{}, fmt.Errorf("parse flags: %w", err)
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

// Validate проверяет корректность значений конфигурации.
func (c Config) Validate() error {
	if c.Port == "" {
		return errors.New("port must not be empty")
	}
	if c.DataDir == "" {
		return errors.New("data-dir must not be empty")
	}
	if c.Workers <= 0 {
		return errors.New("workers must be greater than zero")
	}
	if c.BackupInterval <= 0 {
		return errors.New("backup-interval must be greater than zero")
	}
	return nil
}

func getEnvString(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
