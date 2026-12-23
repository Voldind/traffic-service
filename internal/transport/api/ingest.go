package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"traffic-service/internal/domain"
	"traffic-service/internal/pipeline"
	"traffic-service/internal/security"
)

const defaultMaxIngestBodyBytes int64 = 1 << 20 // 1 MiB

// EventEnqueuer помещает валидное событие трафика в потоковый конвейер.
type EventEnqueuer interface {
	Enqueue(event domain.TrafficEvent) error
}

// RejectedStore сохраняет отклонённые/битые пакеты в Dead Letter Queue (rejected_events).
type RejectedStore interface {
	InsertRejected(ctx context.Context, rawPayload, errorReason string) (int64, error)
}

// IngestPayload описывает JSON-контракт входящего события POST /api/v1/ingest.
type IngestPayload struct {
	EventID    string `json:"event_id"`
	ConsumerID string `json:"consumer_id"`
	EventTime  string `json:"event_time"`
	BytesIn    int64  `json:"bytes_in"`
	BytesOut   int64  `json:"bytes_out"`
	SourceNode string `json:"source_node"`
}

// ParseIngestPayload разбирает сырой JSON-пакет и валидирует его как domain.TrafficEvent.
func ParseIngestPayload(raw []byte) (domain.TrafficEvent, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return domain.TrafficEvent{}, fmt.Errorf("empty payload: %w", domain.ErrInvalidInput)
	}

	var dto IngestPayload
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&dto); err != nil {
		return domain.TrafficEvent{}, fmt.Errorf("decode json payload: %w", domain.ErrInvalidInput)
	}

	// Запрещаем мусорные токены после первого JSON-объекта.
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return domain.TrafficEvent{}, fmt.Errorf("unexpected trailing data after JSON object: %w", domain.ErrInvalidInput)
	}

	eventID, err := uuid.Parse(strings.TrimSpace(dto.EventID))
	if err != nil {
		return domain.TrafficEvent{}, domain.ValidationError{Field: "event_id", Message: "invalid UUID"}
	}

	consumerID, err := uuid.Parse(strings.TrimSpace(dto.ConsumerID))
	if err != nil {
		return domain.TrafficEvent{}, domain.ValidationError{Field: "consumer_id", Message: "invalid UUID"}
	}

	eventTime, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(dto.EventTime))
	if err != nil {
		return domain.TrafficEvent{}, domain.ValidationError{Field: "event_time", Message: "must be RFC3339 timestamp"}
	}

	ev := domain.TrafficEvent{
		EventID:    eventID,
		ConsumerID: consumerID,
		EventTime:  eventTime.UTC(),
		BytesIn:    dto.BytesIn,
		BytesOut:   dto.BytesOut,
		SourceNode: strings.TrimSpace(dto.SourceNode),
	}
	if err := ev.Validate(); err != nil {
		return domain.TrafficEvent{}, err
	}

	return ev, nil
}

// IngestHandler обрабатывает входящие события телеметрии по HTTP.
type IngestHandler struct {
	enqueuer     EventEnqueuer
	dlq          RejectedStore
	maxBodyBytes int64
	logger       *slog.Logger
}

// NewIngestHandler создаёт обработчик POST /api/v1/ingest.
func NewIngestHandler(enqueuer EventEnqueuer, dlq RejectedStore, maxBodyBytes int64, logger *slog.Logger) *IngestHandler {
	if maxBodyBytes <= 0 {
		maxBodyBytes = defaultMaxIngestBodyBytes
	}
	if logger == nil {
		logger = slog.Default()
	}

	return &IngestHandler{
		enqueuer:     enqueuer,
		dlq:          dlq,
		maxBodyBytes: maxBodyBytes,
		logger:       logger,
	}
}

// RouterConfig задаёт параметры HTTP-маршрутизатора машинного API.
type RouterConfig struct {
	APIKey       string
	MaxBodyBytes int64
}

// NewRouter собирает HTTP-маршрутизатор для /api/v1/ingest с защитой APIKeyMiddleware.
func NewRouter(cfg RouterConfig, enqueuer EventEnqueuer, dlq RejectedStore, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	ingestHandler := NewIngestHandler(enqueuer, dlq, cfg.MaxBodyBytes, logger)

	mux.Handle("POST /api/v1/ingest", security.APIKeyMiddleware(cfg.APIKey)(ingestHandler))
	return mux
}

func (h *IngestHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, h.maxBodyBytes)
	defer func() {
		_ = r.Body.Close()
	}()

	raw, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			h.writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{
				"error": "request body too large",
			})
			return
		}
		h.writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "failed to read request body",
		})
		return
	}

	ev, err := ParseIngestPayload(raw)
	if err != nil {
		h.recordRejected(r.Context(), string(raw), err.Error())
		h.writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": err.Error(),
		})
		return
	}

	if err := h.enqueuer.Enqueue(ev); err != nil {
		if errors.Is(err, pipeline.ErrBufferFull) {
			w.Header().Set("Retry-After", "1")
			h.writeJSON(w, http.StatusTooManyRequests, map[string]string{
				"error": "ingest buffer is full, retry later",
			})
			return
		}
		h.logger.Error("ingest enqueue failed", slog.Any("error", err))
		h.writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "internal server error",
		})
		return
	}

	h.writeJSON(w, http.StatusAccepted, map[string]string{
		"status":   "accepted",
		"event_id": ev.EventID.String(),
	})
}

func (h *IngestHandler) recordRejected(ctx context.Context, rawPayload, reason string) {
	if h.dlq == nil {
		return
	}
	if _, err := h.dlq.InsertRejected(ctx, rawPayload, reason); err != nil {
		h.logger.Error("failed to write rejected event to DLQ",
			slog.String("reason", reason),
			slog.Any("error", err),
		)
	}
}

func (h *IngestHandler) writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		h.logger.Warn("failed to encode JSON response", slog.Any("error", err))
	}
}
