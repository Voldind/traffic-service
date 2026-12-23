package api_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"traffic-service/internal/domain"
	"traffic-service/internal/pipeline"
	"traffic-service/internal/security"
	"traffic-service/internal/transport/api"
)

const testAPIKey = "test-ingest-api-key"

type stubBatchStore struct {
	mu   sync.Mutex
	seen map[uuid.UUID]domain.TrafficEvent
}

func newStubBatchStore() *stubBatchStore {
	return &stubBatchStore{seen: make(map[uuid.UUID]domain.TrafficEvent)}
}

func (s *stubBatchStore) InsertBatch(_ context.Context, events []domain.TrafficEvent) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var inserted int64
	for _, ev := range events {
		if _, exists := s.seen[ev.EventID]; !exists {
			s.seen[ev.EventID] = ev
			inserted++
		}
	}
	return inserted, nil
}

func (s *stubBatchStore) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.seen)
}

type stubDLQ struct {
	mu      sync.Mutex
	records []struct {
		payload string
		reason  string
	}
}

func (d *stubDLQ) InsertRejected(_ context.Context, rawPayload, errorReason string) (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.records = append(d.records, struct {
		payload string
		reason  string
	}{payload: rawPayload, reason: errorReason})
	return int64(len(d.records)), nil
}

func (d *stubDLQ) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.records)
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func validJSONPayload(eventID, consumerID uuid.UUID) string {
	return fmt.Sprintf(
		`{"event_id":%q,"consumer_id":%q,"event_time":"2026-12-20T12:00:00Z","bytes_in":4096,"bytes_out":1024,"source_node":"router-nsk-01"}`,
		eventID.String(),
		consumerID.String(),
	)
}

// Тест 1 (Идемпотентность): отправка одного event_id дважды -> в хранилище ровно 1 запись.
func TestIngestIdempotency(t *testing.T) {
	t.Parallel()

	store := newStubBatchStore()
	dlq := &stubDLQ{}

	p := pipeline.NewIngestPipeline(pipeline.Config{
		BufferSize:    16,
		BatchSize:     8,
		FlushInterval: 50 * time.Millisecond,
	}, store, nil, discardLogger())
	p.Start(context.Background())

	router := api.NewRouter(api.RouterConfig{
		APIKey:       testAPIKey,
		MaxBodyBytes: 1 << 20,
	}, p, dlq, discardLogger())

	payload := validJSONPayload(uuid.New(), uuid.New())

	for attempt := 1; attempt <= 2; attempt++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/ingest", strings.NewReader(payload))
		req.Header.Set(security.APIKeyHeader, testAPIKey)
		rec := httptest.NewRecorder()

		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("attempt %d: status = %d, want 202, body = %s", attempt, rec.Code, rec.Body.String())
		}
	}

	p.Close()

	if got := store.count(); got != 1 {
		t.Errorf("stored unique events = %d, want 1", got)
	}
	if got := dlq.count(); got != 0 {
		t.Errorf("DLQ count = %d, want 0", got)
	}
}

// Тест 2 (Backpressure): переполнение буфера -> сервер немедленно возвращает HTTP 429.
func TestIngestBackpressureHTTP429(t *testing.T) {
	t.Parallel()

	// Не запускаем p.Start(), чтобы буфер размером 1 гарантированно заполнился после 1-го запроса.
	p := pipeline.NewIngestPipeline(pipeline.Config{
		BufferSize:    1,
		BatchSize:     1,
		FlushInterval: time.Second,
	}, newStubBatchStore(), nil, discardLogger())

	router := api.NewRouter(api.RouterConfig{
		APIKey:       testAPIKey,
		MaxBodyBytes: 1 << 20,
	}, p, &stubDLQ{}, discardLogger())

	consumerID := uuid.New()

	// 1-й запрос занимает единственный слот буфера -> 202.
	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/ingest", strings.NewReader(validJSONPayload(uuid.New(), consumerID)))
	req1.Header.Set(security.APIKeyHeader, testAPIKey)
	rec1 := httptest.NewRecorder()
	router.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusAccepted {
		t.Fatalf("first request status = %d, want 202", rec1.Code)
	}

	// 2-й запрос упирается в полный буфер -> 429 Too Many Requests.
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/ingest", strings.NewReader(validJSONPayload(uuid.New(), consumerID)))
	req2.Header.Set(security.APIKeyHeader, testAPIKey)
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusTooManyRequests {
		t.Fatalf("second request status = %d, want 429, body = %s", rec2.Code, rec2.Body.String())
	}
	if rec2.Header().Get("Retry-After") == "" {
		t.Error("expected Retry-After header on HTTP 429 response")
	}
}

func TestIngestSecurityMaxBytesAndDLQ(t *testing.T) {
	t.Parallel()

	dlq := &stubDLQ{}
	p := pipeline.NewIngestPipeline(pipeline.Config{
		BufferSize:    8,
		BatchSize:     8,
		FlushInterval: time.Second,
	}, newStubBatchStore(), nil, discardLogger())
	p.Start(context.Background())
	defer p.Close()

	router := api.NewRouter(api.RouterConfig{
		APIKey:       testAPIKey,
		MaxBodyBytes: 256, // жёсткий лимит для проверки 413
	}, p, dlq, discardLogger())

	// 1. Неверный API-ключ -> 401.
	reqAuth := httptest.NewRequest(http.MethodPost, "/api/v1/ingest", strings.NewReader("{}"))
	reqAuth.Header.Set(security.APIKeyHeader, "wrong-key")
	recAuth := httptest.NewRecorder()
	router.ServeHTTP(recAuth, reqAuth)
	if recAuth.Code != http.StatusUnauthorized {
		t.Errorf("wrong API key status = %d, want 401", recAuth.Code)
	}

	// 2. Превышение MaxBytesReader -> 413 (в DLQ не пишется).
	oversized := bytes.Repeat([]byte("a"), 300)
	reqBig := httptest.NewRequest(http.MethodPost, "/api/v1/ingest", bytes.NewReader(oversized))
	reqBig.Header.Set(security.APIKeyHeader, testAPIKey)
	recBig := httptest.NewRecorder()
	router.ServeHTTP(recBig, reqBig)
	if recBig.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized body status = %d, want 413", recBig.Code)
	}
	if dlq.count() != 0 {
		t.Errorf("oversized payload must not be stored in DLQ, got %d", dlq.count())
	}

	// 3. Битый JSON и отрицательные байты -> 400 + запись в DLQ.
	badPayloads := []string{
		`{not-valid-json`,
		`{"event_id":"11111111-1111-4111-8111-111111111111","consumer_id":"22222222-2222-4222-8222-222222222222","event_time":"2026-12-20T12:00:00Z","bytes_in":-1,"bytes_out":0,"source_node":"r1"}`,
		`{"event_id":"11111111-1111-4111-8111-111111111111","unknown_field":123}`,
	}
	for i, body := range badPayloads {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/ingest", strings.NewReader(body))
		req.Header.Set(security.APIKeyHeader, testAPIKey)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("bad payload #%d status = %d, want 400", i, rec.Code)
		}
	}
	if got := dlq.count(); got != len(badPayloads) {
		t.Errorf("DLQ count = %d, want %d", got, len(badPayloads))
	}
}

// Тест 3 (Фаззинг): случайный JSON/байты не вызывают panic ни в парсере, ни в HTTP-хендлере.
func FuzzIngestPayload(f *testing.F) {
	f.Add([]byte(validJSONPayload(uuid.New(), uuid.New())))
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"event_id":"not-a-uuid","bytes_in":-5}`))
	f.Add([]byte(`{"event_id":"11111111-1111-4111-8111-111111111111"}{"extra":true}`))
	f.Add([]byte(``))
	f.Add([]byte{0xff, 0xfe, 0x00, 0x01})

	p := pipeline.NewIngestPipeline(pipeline.Config{
		BufferSize:    64,
		BatchSize:     32,
		FlushInterval: 10 * time.Millisecond,
	}, newStubBatchStore(), nil, discardLogger())
	p.Start(context.Background())
	defer p.Close()

	router := api.NewRouter(api.RouterConfig{
		APIKey:       testAPIKey,
		MaxBodyBytes: 64 << 10,
	}, p, &stubDLQ{}, discardLogger())

	f.Fuzz(func(t *testing.T, data []byte) {
		// 1. Прямая проверка парсера.
		ev, err := api.ParseIngestPayload(data)
		if err == nil {
			if err := ev.Validate(); err != nil {
				t.Fatalf("ParseIngestPayload returned invalid TrafficEvent: %v", err)
			}
		}

		// 2. Проверка HTTP-хендлера целиком.
		req := httptest.NewRequest(http.MethodPost, "/api/v1/ingest", bytes.NewReader(data))
		req.Header.Set(security.APIKeyHeader, testAPIKey)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		switch rec.Code {
		case http.StatusAccepted, http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusTooManyRequests:
			// Все ожидаемые коды ответа.
		default:
			t.Fatalf("unexpected HTTP status %d for fuzz payload %q", rec.Code, string(data))
		}
	})
}
