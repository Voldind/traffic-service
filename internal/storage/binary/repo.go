package binary

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"traffic-coursework/internal/domain"
)

// Repo реализует потокобезопасное обобщённое хранилище записей в одном бинарном файле.
type Repo[T domain.Identifiable] struct {
	mu       sync.RWMutex
	filePath string
}

// NewRepo создаёт новый экземпляр репозитория, привязанный к указанному пути файла.
func NewRepo[T domain.Identifiable](filePath string) *Repo[T] {
	return &Repo[T]{
		filePath: filePath,
	}
}

// FilePath возвращает путь к бинарному файлу репозитория.
func (r *Repo[T]) FilePath() string {
	return r.filePath
}

// InitEmpty создаёт новый (или перезаписывает существующий) пустой бинарный файл (операция №1).
func (r *Repo[T]) InitEmpty() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.writeAtomicLocked([]T{})
}

// GetAll считывает и возвращает все записи из бинарного файла.
// Если файл ещё не создан, возвращается пустой срез без ошибки.
func (r *Repo[T]) GetAll() ([]T, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	return r.readLocked()
}

// GetByID ищет запись по идентификатору. Если запись не найдена, возвращает domain.ErrNotFound.
func (r *Repo[T]) GetByID(id string) (T, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var zero T
	items, err := r.readLocked()
	if err != nil {
		return zero, err
	}

	for _, item := range items {
		if item.GetID() == id {
			return item, nil
		}
	}

	return zero, domain.ErrNotFound
}

// Create добавляет новую запись в файл и атомарно сохраняет его на диск.
func (r *Repo[T]) Create(item T) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	items, err := r.readLocked()
	if err != nil {
		return err
	}

	for _, existing := range items {
		if existing.GetID() == item.GetID() {
			return fmt.Errorf("%w: record with id %q already exists", domain.ErrDuplicateName, item.GetID())
		}
	}

	items = append(items, item)
	return r.writeAtomicLocked(items)
}

// Update обновляет существующую запись по её идентификатору.
func (r *Repo[T]) Update(item T) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	items, err := r.readLocked()
	if err != nil {
		return err
	}

	updated := false
	for i, existing := range items {
		if existing.GetID() == item.GetID() {
			items[i] = item
			updated = true
			break
		}
	}

	if !updated {
		return domain.ErrNotFound
	}

	return r.writeAtomicLocked(items)
}

// Delete удаляет запись по идентификатору и атомарно перезаписывает файл.
func (r *Repo[T]) Delete(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	items, err := r.readLocked()
	if err != nil {
		return err
	}

	idx := -1
	for i, existing := range items {
		if existing.GetID() == id {
			idx = i
			break
		}
	}

	if idx == -1 {
		return domain.ErrNotFound
	}

	items = append(items[:idx], items[idx+1:]...)
	return r.writeAtomicLocked(items)
}

// ReplaceAll полностью заменяет содержимое бинарного файла новым срезом записей.
func (r *Repo[T]) ReplaceAll(items []T) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.writeAtomicLocked(items)
}

func (r *Repo[T]) readLocked() ([]T, error) {
	data, err := os.ReadFile(r.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []T{}, nil
		}
		return nil, fmt.Errorf("read binary file %s: %w", r.filePath, err)
	}

	return Unmarshal[T](data)
}

func (r *Repo[T]) writeAtomicLocked(items []T) error {
	raw, err := Marshal(items)
	if err != nil {
		return err
	}

	dir := filepath.Dir(r.filePath)
	if mkErr := os.MkdirAll(dir, 0o750); mkErr != nil {
		return fmt.Errorf("create data directory %s: %w", dir, mkErr)
	}

	tmpFile, err := os.CreateTemp(dir, filepath.Base(r.filePath)+".*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmpFile.Name()

	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, writeErr := tmpFile.Write(raw); writeErr != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write temp file: %w", writeErr)
	}

	if syncErr := tmpFile.Sync(); syncErr != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("sync temp file: %w", syncErr)
	}

	if closeErr := tmpFile.Close(); closeErr != nil {
		return fmt.Errorf("close temp file: %w", closeErr)
	}

	if renameErr := os.Rename(tmpPath, r.filePath); renameErr != nil {
		return fmt.Errorf("atomic rename %s -> %s: %w", tmpPath, r.filePath, renameErr)
	}

	cleanup = false
	return nil
}
