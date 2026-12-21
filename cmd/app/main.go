// Command traffic-service запускает единый сервис телеметрии, детекции аномалий ИБ и биллинга.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"traffic-service/internal/config"
	"traffic-service/internal/pipeline"
	"traffic-service/internal/security"
	"traffic-service/internal/service"
	"traffic-service/internal/storage/postgres"
	"traffic-service/internal/transport/api"
	"traffic-service/internal/transport/web"
)

const (
	httpReadHeaderTimeout = 5 * time.Second
	httpIdleTimeout       = 60 * time.Second
	startupTimeout        = 10 * time.Second
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	if err := run(logger, os.Args[1:]); err != nil {
		logger.Error("application stopped with error", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(logger *slog.Logger, args []string) error {
	// 1. Загрузка и валидация конфигурации (Fail Fast).
	cfg, err := config.Load(args)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	rootCtx, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stopSignals()

	// 2. Подключение к PostgreSQL 18.7 с немедленным Ping.
	pool, err := postgres.NewPool(rootCtx, cfg.DatabaseURL())
	if err != nil {
		return fmt.Errorf("connect postgres: %w", err)
	}
	defer pool.Close()

	// 3. Инициализация репозиториев (pgx/v5).
	tariffRepo := postgres.NewTariffRepository(pool)
	consumerRepo := postgres.NewConsumerRepository(pool)
	userRepo := postgres.NewUserRepository(pool)
	eventRepo := postgres.NewTrafficEventRepository(pool)
	anomalyRepo := postgres.NewAnomalyRepository(pool)
	billingRepo := postgres.NewBillingRepository(pool)

	// 4. Безопасность и начальное сидирование администратора.
	sessions := security.NewSessionManager(cfg.SessionTTL, false)
	authSvc := service.NewAuthService(userRepo, sessions)

	initCtx, cancelInit := context.WithTimeout(rootCtx, startupTimeout)
	defer cancelInit()
	if err := authSvc.EnsureDefaultAdmin(initCtx, cfg.DefaultAdminUser, cfg.DefaultAdminPass); err != nil {
		return fmt.Errorf("ensure default admin: %w", err)
	}

	// 5. Конвейер приёма данных, детектор аномалий и SSE-брокер.
	sseBroker := pipeline.NewSSEBroker()
	detector := pipeline.NewAnomalyDetector(
		pipeline.DetectorConfig{},
		consumerRepo,
		tariffRepo,
		anomalyRepo,
		sseBroker,
		logger,
	)
	ingestPipe := pipeline.NewIngestPipeline(
		pipeline.Config{
			BufferSize:    cfg.IngestBufferSize,
			BatchSize:     cfg.BatchSize,
			FlushInterval: cfg.BatchFlushInterval,
		},
		eventRepo,
		detector,
		logger,
	)
	ingestPipe.Start(rootCtx)

	// 6. Прикладные сервисы.
	consumerSvc := service.NewConsumerService(consumerRepo, tariffRepo)
	billingSvc := service.NewBillingService(billingRepo)
	anomalySvc := service.NewAnomalyService(anomalyRepo)
	importSvc := service.NewImportService(ingestPipe, eventRepo, cfg.MaxImportFileBytes, logger)

	// 7. Транспортный слой: машинный Ingest API + веб-панель с SSE.
	apiRouter := api.NewRouter(
		api.RouterConfig{
			APIKey:       cfg.IngestAPIKey,
			MaxBodyBytes: cfg.MaxIngestBodyBytes,
		},
		ingestPipe,
		eventRepo,
		logger,
	)

	webSrv, err := web.NewServer(web.Deps{
		Auth:           authSvc,
		Sessions:       sessions,
		Consumers:      consumerSvc,
		Billing:        billingSvc,
		Anomalies:      anomalySvc,
		Import:         importSvc,
		SSE:            sseBroker,
		MaxImportBytes: cfg.MaxImportFileBytes,
		Logger:         logger,
	})
	if err != nil {
		ingestPipe.Close()
		sseBroker.Close()
		return fmt.Errorf("init web server: %w", err)
	}

	rootMux := http.NewServeMux()
	rootMux.Handle("POST /api/v1/ingest", apiRouter)
	rootMux.Handle("/", webSrv.Handler())

	httpServer := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.HTTPPort),
		Handler:           rootMux,
		ReadHeaderTimeout: httpReadHeaderTimeout,
		IdleTimeout:       httpIdleTimeout,
	}

	addr := fmt.Sprintf("127.0.0.1:%d", cfg.HTTPPort)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		ingestPipe.Close()
		sseBroker.Close()
		return fmt.Errorf("listen %s: %w", addr, err)
	}

	serverURL := "http://" + addr

	serverErrCh := make(chan error, 1)
	go func() {
		logger.Info("traffic-service started",
			slog.String("url", serverURL),
			slog.String("postgres_host", cfg.PostgresHost),
			slog.Int("postgres_port", cfg.PostgresPort),
		)
		if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrCh <- err
		}
		close(serverErrCh)
	}()

	if err := openBrowser(serverURL); err != nil {
		logger.Warn("could not open browser automatically", slog.String("url", serverURL), slog.Any("error", err))
	}

	select {
	case err := <-serverErrCh:
		if err != nil {
			ingestPipe.Close()
			sseBroker.Close()
			return fmt.Errorf("http server failed: %w", err)
		}
	case <-rootCtx.Done():
		logger.Info("shutdown signal received, starting graceful shutdown")
	}

	// Graceful Shutdown:
	// 1. Останавливаем приём новых HTTP-запросов и ждём завершения активных хендлеров.
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancelShutdown()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Error("http server shutdown error", slog.Any("error", err))
	}

	// 2–3. Закрываем ingestCh и ждём, пока BatchWriter и AnomalyDetector дообработают буфер.
	ingestPipe.Close()

	// 4. Закрываем SSE Broker (корректно завершаем открытые потоки клиентов).
	sseBroker.Close()

	// 5. pool.Close() выполнится через defer при выходе из run.
	logger.Info("graceful shutdown completed cleanly")
	return nil
}

func openBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		cmd = exec.Command("xdg-open", url) //nolint:gosec
	case "darwin":
		cmd = exec.Command("open", url) //nolint:gosec
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url) //nolint:gosec
	default:
		return fmt.Errorf("unsupported platform: %s", runtime.GOOS)
	}
	return cmd.Start()
}