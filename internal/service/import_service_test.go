package service_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"traffic-service/internal/domain"
	"traffic-service/internal/security"
	"traffic-service/internal/service"
)

type stubImportEnqueuer struct {
	mu     sync.Mutex
	events []domain.TrafficEvent
}

func (e *stubImportEnqueuer) Enqueue(ev domain.TrafficEvent) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, ev)
	return nil
}

type stubImportDLQ struct {
	mu      sync.Mutex
	reasons []string
}

func (d *stubImportDLQ) InsertRejected(_ context.Context, _, errorReason string) (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.reasons = append(d.reasons, errorReason)
	return int64(len(d.reasons)), nil
}

func discardImportLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestImportJSONLPartialSuccessAndRBAC(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	enq := &stubImportEnqueuer{}
	dlq := &stubImportDLQ{}
	svc := service.NewImportService(enq, dlq, 1<<20, discardImportLogger())

	adminSess := security.Session{UserID: uuid.New(), Username: "admin", Role: domain.RoleAdmin}
	opSess := security.Session{UserID: uuid.New(), Username: "op", Role: domain.RoleOperator}

	// Оператор не имеет права на импорт -> ErrForbidden.
	if _, err := svc.ImportJSONL(ctx, opSess, strings.NewReader("")); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("operator ImportJSONL error = %v, want ErrForbidden", err)
	}

	ev1 := fmt.Sprintf(`{"event_id":%q,"consumer_id":%q,"event_time":"2026-12-20T10:00:00Z","bytes_in":100,"bytes_out":200,"source_node":"import-1"}`, uuid.New(), uuid.New())
	ev2 := fmt.Sprintf(`{"event_id":%q,"consumer_id":%q,"event_time":"2026-12-20T10:05:00Z","bytes_in":300,"bytes_out":400,"source_node":"import-1"}`, uuid.New(), uuid.New())
	badLine := `{"event_id":"not-a-uuid","bytes_in":-1}`

	body := strings.Join([]string{ev1, "", badLine, ev2}, "\n")

	report, err := svc.ImportJSONL(ctx, adminSess, strings.NewReader(body))
	if err != nil {
		t.Fatalf("ImportJSONL() unexpected error: %v", err)
	}
	if report.Total != 3 || report.Accepted != 2 || report.Rejected != 1 {
		t.Errorf("report = %+v, want {Total:3 Accepted:2 Rejected:1}", report)
	}
	if len(enq.events) != 2 {
		t.Errorf("enqueued = %d, want 2", len(enq.events))
	}
	if len(dlq.reasons) != 1 {
		t.Errorf("DLQ records = %d, want 1", len(dlq.reasons))
	}
}

func TestImportCSVWithBOMAndPartialRejection(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	enq := &stubImportEnqueuer{}
	dlq := &stubImportDLQ{}
	svc := service.NewImportService(enq, dlq, 1<<20, discardImportLogger())
	adminSess := security.Session{UserID: uuid.New(), Username: "admin", Role: domain.RoleAdmin}

	// Проверяем UTF-8 BOM и переставленный порядок колонок.
	csvData := strings.Join([]string{
		"\ufeffsource_node,bytes_out,bytes_in,event_time,consumer_id,event_id",
		fmt.Sprintf("csv-node,512,1024,2026-12-20T12:00:00Z,%s,%s", uuid.New(), uuid.New()),
		fmt.Sprintf("csv-node,not-a-number,1024,2026-12-20T12:01:00Z,%s,%s", uuid.New(), uuid.New()),
		"incomplete,row",
	}, "\n")

	report, err := svc.ImportCSV(ctx, adminSess, strings.NewReader(csvData))
	if err != nil {
		t.Fatalf("ImportCSV() unexpected error: %v", err)
	}
	if report.Total != 3 || report.Accepted != 1 || report.Rejected != 2 {
		t.Errorf("report = %+v, want {Total:3 Accepted:1 Rejected:2}", report)
	}
	if len(enq.events) != 1 || enq.events[0].BytesIn != 1024 || enq.events[0].BytesOut != 512 {
		t.Errorf("unexpected enqueued events: %+v", enq.events)
	}
	if len(dlq.reasons) != 2 {
		t.Errorf("DLQ records = %d, want 2", len(dlq.reasons))
	}

	// Отсутствие обязательной колонки в заголовке -> ErrInvalidInput.
	if _, err := svc.ImportCSV(ctx, adminSess, strings.NewReader("event_id,bytes_in\n")); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("missing column error = %v, want ErrInvalidInput", err)
	}
}

func TestImportFileSizeLimit(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc := service.NewImportService(&stubImportEnqueuer{}, &stubImportDLQ{}, 64, discardImportLogger())
	adminSess := security.Session{UserID: uuid.New(), Username: "admin", Role: domain.RoleAdmin}

	oversized := bytes.Repeat([]byte("x"), 128)
	if _, err := svc.ImportJSONL(ctx, adminSess, bytes.NewReader(oversized)); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("oversized JSONL error = %v, want ErrInvalidInput", err)
	}
	if _, err := svc.ImportCSV(ctx, adminSess, bytes.NewReader(oversized)); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("oversized CSV error = %v, want ErrInvalidInput", err)
	}
}

// FuzzImportCSV проверяет, что случайный CSV-поток не вызывает panic.
func FuzzImportCSV(f *testing.F) {
	f.Add([]byte("event_id,consumer_id,event_time,bytes_in,bytes_out,source_node\n"))
	f.Add([]byte("event_id,consumer_id,event_time,bytes_in,bytes_out,source_node\n\"unclosed,quote"))
	f.Add([]byte(""))
	f.Add([]byte{0xef, 0xbb, 0xbf, 'a', ',', 'b'})

	adminSess := security.Session{UserID: uuid.New(), Username: "admin", Role: domain.RoleAdmin}

	f.Fuzz(func(t *testing.T, data []byte) {
		svc := service.NewImportService(&stubImportEnqueuer{}, &stubImportDLQ{}, 64<<10, discardImportLogger())
		report, _ := svc.ImportCSV(context.Background(), adminSess, bytes.NewReader(data))
		if report.Accepted+report.Rejected != report.Total {
			t.Fatalf("invariant broken: Accepted(%d) + Rejected(%d) != Total(%d)", report.Accepted, report.Rejected, report.Total)
		}
	})
}
