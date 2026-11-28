package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"

	"traffic-coursework/internal/config"
	"traffic-coursework/internal/domain"
	"traffic-coursework/internal/security"
	"traffic-coursework/internal/service"
	"traffic-coursework/internal/storage/binary"
	"traffic-coursework/internal/transport/web"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	cfg, err := config.Load(os.Args[1:])
	if err != nil {
		logger.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	// 1. Исходящие адаптеры: бинарные репозитории и компоненты ИБ.
	trafficRepo := binary.NewRepo[domain.TrafficRecord](filepath.Join(cfg.DataDir, "traffic.bin"))
	reportRepo := binary.NewRepo[domain.IndividualReportRecord](filepath.Join(cfg.DataDir, "individuals_report.bin"))
	userRepo := binary.NewRepo[domain.User](filepath.Join(cfg.DataDir, "users.bin"))

	hasher := security.NewBcryptHasher(bcrypt.DefaultCost)
	sessions := security.NewSessionManager(24 * time.Hour)

	// 2. Слой бизнес-логики (DI через интерфейсы-порты).
	authSvc := service.NewAuthService(userRepo, hasher, sessions)
	if adminErr := authSvc.EnsureDefaultAdmin("admin", "admin123"); adminErr != nil {
		logger.Error("failed to ensure default admin", "error", adminErr)
		os.Exit(1)
	}

	trafficSvc := service.NewTrafficService(trafficRepo)
	analyticsSvc := service.NewAnalyticsService(trafficRepo, reportRepo, cfg.Workers)

	// 3. Входящий HTTP-адаптер (Web UI).
	webServer, err := web.NewServer(authSvc, trafficSvc, analyticsSvc, logger)
	if err != nil {
		logger.Error("failed to initialize web server", "error", err)
		os.Exit(1)
	}

	httpServer := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      webServer.Handler(),
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// 4. Контекст жизненного цикла приложения и фоновый бэкап.
	appCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	backupDir := filepath.Join(cfg.DataDir, "backups")
	backupDone := binary.StartBackupWorker(appCtx, cfg.DataDir, backupDir, cfg.BackupInterval, logger)

	serverErrCh := make(chan error, 1)
	go func() {
		logger.Info("HTTP server started", "url", "http://localhost:"+cfg.Port)
		if serveErr := httpServer.ListenAndServe(); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			serverErrCh <- serveErr
		}
		close(serverErrCh)
	}()

	// 5. Ожидание сигнала завершения или критической ошибки сервера.
	select {
	case <-appCtx.Done():
		logger.Info("shutdown signal received, stopping services...")
	case serveErr := <-serverErrCh:
		if serveErr != nil {
			logger.Error("http server error", "error", serveErr)
			os.Exit(1)
		}
	}

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful HTTP shutdown failed", "error", err)
	} else {
		logger.Info("HTTP server stopped cleanly")
	}

	// Ожидание завершения горутины бэкапа.
	<-backupDone
	logger.Info("application stopped cleanly")
}
