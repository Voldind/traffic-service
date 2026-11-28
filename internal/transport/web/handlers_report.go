package web

import (
	"encoding/json"
	"net/http"

	"traffic-coursework/internal/domain"
	"traffic-coursework/internal/service"
)

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	stats, err := s.analytics.ComputeDashboardStats()
	if err != nil {
		s.render(w, r, "dashboard.html", http.StatusInternalServerError, pageData{
			Title:      "Обзор",
			ActiveMenu: "dashboard",
			Error:      "Ошибка расчёта статистики: " + err.Error(),
		})
		return
	}

	s.render(w, r, "dashboard.html", http.StatusOK, pageData{
		Title:      "Обзор",
		ActiveMenu: "dashboard",
		Data:       stats,
	})
}

func (s *Server) handleStatsAPI(w http.ResponseWriter, _ *http.Request) {
	stats, err := s.analytics.ComputeDashboardStats()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	payload := struct {
		Months        [domain.MonthsInYear]string  `json:"months"`
		MonthlyTotals [domain.MonthsInYear]float64 `json:"monthly_totals"`
		IndividualsGB float64                      `json:"individuals_gb"`
		LegalGB       float64                      `json:"legal_gb"`
		Stats         service.DashboardStats       `json:"stats"`
	}{
		Months:        monthNames,
		MonthlyTotals: stats.MonthlyTotalsGB,
		IndividualsGB: stats.IndividualsGB,
		LegalGB:       stats.LegalGB,
		Stats:         stats,
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(payload)
}

func (s *Server) handleLegalReport(w http.ResponseWriter, r *http.Request) {
	summaries, err := s.analytics.LegalEntitiesReport(r.Context())
	if err != nil {
		s.render(w, r, "report_legal.html", http.StatusInternalServerError, pageData{
			Title:      "Отчёт по юр. лицам",
			ActiveMenu: "legal",
			Error:      "Ошибка формирования отчёта: " + err.Error(),
		})
		return
	}

	s.render(w, r, "report_legal.html", http.StatusOK, pageData{
		Title:      "Отчёт по юр. лицам",
		ActiveMenu: "legal",
		Data:       summaries,
	})
}

func (s *Server) handleIndividualsReport(w http.ResponseWriter, r *http.Request) {
	// Автоматически пересчитываем и сохраняем бинарный файл individuals_report.bin (Операция №4).
	if _, err := s.analytics.BuildIndividualsReportFile(r.Context()); err != nil {
		s.render(w, r, "report_individuals.html", http.StatusInternalServerError, pageData{
			Title:      "Отчёт по физ. лицам (Операции №4 и №5)",
			ActiveMenu: "individuals",
			Error:      "Ошибка формирования individuals_report.bin: " + err.Error(),
		})
		return
	}

	// Считываем сформированный бинарный файл с проверкой SHA-256 и выводим на экран (Операция №5).
	items, err := s.analytics.GetIndividualsReportFile()
	if err != nil {
		s.render(w, r, "report_individuals.html", http.StatusInternalServerError, pageData{
			Title:      "Отчёт по физ. лицам (Операции №4 и №5)",
			ActiveMenu: "individuals",
			Error:      "Ошибка чтения individuals_report.bin: " + err.Error(),
		})
		return
	}

	s.render(w, r, "report_individuals.html", http.StatusOK, pageData{
		Title:      "Отчёт по физ. лицам (Операции №4 и №5)",
		ActiveMenu: "individuals",
		Data:       items,
	})
}
