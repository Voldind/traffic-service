package binary

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// StartBackupWorker запускает фоновую горутину периодического копирования *.bin файлов
// из srcDir в backupDir. Возвращает канал, который закрывается после полной остановки воркера.
func StartBackupWorker(
	ctx context.Context,
	srcDir string,
	backupDir string,
	interval time.Duration,
	logger *slog.Logger,
) <-chan struct{} {
	done := make(chan struct{})
	if interval <= 0 {
		interval = 10 * time.Minute
	}
	if logger == nil {
		logger = slog.Default()
	}

	go func() {
		defer close(done)

		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				logger.Info("backup worker stopped")
				return
			case <-ticker.C:
				if err := backupBinFiles(srcDir, backupDir); err != nil {
					logger.Error("backup failed", "error", err)
				} else {
					logger.Debug("backup completed", "src", srcDir, "dst", backupDir)
				}
			}
		}
	}()

	return done
}

func backupBinFiles(srcDir, backupDir string) error {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read source dir %s: %w", srcDir, err)
	}

	if mkErr := os.MkdirAll(backupDir, 0o750); mkErr != nil {
		return fmt.Errorf("create backup dir %s: %w", backupDir, mkErr)
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".bin") {
			continue
		}

		srcPath := filepath.Join(srcDir, entry.Name())
		data, readErr := os.ReadFile(srcPath)
		if readErr != nil {
			return fmt.Errorf("read %s: %w", srcPath, readErr)
		}

		dstPath := filepath.Join(backupDir, entry.Name()+".bak")
		if writeErr := os.WriteFile(dstPath, data, 0o600); writeErr != nil {
			return fmt.Errorf("write backup %s: %w", dstPath, writeErr)
		}
	}

	return nil
}
