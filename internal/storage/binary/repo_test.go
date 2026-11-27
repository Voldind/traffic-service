package binary

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"traffic-coursework/internal/domain"
)

func makeTestTrafficRecord(t *testing.T, id, name string) domain.TrafficRecord {
	t.Helper()
	monthly := [domain.MonthsInYear]float64{10, 20, 30, 40, 50, 60, 70, 80, 90, 100, 110, 120}
	rec, err := domain.NewTrafficRecord(id, domain.ConsumerIndividual, name, "ул. Ленина, 1", 2025, monthly)
	if err != nil {
		t.Fatalf("NewTrafficRecord failed: %v", err)
	}
	return rec
}

func TestRepoTrafficCRUDAndPersistence(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "traffic.bin")
	repo := NewRepo[domain.TrafficRecord](filePath)

	if err := repo.InitEmpty(); err != nil {
		t.Fatalf("InitEmpty() error = %v", err)
	}

	rec1 := makeTestTrafficRecord(t, "id-1", "Иванов И.И.")
	rec2 := makeTestTrafficRecord(t, "id-2", "Петров П.П.")

	if err := repo.Create(rec1); err != nil {
		t.Fatalf("Create(rec1) error = %v", err)
	}
	if err := repo.Create(rec2); err != nil {
		t.Fatalf("Create(rec2) error = %v", err)
	}
	if err := repo.Create(rec1); !errors.Is(err, domain.ErrDuplicateName) {
		t.Fatalf("duplicate Create() error = %v, want ErrDuplicateName", err)
	}

	got, err := repo.GetByID("id-1")
	if err != nil {
		t.Fatalf("GetByID(id-1) error = %v", err)
	}
	if got.Name != rec1.Name {
		t.Errorf("GetByID().Name = %q, want %q", got.Name, rec1.Name)
	}

	rec1.Address = "пр. Карла Маркса, 20"
	if updErr := repo.Update(rec1); updErr != nil {
		t.Fatalf("Update(rec1) error = %v", updErr)
	}

	if delErr := repo.Delete("id-2"); delErr != nil {
		t.Fatalf("Delete(id-2) error = %v", delErr)
	}
	if delErr := repo.Delete("missing"); !errors.Is(delErr, domain.ErrNotFound) {
		t.Fatalf("Delete(missing) error = %v, want ErrNotFound", delErr)
	}

	// Пересоздаём экземпляр репозитория для проверки персистентности на диске.
	reopened := NewRepo[domain.TrafficRecord](filePath)
	all, err := reopened.GetAll()
	if err != nil {
		t.Fatalf("reopened.GetAll() error = %v", err)
	}
	if len(all) != 1 || all[0].Address != "пр. Карла Маркса, 20" {
		t.Fatalf("unexpected records after reopen: %+v", all)
	}
}

func TestRepoIndividualReportCRUD(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "individuals_report.bin")
	repo := NewRepo[domain.IndividualReportRecord](filePath)

	rec := makeTestTrafficRecord(t, "t-1", "Сидоров С.С.")
	rep := domain.NewIndividualReportRecord("rep-1", rec)

	if err := repo.ReplaceAll([]domain.IndividualReportRecord{rep}); err != nil {
		t.Fatalf("ReplaceAll() error = %v", err)
	}

	all, err := repo.GetAll()
	if err != nil {
		t.Fatalf("GetAll() error = %v", err)
	}
	if len(all) != 1 || all[0].FullName != "Сидоров С.С." || all[0].PeakMonth != time.December {
		t.Fatalf("unexpected report records: %+v", all)
	}
}

func TestRepoIntegrityCheckSHA256(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "traffic.bin")
	repo := NewRepo[domain.TrafficRecord](filePath)

	if err := repo.Create(makeTestTrafficRecord(t, "id-1", "Иванов И.И.")); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	raw, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}

	// Портим 1 байт в теле бинарного файла.
	raw[len(raw)-1] ^= 0xFF
	if writeErr := os.WriteFile(filePath, raw, 0o600); writeErr != nil {
		t.Fatalf("WriteFile() error = %v", writeErr)
	}

	if _, getErr := repo.GetAll(); !errors.Is(getErr, domain.ErrCorruptedFile) {
		t.Fatalf("GetAll() after corruption error = %v, want domain.ErrCorruptedFile", getErr)
	}
}

func TestRepoConcurrentAccess(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "concurrent.bin")
	repo := NewRepo[domain.TrafficRecord](filePath)

	if err := repo.InitEmpty(); err != nil {
		t.Fatalf("InitEmpty() error = %v", err)
	}

	const writers = 8
	const readers = 8

	var wg sync.WaitGroup
	errCh := make(chan error, writers+readers)

	for w := range writers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			rec := makeTestTrafficRecord(t, fmt.Sprintf("w-%d", id), fmt.Sprintf("User %d", id))
			if err := repo.Create(rec); err != nil {
				errCh <- err
			}
		}(w)
	}

	for range readers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 10 {
				if _, err := repo.GetAll(); err != nil {
					errCh <- err
					return
				}
			}
		}()
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Errorf("concurrent operation failed: %v", err)
	}

	all, err := repo.GetAll()
	if err != nil {
		t.Fatalf("final GetAll() error = %v", err)
	}
	if len(all) != writers {
		t.Errorf("len(all) = %d, want %d", len(all), writers)
	}
}

func TestBackupWorkerLifecycle(t *testing.T) {
	baseDir := t.TempDir()
	srcDir := filepath.Join(baseDir, "data")
	backupDir := filepath.Join(baseDir, "backups")

	repo := NewRepo[domain.TrafficRecord](filepath.Join(srcDir, "traffic.bin"))
	if err := repo.Create(makeTestTrafficRecord(t, "b-1", "Иванов И.И.")); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	done := StartBackupWorker(ctx, srcDir, backupDir, 20*time.Millisecond, logger)

	backupFile := filepath.Join(backupDir, "traffic.bin.bak")
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(backupFile); err == nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	if _, err := os.Stat(backupFile); err != nil {
		cancel()
		<-done
		t.Fatalf("expected backup file %s to be created: %v", backupFile, err)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("backup worker did not stop after context cancellation")
	}
}

func FuzzBinaryFormat(f *testing.F) {
	valid, err := Marshal([]domain.TrafficRecord{})
	if err == nil {
		f.Add(valid)
	}
	f.Add([]byte{})
	f.Add([]byte("TRFC"))
	f.Add(make([]byte, HeaderSize+16))

	f.Fuzz(func(t *testing.T, data []byte) {
		// 1. Проверка устойчивости парсера заголовка на произвольных байтах.
		_, _ = Unmarshal[domain.TrafficRecord](data)

		// 2. Проверка устойчивости gob-декодера с валидным заголовком и SHA-256.
		checksum := sha256.Sum256(data)
		wrapped := make([]byte, HeaderSize+len(data))
		copy(wrapped[0:4], fileMagic[:])
		binary.BigEndian.PutUint16(wrapped[4:6], FormatVersion)
		binary.BigEndian.PutUint64(wrapped[6:14], uint64(len(data)))
		copy(wrapped[14:HeaderSize], checksum[:])
		copy(wrapped[HeaderSize:], data)

		_, _ = Unmarshal[domain.TrafficRecord](wrapped)
	})
}

func TestFormatEdgeCases(t *testing.T) {
	// Marshal(nil) должен корректно сериализоваться как пустой срез.
	raw, err := Marshal[domain.TrafficRecord](nil)
	if err != nil {
		t.Fatalf("Marshal(nil) error = %v", err)
	}
	items, err := Unmarshal[domain.TrafficRecord](raw)
	if err != nil {
		t.Fatalf("Unmarshal(nil-marshaled) error = %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("len(items) = %d, want 0", len(items))
	}

	// Неподдерживаемая версия формата.
	badVersion := append([]byte(nil), raw...)
	binary.BigEndian.PutUint16(badVersion[4:6], FormatVersion+1)
	if _, err := Unmarshal[domain.TrafficRecord](badVersion); !errors.Is(err, domain.ErrCorruptedFile) {
		t.Fatalf("Unmarshal(badVersion) error = %v, want ErrCorruptedFile", err)
	}
}

func TestRepoEdgeCasesAndCorruptedPropagation(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "edge.bin")
	repo := NewRepo[domain.TrafficRecord](filePath)

	if repo.FilePath() != filePath {
		t.Errorf("FilePath() = %q, want %q", repo.FilePath(), filePath)
	}

	// Чтение ещё не созданного файла должно возвращать пустой срез без ошибки.
	all, err := repo.GetAll()
	if err != nil {
		t.Fatalf("GetAll(non-existent) error = %v", err)
	}
	if len(all) != 0 {
		t.Fatalf("len(all) = %d, want 0", len(all))
	}

	// Поиск и обновление несуществующей записи.
	if _, err := repo.GetByID("missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("GetByID(missing) error = %v, want ErrNotFound", err)
	}
	rec := makeTestTrafficRecord(t, "missing", "Неизвестный")
	if err := repo.Update(rec); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Update(missing) error = %v, want ErrNotFound", err)
	}

	// Проверка проброса ErrCorruptedFile во всех операциях при битом файле.
	if err := os.WriteFile(filePath, []byte("corrupted"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	if _, err := repo.GetByID("any"); !errors.Is(err, domain.ErrCorruptedFile) {
		t.Errorf("GetByID(corrupted) error = %v, want ErrCorruptedFile", err)
	}
	if err := repo.Create(rec); !errors.Is(err, domain.ErrCorruptedFile) {
		t.Errorf("Create(corrupted) error = %v, want ErrCorruptedFile", err)
	}
	if err := repo.Update(rec); !errors.Is(err, domain.ErrCorruptedFile) {
		t.Errorf("Update(corrupted) error = %v, want ErrCorruptedFile", err)
	}
	if err := repo.Delete("any"); !errors.Is(err, domain.ErrCorruptedFile) {
		t.Errorf("Delete(corrupted) error = %v, want ErrCorruptedFile", err)
	}
}

func TestBackupEdgeCases(t *testing.T) {
	baseDir := t.TempDir()
	backupDir := filepath.Join(baseDir, "backups")

	// Несуществующий каталог srcDir не должен считаться ошибкой.
	if err := backupBinFiles(filepath.Join(baseDir, "missing"), backupDir); err != nil {
		t.Fatalf("backupBinFiles(missing) error = %v", err)
	}

	// Подкаталоги и файлы не с расширением .bin должны игнорироваться.
	srcDir := filepath.Join(baseDir, "src")
	if err := os.MkdirAll(filepath.Join(srcDir, "subdir"), 0o750); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "readme.txt"), []byte("ignore"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	if err := backupBinFiles(srcDir, backupDir); err != nil {
		t.Fatalf("backupBinFiles(ignore non-bin) error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(backupDir, "readme.txt.bak")); !os.IsNotExist(err) {
		t.Fatalf("expected non-.bin file to be skipped")
	}

	// Проверка fallback-значений (interval <= 0 и logger == nil) и штатной остановки.
	ctx, cancel := context.WithCancel(t.Context())
	done := StartBackupWorker(ctx, srcDir, backupDir, 0, nil)
	cancel()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("backup worker with default params did not stop")
	}
}
