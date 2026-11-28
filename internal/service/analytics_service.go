package service

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"

	"golang.org/x/sync/errgroup"

	"traffic-coursework/internal/domain"
	"traffic-coursework/internal/pkg/collections"
	"traffic-coursework/internal/pkg/workerpool"
)

// DashboardStats содержит агрегированную статистику для главной страницы.
type DashboardStats struct {
	TotalRecords     int
	IndividualsCount int
	LegalCount       int
	TotalTrafficGB   float64
	IndividualsGB    float64
	LegalGB          float64
	MonthlyTotalsGB  [domain.MonthsInYear]float64
}

// AnalyticsService реализует операции №3, №4, №5 и параллельный расчёт статистики.
type AnalyticsService struct {
	records RecordRepository
	reports ReportRepository
	workers int
}

// NewAnalyticsService создаёт новый экземпляр AnalyticsService.
func NewAnalyticsService(records RecordRepository, reports ReportRepository, workers int) *AnalyticsService {
	if workers <= 0 {
		workers = 4
	}
	return &AnalyticsService{
		records: records,
		reports: reports,
		workers: workers,
	}
}

// LegalEntitiesReport (Операция №3) параллельно рассчитывает список всех юр. лиц
// с потреблённым за год трафиком.
func (s *AnalyticsService) LegalEntitiesReport(ctx context.Context) ([]domain.LegalTrafficSummary, error) {
	all, err := s.records.GetAll()
	if err != nil {
		return nil, fmt.Errorf("load records: %w", err)
	}

	return ComputeLegalSummariesParallel(ctx, all, s.workers)
}

// BuildIndividualsReportFile (Операция №4) параллельно формирует и сохраняет бинарный файл
// individuals_report.bin с Ф. И. О. физ. лиц и их общим годовым трафиком.
func (s *AnalyticsService) BuildIndividualsReportFile(ctx context.Context) ([]domain.IndividualReportRecord, error) {
	all, err := s.records.GetAll()
	if err != nil {
		return nil, fmt.Errorf("load records: %w", err)
	}

	individuals := collections.Filter(all, func(rec domain.TrafficRecord) bool {
		return rec.Type == domain.ConsumerIndividual
	})

	var reportRecords []domain.IndividualReportRecord
	g, gCtx := errgroup.WithContext(ctx)

	g.Go(func() error {
		var procErr error
		reportRecords, procErr = workerpool.Process(
			gCtx,
			s.workers,
			individuals,
			func(_ context.Context, rec domain.TrafficRecord) (domain.IndividualReportRecord, error) {
				id, idErr := newID()
				if idErr != nil {
					return domain.IndividualReportRecord{}, idErr
				}
				return domain.NewIndividualReportRecord(id, rec), nil
			},
		)
		return procErr
	})

	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("build individuals report: %w", err)
	}

	reportRecords = collections.SortBy(reportRecords, func(a, b domain.IndividualReportRecord) int {
		return strings.Compare(strings.ToLower(a.FullName), strings.ToLower(b.FullName))
	})

	if err := s.reports.ReplaceAll(reportRecords); err != nil {
		return nil, fmt.Errorf("save individuals report file: %w", err)
	}

	return reportRecords, nil
}

// GetIndividualsReportFile (Операция №5) считывает содержимое сформированного файла физ. лиц.
func (s *AnalyticsService) GetIndividualsReportFile() ([]domain.IndividualReportRecord, error) {
	items, err := s.reports.GetAll()
	if err != nil {
		return nil, fmt.Errorf("read individuals report file: %w", err)
	}
	return items, nil
}

// ComputeDashboardStats рассчитывает общую статистику для дашборда.
func (s *AnalyticsService) ComputeDashboardStats() (DashboardStats, error) {
	all, err := s.records.GetAll()
	if err != nil {
		return DashboardStats{}, fmt.Errorf("load records: %w", err)
	}

	stats := DashboardStats{TotalRecords: len(all)}
	for _, rec := range all {
		total := rec.TotalTraffic()
		stats.TotalTrafficGB += total

		switch rec.Type {
		case domain.ConsumerIndividual:
			stats.IndividualsCount++
			stats.IndividualsGB += total
		case domain.ConsumerLegal:
			stats.LegalCount++
			stats.LegalGB += total
		}

		for m := range domain.MonthsInYear {
			stats.MonthlyTotalsGB[m] += rec.MonthlyTraffic[m]
		}
	}

	return stats, nil
}

// ComputeLegalSummariesParallel параллельно формирует сводку по юр. лицам через workerpool.
func ComputeLegalSummariesParallel(
	ctx context.Context,
	records []domain.TrafficRecord,
	workers int,
) ([]domain.LegalTrafficSummary, error) {
	legals := collections.Filter(records, func(rec domain.TrafficRecord) bool {
		return rec.Type == domain.ConsumerLegal
	})

	summaries, err := workerpool.Process(
		ctx,
		workers,
		legals,
		func(_ context.Context, rec domain.TrafficRecord) (domain.LegalTrafficSummary, error) {
			return domain.NewLegalTrafficSummary(rec), nil
		},
	)
	if err != nil {
		return nil, fmt.Errorf("compute legal summaries: %w", err)
	}

	return collections.SortBy(summaries, func(a, b domain.LegalTrafficSummary) int {
		return strings.Compare(strings.ToLower(a.CompanyName), strings.ToLower(b.CompanyName))
	}), nil
}

// ComputeLegalSummariesSequential последовательно формирует сводку по юр. лицам (для бенчмарков).
func ComputeLegalSummariesSequential(records []domain.TrafficRecord) []domain.LegalTrafficSummary {
	legals := collections.Filter(records, func(rec domain.TrafficRecord) bool {
		return rec.Type == domain.ConsumerLegal
	})

	summaries := collections.Map(legals, domain.NewLegalTrafficSummary)
	return collections.SortBy(summaries, func(a, b domain.LegalTrafficSummary) int {
		return strings.Compare(strings.ToLower(a.CompanyName), strings.ToLower(b.CompanyName))
	})
}

// GenerateSyntheticRecords создаёт набор тестовых записей для демонстрации и бенчмарков.
func GenerateSyntheticRecords(count int) []domain.TrafficRecord {
	rng := rand.New(rand.NewPCG(42, 1024))
	out := make([]domain.TrafficRecord, 0, count)

	for i := range count {
		cType := domain.ConsumerIndividual
		name := fmt.Sprintf("Потребитель Физ %05d", i)
		if i%2 == 0 {
			cType = domain.ConsumerLegal
			name = fmt.Sprintf("ООО Предприятие %05d", i)
		}

		var monthly [domain.MonthsInYear]float64
		for m := range domain.MonthsInYear {
			monthly[m] = float64(rng.IntN(500)) + rng.Float64()
		}

		rec, err := domain.NewTrafficRecord(
			fmt.Sprintf("gen-%d", i),
			cType,
			name,
			fmt.Sprintf("ул. Тестовая, д. %d", (i%200)+1),
			2025,
			monthly,
		)
		if err == nil {
			out = append(out, rec)
		}
	}

	return out
}
