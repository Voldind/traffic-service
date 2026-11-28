//go:build integration

package service

import (
	"context"
	"path/filepath"
	"testing"

	"traffic-coursework/internal/domain"
	"traffic-coursework/internal/storage/binary"
)

func TestFullCourseworkWorkflowIntegration(t *testing.T) {
	dir := t.TempDir()
	trafficRepo := binary.NewRepo[domain.TrafficRecord](filepath.Join(dir, "traffic.bin"))
	reportRepo := binary.NewRepo[domain.IndividualReportRecord](filepath.Join(dir, "individuals_report.bin"))

	trafficSvc := NewTrafficService(trafficRepo)
	analyticsSvc := NewAnalyticsService(trafficRepo, reportRepo, 4)

	// 1. Создать файл «Трафик».
	if err := trafficSvc.CreateFile(); err != nil {
		t.Fatalf("CreateFile() error = %v", err)
	}

	// 2. Добавить физ. и юр. лиц (оп. 6).
	_, err := trafficSvc.AddRecord(CreateTrafficInput{
		Type:           domain.ConsumerIndividual,
		Name:           "Смирнов А.А.",
		Address:        "ул. Пушкина, 10",
		Year:           2025,
		MonthlyTraffic: [domain.MonthsInYear]float64{20, 20, 20, 20, 20, 20, 20, 20, 20, 20, 20, 20},
	})
	if err != nil {
		t.Fatalf("AddRecord(ind) error = %v", err)
	}
	_, err = trafficSvc.AddRecord(CreateTrafficInput{
		Type:           domain.ConsumerLegal,
		Name:           "ЗАО Сибирь",
		Address:        "пр. Дзержинского, 5",
		Year:           2025,
		MonthlyTraffic: [domain.MonthsInYear]float64{100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100},
	})
	if err != nil {
		t.Fatalf("AddRecord(legal) error = %v", err)
	}

	// 3. Получить отчёт по юр. лицам (оп. 3).
	legals, err := analyticsSvc.LegalEntitiesReport(context.Background())
	if err != nil {
		t.Fatalf("LegalEntitiesReport() error = %v", err)
	}
	if len(legals) != 1 || legals[0].AnnualGB != 1200 {
		t.Fatalf("unexpected legal report: %+v", legals)
	}

	// 4. Сформировать бинарный файл физ. лиц (оп. 4) и прочитать его (оп. 5).
	if _, err := analyticsSvc.BuildIndividualsReportFile(context.Background()); err != nil {
		t.Fatalf("BuildIndividualsReportFile() error = %v", err)
	}
	indReport, err := analyticsSvc.GetIndividualsReportFile()
	if err != nil {
		t.Fatalf("GetIndividualsReportFile() error = %v", err)
	}
	if len(indReport) != 1 || indReport[0].TotalGB != 240 {
		t.Fatalf("unexpected individuals report: %+v", indReport)
	}

	// 5. Удалить юр. лицо (оп. 7).
	removed, err := trafficSvc.DeleteCompanies([]string{"ЗАО Сибирь"})
	if err != nil || removed != 1 {
		t.Fatalf("DeleteCompanies() = (%d, %v), want (1, nil)", removed, err)
	}

	// 6. Изменить адреса физ. лиц (оп. 8).
	updated, err := trafficSvc.UpdateAddressesByType(domain.ConsumerIndividual, "ул. Новая, 42")
	if err != nil || updated != 1 {
		t.Fatalf("UpdateAddressesByType() = (%d, %v), want (1, nil)", updated, err)
	}

	finalList, err := trafficSvc.List(ListFilter{})
	if err != nil {
		t.Fatalf("final List() error = %v", err)
	}
	if len(finalList) != 1 || finalList[0].Address != "ул. Новая, 42" {
		t.Fatalf("unexpected final list: %+v", finalList)
	}
}
