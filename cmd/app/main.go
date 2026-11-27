package main

import (
	"log/slog"
	"os"

	"traffic-coursework/internal/config"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	cfg, err := config.Load(os.Args[1:])
	if err != nil {
		logger.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	logger.Info("application initialized",
		"port", cfg.Port,
		"data_dir", cfg.DataDir,
		"workers", cfg.Workers,
		"backup_interval", cfg.BackupInterval,
	)
}
