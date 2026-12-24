package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"traffic-service/internal/domain"
	"traffic-service/internal/pipeline"
	"traffic-service/internal/security"
)

const (
	defaultMaxImportFileBytes int64 = 10 << 20 // 10 MiB
	defaultMaxJSONLLineBytes        = 1 << 20  // 1 MiB на одну строку JSONL
	defaultEnqueueRetries           = 25
	defaultEnqueueRetryDelay        = 10 * time.Millisecond
)

var errImportFileTooLarge = errors.New("import file exceeds maximum allowed size")

// EventEnqueuer помещает валидное событие трафика в конвейер обработки.
type EventEnqueuer interface {
	Enqueue(event domain.TrafficEvent) error
}

// RejectedStore сохраняет некорректные строки импорта в Dead Letter Queue (rejected_events).
type RejectedStore interface {
	InsertRejected(ctx context.Context, rawPayload, errorReason string) (int64, error)
}

// ImportReport содержит статистику завершённого импорта файла.
type ImportReport struct {
	Total    int
	Accepted int
	Rejected int
}

// ImportService выполняет потоковый разбор CSV и JSONL и подаёт события в IngestPipeline.
type ImportService struct {
	enqueuer     EventEnqueuer
	dlq          RejectedStore
	maxFileBytes int64
	retryDelay   time.Duration
	maxRetries   int
	logger       *slog.Logger
}

// NewImportService создаёт сервис массового импорта логов трафика.
func NewImportService(enqueuer EventEnqueuer, dlq RejectedStore, maxFileBytes int64, logger *slog.Logger) *ImportService {
	if maxFileBytes <= 0 {
		maxFileBytes = defaultMaxImportFileBytes
	}
	if logger == nil {
		logger = slog.Default()
	}

	return &ImportService{
		enqueuer:     enqueuer,
		dlq:          dlq,
		maxFileBytes: maxFileBytes,
		retryDelay:   defaultEnqueueRetryDelay,
		maxRetries:   defaultEnqueueRetries,
		logger:       logger,
	}
}

type jsonlEventDTO struct {
	EventID    string `json:"event_id"`
	ConsumerID string `json:"consumer_id"`
	EventTime  string `json:"event_time"`
	BytesIn    int64  `json:"bytes_in"`
	BytesOut   int64  `json:"bytes_out"`
	SourceNode string `json:"source_node"`
}

// ImportJSONL читает поток JSON Lines (по одному JSON-объекту на строку) и отправляет события в конвейер.
// Доступно только пользователям с ролью admin.
func (s *ImportService) ImportJSONL(ctx context.Context, actor security.Session, r io.Reader) (ImportReport, error) {
	if err := checkAdminActor(actor); err != nil {
		return ImportReport{}, err
	}

	limited := &sizeLimitedReader{r: r, limit: s.maxFileBytes}
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, 0, 64*1024), defaultMaxJSONLLineBytes)

	var report ImportReport
	lineNum := 0

	for scanner.Scan() {
		lineNum++
		if err := ctx.Err(); err != nil {
			return report, fmt.Errorf("import jsonl canceled: %w", err)
		}

		raw := bytes.TrimSpace(scanner.Bytes())
		if len(raw) == 0 {
			continue
		}

		report.Total++
		ev, err := parseJSONLLine(raw)
		if err != nil {
			report.Rejected++
			s.recordRejected(ctx, string(raw), fmt.Sprintf("jsonl line %d: %v", lineNum, err))
			continue
		}

		if err := s.enqueueWithRetry(ctx, ev); err != nil {
			return report, fmt.Errorf("enqueue jsonl line %d: %w", lineNum, err)
		}
		report.Accepted++
	}

	if err := scanner.Err(); err != nil {
		if errors.Is(err, errImportFileTooLarge) {
			return report, fmt.Errorf("%w: %w", errImportFileTooLarge, domain.ErrInvalidInput)
		}
		return report, fmt.Errorf("read jsonl stream: %w", err)
	}

	return report, nil
}

// ImportCSV читает CSV-поток с заголовком (event_id,consumer_id,event_time,bytes_in,bytes_out,source_node)
// и отправляет валидные события в конвейер. Доступно только пользователям с ролью admin.
func (s *ImportService) ImportCSV(ctx context.Context, actor security.Session, r io.Reader) (ImportReport, error) {
	if err := checkAdminActor(actor); err != nil {
		return ImportReport{}, err
	}

	limited := &sizeLimitedReader{r: r, limit: s.maxFileBytes}
	cr := csv.NewReader(limited)
	cr.FieldsPerRecord = -1 // позволяем обработать кривую строку через DLQ вместо падения всего файла

	header, err := cr.Read()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return ImportReport{}, fmt.Errorf("empty csv file: %w", domain.ErrInvalidInput)
		}
		if errors.Is(err, errImportFileTooLarge) {
			return ImportReport{}, fmt.Errorf("%w: %w", errImportFileTooLarge, domain.ErrInvalidInput)
		}
		return ImportReport{}, fmt.Errorf("read csv header: %w", domain.ErrInvalidInput)
	}

	colIdx, err := mapCSVHeader(header)
	if err != nil {
		return ImportReport{}, err
	}

	var report ImportReport
	lineNum := 1 // строка 1 — заголовок

	for {
		if err := ctx.Err(); err != nil {
			return report, fmt.Errorf("import csv canceled: %w", err)
		}

		row, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		lineNum++
		if err != nil {
			if errors.Is(err, errImportFileTooLarge) {
				return report, fmt.Errorf("%w: %w", errImportFileTooLarge, domain.ErrInvalidInput)
			}
			// Ошибка синтаксиса CSV в конкретной строке (например, незакрытая кавычка) -> в DLQ.
			report.Total++
			report.Rejected++
			s.recordRejected(ctx, strings.Join(row, ","), fmt.Sprintf("csv line %d: %v", lineNum, err))
			continue
		}

		if isEmptyCSVRow(row) {
			continue
		}

		report.Total++
		ev, parseErr := parseCSVRow(row, colIdx)
		if parseErr != nil {
			report.Rejected++
			s.recordRejected(ctx, strings.Join(row, ","), fmt.Sprintf("csv line %d: %v", lineNum, parseErr))
			continue
		}

		if err := s.enqueueWithRetry(ctx, ev); err != nil {
			return report, fmt.Errorf("enqueue csv line %d: %w", lineNum, err)
		}
		report.Accepted++
	}

	return report, nil
}

func checkAdminActor(actor security.Session) error {
	if !actor.Role.Valid() {
		return domain.ErrUnauthorized
	}
	if actor.Role != domain.RoleAdmin {
		return domain.ErrForbidden
	}
	return nil
}

func parseJSONLLine(raw []byte) (domain.TrafficEvent, error) {
	var dto jsonlEventDTO
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&dto); err != nil {
		return domain.TrafficEvent{}, fmt.Errorf("decode json: %w", domain.ErrInvalidInput)
	}

	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return domain.TrafficEvent{}, fmt.Errorf("unexpected trailing json tokens: %w", domain.ErrInvalidInput)
	}

	return buildTrafficEvent(dto.EventID, dto.ConsumerID, dto.EventTime, dto.BytesIn, dto.BytesOut, dto.SourceNode)
}

func mapCSVHeader(header []string) (map[string]int, error) {
	required := []string{"event_id", "consumer_id", "event_time", "bytes_in", "bytes_out", "source_node"}
	idx := make(map[string]int, len(header))

	for i, col := range header {
		// Убираем возможный UTF-8 BOM у первой колонки.
		name := strings.TrimPrefix(col, "\ufeff")
		name = strings.ToLower(strings.TrimSpace(name))
		if name != "" {
			idx[name] = i
		}
	}

	for _, req := range required {
		if _, ok := idx[req]; !ok {
			return nil, fmt.Errorf("missing required csv column %q: %w", req, domain.ErrInvalidInput)
		}
	}
	return idx, nil
}

func parseCSVRow(row []string, colIdx map[string]int) (domain.TrafficEvent, error) {
	get := func(name string) (string, bool) {
		i := colIdx[name]
		if i < 0 || i >= len(row) {
			return "", false
		}
		return strings.TrimSpace(row[i]), true
	}

	rawEventID, ok1 := get("event_id")
	rawConsumerID, ok2 := get("consumer_id")
	rawEventTime, ok3 := get("event_time")
	rawBytesIn, ok4 := get("bytes_in")
	rawBytesOut, ok5 := get("bytes_out")
	rawSourceNode, ok6 := get("source_node")
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 {
		return domain.TrafficEvent{}, fmt.Errorf("incomplete csv row: %w", domain.ErrInvalidInput)
	}

	bytesIn, err := strconv.ParseInt(rawBytesIn, 10, 64)
	if err != nil {
		return domain.TrafficEvent{}, domain.ValidationError{Field: "bytes_in", Message: "must be integer"}
	}
	bytesOut, err := strconv.ParseInt(rawBytesOut, 10, 64)
	if err != nil {
		return domain.TrafficEvent{}, domain.ValidationError{Field: "bytes_out", Message: "must be integer"}
	}

	return buildTrafficEvent(rawEventID, rawConsumerID, rawEventTime, bytesIn, bytesOut, rawSourceNode)
}

func buildTrafficEvent(rawEventID, rawConsumerID, rawEventTime string, bytesIn, bytesOut int64, sourceNode string) (domain.TrafficEvent, error) {
	eventID, err := uuid.Parse(strings.TrimSpace(rawEventID))
	if err != nil {
		return domain.TrafficEvent{}, domain.ValidationError{Field: "event_id", Message: "invalid UUID"}
	}

	consumerID, err := uuid.Parse(strings.TrimSpace(rawConsumerID))
	if err != nil {
		return domain.TrafficEvent{}, domain.ValidationError{Field: "consumer_id", Message: "invalid UUID"}
	}

	eventTime, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(rawEventTime))
	if err != nil {
		return domain.TrafficEvent{}, domain.ValidationError{Field: "event_time", Message: "must be RFC3339 timestamp"}
	}

	ev := domain.TrafficEvent{
		EventID:    eventID,
		ConsumerID: consumerID,
		EventTime:  eventTime.UTC(),
		BytesIn:    bytesIn,
		BytesOut:   bytesOut,
		SourceNode: strings.TrimSpace(sourceNode),
	}
	if err := ev.Validate(); err != nil {
		return domain.TrafficEvent{}, err
	}
	return ev, nil
}

func (s *ImportService) enqueueWithRetry(ctx context.Context, ev domain.TrafficEvent) error {
	for attempt := 0; attempt <= s.maxRetries; attempt++ {
		err := s.enqueuer.Enqueue(ev)
		if err == nil {
			return nil
		}
		if !errors.Is(err, pipeline.ErrBufferFull) {
			return err
		}
		if attempt == s.maxRetries {
			return err
		}

		timer := time.NewTimer(s.retryDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return pipeline.ErrBufferFull
}

func (s *ImportService) recordRejected(ctx context.Context, rawPayload, reason string) {
	if s.dlq == nil {
		return
	}
	if _, err := s.dlq.InsertRejected(ctx, rawPayload, reason); err != nil {
		s.logger.Error("import: failed to write rejected row to DLQ",
			slog.String("reason", reason),
			slog.Any("error", err),
		)
	}
}

func isEmptyCSVRow(row []string) bool {
	for _, cell := range row {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}

// sizeLimitedReader оборачивает io.Reader и возвращает errImportFileTooLarge
// при превышении заданного лимита байт.
type sizeLimitedReader struct {
	r     io.Reader
	read  int64
	limit int64
}

func (l *sizeLimitedReader) Read(p []byte) (int, error) {
	remaining := l.limit - l.read
	if remaining < 0 {
		return 0, errImportFileTooLarge
	}

	// Читаем не более remaining+1 байт, чтобы точно поймать превышение лимита.
	if int64(len(p)) > remaining+1 {
		p = p[:remaining+1]
	}

	n, err := l.r.Read(p)
	l.read += int64(n)
	if l.read > l.limit {
		return n, errImportFileTooLarge
	}
	return n, err
}
