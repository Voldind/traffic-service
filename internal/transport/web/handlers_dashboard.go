package web

import (
	"log/slog"
	"net/http"

	"traffic-service/internal/domain"
	"traffic-service/internal/security"
)

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())

	stats, err := s.deps.Billing.DashboardStats(r.Context(), sess)
	if err != nil {
		s.logger.Error("dashboard stats failed", slog.Any("error", err))
		s.render(w, r, "dashboard.html", http.StatusInternalServerError, pageData{
			Title:  "Обзор",
			Active: "dashboard",
			Error:  "Не удалось загрузить статистику",
		})
		return
	}

	anomalies, err := s.deps.Anomalies.List(r.Context(), sess, "", 50)
	if err != nil {
		s.logger.Warn("dashboard recent anomalies failed", slog.Any("error", err))
	}

	s.render(w, r, "dashboard.html", http.StatusOK, pageData{
		Title:  "Обзор",
		Active: "dashboard",
		Data: struct {
			Stats     domain.DashboardStats
			Anomalies []domain.Anomaly
		}{
			Stats:     stats,
			Anomalies: anomalies,
		},
	})
}
