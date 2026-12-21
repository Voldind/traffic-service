// Package config загружает и валидирует конфигурацию traffic-service.
//
// Приоритет источников: CLI-флаги -> переменные окружения (ENV) -> дефолтные
// значения в коде. Параметры окружения и секреты (POSTGRES_*, INGEST_API_KEY,
// DEFAULT_ADMIN_*) не имеют дефолтов в коде и отсутствие любого обязательного
// поля или ошибка парсинга возвращают ошибку из Load.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Дефолты разрешены строго для технического тюнинга сервиса.
const (
	defaultHTTPPort           = 8080
	defaultIngestBufferSize   = 1024
	defaultBatchSize          = 100
	defaultBatchFlushInterval = time.Second
	defaultMaxIngestBodyBytes = 1 << 20  // 1 MiB
	defaultMaxImportFileBytes = 10 << 20 // 10 MiB
	defaultSessionTTL         = 24 * time.Hour
	defaultShutdownTimeout    = 10 * time.Second
)

// Config содержит все настройки сервиса.
type Config struct {
	// Обязательные параметры окружения и секреты (без дефолтов).
	PostgresHost     string
	PostgresPort     int
	PostgresUser     string
	PostgresPassword string
	PostgresDB       string
	PostgresSSLMode  string

	IngestAPIKey     string
	DefaultAdminUser string
	DefaultAdminPass string

	// Технический тюнинг сервиса.
	HTTPPort           int
	IngestBufferSize   int
	BatchSize          int
	BatchFlushInterval time.Duration
	MaxIngestBodyBytes int64
	MaxImportFileBytes int64
	SessionTTL         time.Duration
	ShutdownTimeout    time.Duration
}

// Load загружает конфигурацию с приоритетом: CLI-флаги -> ENV -> дефолты тюнинга.
// При отсутствии обязательной переменной или ошибке парсинга сразу возвращает ошибку (Fail Fast).
func Load(args []string) (Config, error) {
	cfg := Config{
		HTTPPort:           defaultHTTPPort,
		IngestBufferSize:   defaultIngestBufferSize,
		BatchSize:          defaultBatchSize,
		BatchFlushInterval: defaultBatchFlushInterval,
		MaxIngestBodyBytes: defaultMaxIngestBodyBytes,
		MaxImportFileBytes: defaultMaxImportFileBytes,
		SessionTTL:         defaultSessionTTL,
		ShutdownTimeout:    defaultShutdownTimeout,
	}

	if err := loadFromEnv(&cfg); err != nil {
		return Config{}, err
	}

	if err := applyFlags(&cfg, args); err != nil {
		return Config{}, err
	}

	if err := cfg.validate(); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

// DatabaseURL собирает строку подключения PostgreSQL через net/url.
func (c Config) DatabaseURL() string {
	u := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(c.PostgresUser, c.PostgresPassword),
		Host:   net.JoinHostPort(c.PostgresHost, strconv.Itoa(c.PostgresPort)),
		Path:   c.PostgresDB,
	}
	q := u.Query()
	q.Set("sslmode", c.PostgresSSLMode)
	u.RawQuery = q.Encode()
	return u.String()
}

func loadFromEnv(cfg *Config) error {
	// Обязательные строковые параметры (проверим на пустоту после CLI-флагов).
	if v, ok := os.LookupEnv("POSTGRES_HOST"); ok {
		cfg.PostgresHost = strings.TrimSpace(v)
	}
	if v, ok := os.LookupEnv("POSTGRES_USER"); ok {
		cfg.PostgresUser = strings.TrimSpace(v)
	}
	if v, ok := os.LookupEnv("POSTGRES_PASSWORD"); ok {
		cfg.PostgresPassword = v
	}
	if v, ok := os.LookupEnv("POSTGRES_DB"); ok {
		cfg.PostgresDB = strings.TrimSpace(v)
	}
	if v, ok := os.LookupEnv("POSTGRES_SSLMODE"); ok {
		cfg.PostgresSSLMode = strings.TrimSpace(v)
	}
	if v, ok := os.LookupEnv("INGEST_API_KEY"); ok {
		cfg.IngestAPIKey = v
	}
	if v, ok := os.LookupEnv("DEFAULT_ADMIN_USER"); ok {
		cfg.DefaultAdminUser = strings.TrimSpace(v)
	}
	if v, ok := os.LookupEnv("DEFAULT_ADMIN_PASS"); ok {
		cfg.DefaultAdminPass = v
	}

	// Числовые и временные параметры: любая опечатка -> немедленная ошибка.
	var err error
	if err = parseEnvInt("POSTGRES_PORT", &cfg.PostgresPort); err != nil {
		return err
	}
	if err = parseEnvInt("HTTP_PORT", &cfg.HTTPPort); err != nil {
		return err
	}
	if err = parseEnvInt("INGEST_BUFFER_SIZE", &cfg.IngestBufferSize); err != nil {
		return err
	}
	if err = parseEnvInt("BATCH_SIZE", &cfg.BatchSize); err != nil {
		return err
	}
	if err = parseEnvInt64("MAX_INGEST_BODY_BYTES", &cfg.MaxIngestBodyBytes); err != nil {
		return err
	}
	if err = parseEnvInt64("MAX_IMPORT_FILE_BYTES", &cfg.MaxImportFileBytes); err != nil {
		return err
	}
	if err = parseEnvDuration("BATCH_FLUSH_INTERVAL", &cfg.BatchFlushInterval); err != nil {
		return err
	}
	if err = parseEnvDuration("SESSION_TTL", &cfg.SessionTTL); err != nil {
		return err
	}
	if err = parseEnvDuration("SHUTDOWN_TIMEOUT", &cfg.ShutdownTimeout); err != nil {
		return err
	}

	return nil
}

func applyFlags(cfg *Config, args []string) error {
	fs := flag.NewFlagSet("traffic-service", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	httpPort := fs.Int("port", cfg.HTTPPort, "HTTP server port")
	dbHost := fs.String("db-host", cfg.PostgresHost, "PostgreSQL host")
	dbPort := fs.Int("db-port", cfg.PostgresPort, "PostgreSQL port")
	dbUser := fs.String("db-user", cfg.PostgresUser, "PostgreSQL user")
	dbPass := fs.String("db-password", cfg.PostgresPassword, "PostgreSQL password")
	dbName := fs.String("db-name", cfg.PostgresDB, "PostgreSQL database name")

	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse CLI flags: %w", err)
	}

	// Перезаписываем только те поля, которые были явно переданы через CLI.
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "port":
			cfg.HTTPPort = *httpPort
		case "db-host":
			cfg.PostgresHost = strings.TrimSpace(*dbHost)
		case "db-port":
			cfg.PostgresPort = *dbPort
		case "db-user":
			cfg.PostgresUser = strings.TrimSpace(*dbUser)
		case "db-password":
			cfg.PostgresPassword = *dbPass
		case "db-name":
			cfg.PostgresDB = strings.TrimSpace(*dbName)
		}
	})

	return nil
}

func (c Config) validate() error {
	var errs []error

	if c.PostgresHost == "" {
		errs = append(errs, errors.New("POSTGRES_HOST is required"))
	}
	if c.PostgresPort < 1 || c.PostgresPort > 65535 {
		errs = append(errs, fmt.Errorf("POSTGRES_PORT must be in range 1..65535, got %d", c.PostgresPort))
	}
	if c.PostgresUser == "" {
		errs = append(errs, errors.New("POSTGRES_USER is required"))
	}
	if c.PostgresPassword == "" {
		errs = append(errs, errors.New("POSTGRES_PASSWORD is required"))
	}
	if c.PostgresDB == "" {
		errs = append(errs, errors.New("POSTGRES_DB is required"))
	}
	switch c.PostgresSSLMode {
	case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
	case "":
		errs = append(errs, errors.New("POSTGRES_SSLMODE is required"))
	default:
		errs = append(errs, fmt.Errorf("unsupported POSTGRES_SSLMODE %q", c.PostgresSSLMode))
	}

	if c.IngestAPIKey == "" {
		errs = append(errs, errors.New("INGEST_API_KEY is required"))
	}
	if c.DefaultAdminUser == "" {
		errs = append(errs, errors.New("DEFAULT_ADMIN_USER is required"))
	}
	if c.DefaultAdminPass == "" {
		errs = append(errs, errors.New("DEFAULT_ADMIN_PASS is required"))
	}

	if c.HTTPPort < 1 || c.HTTPPort > 65535 {
		errs = append(errs, fmt.Errorf("HTTP_PORT must be in range 1..65535, got %d", c.HTTPPort))
	}
	if c.IngestBufferSize <= 0 {
		errs = append(errs, fmt.Errorf("INGEST_BUFFER_SIZE must be > 0, got %d", c.IngestBufferSize))
	}
	if c.BatchSize <= 0 {
		errs = append(errs, fmt.Errorf("BATCH_SIZE must be > 0, got %d", c.BatchSize))
	}
	if c.BatchFlushInterval <= 0 {
		errs = append(errs, fmt.Errorf("BATCH_FLUSH_INTERVAL must be > 0, got %s", c.BatchFlushInterval))
	}
	if c.MaxIngestBodyBytes <= 0 {
		errs = append(errs, fmt.Errorf("MAX_INGEST_BODY_BYTES must be > 0, got %d", c.MaxIngestBodyBytes))
	}
	if c.MaxImportFileBytes <= 0 {
		errs = append(errs, fmt.Errorf("MAX_IMPORT_FILE_BYTES must be > 0, got %d", c.MaxImportFileBytes))
	}
	if c.SessionTTL <= 0 {
		errs = append(errs, fmt.Errorf("SESSION_TTL must be > 0, got %s", c.SessionTTL))
	}
	if c.ShutdownTimeout <= 0 {
		errs = append(errs, fmt.Errorf("SHUTDOWN_TIMEOUT must be > 0, got %s", c.ShutdownTimeout))
	}

	return errors.Join(errs...)
}

func parseEnvInt(key string, dst *int) error {
	raw, ok := os.LookupEnv(key)
	if !ok {
		return nil
	}
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("invalid integer for %s=%q: %w", key, raw, err)
	}
	*dst = v
	return nil
}

func parseEnvInt64(key string, dst *int64) error {
	raw, ok := os.LookupEnv(key)
	if !ok {
		return nil
	}
	v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return fmt.Errorf("invalid int64 for %s=%q: %w", key, raw, err)
	}
	*dst = v
	return nil
}

func parseEnvDuration(key string, dst *time.Duration) error {
	raw, ok := os.LookupEnv(key)
	if !ok {
		return nil
	}
	v, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("invalid duration for %s=%q: %w", key, raw, err)
	}
	*dst = v
	return nil
}
