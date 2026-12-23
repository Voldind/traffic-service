package web

import (
	"net/http"
	"strings"

	"github.com/google/uuid"

	"traffic-service/internal/domain"
	"traffic-service/internal/security"
)

func (s *Server) handleAnomaliesPage(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())

	status := domain.AnomalyStatus(strings.TrimSpace(r.URL.Query().Get("status")))
	anomalies, err := s.deps.Anomalies.List(r.Context(), sess, status, 200)
	if err != nil {
		s.render(w, r, "anomalies.html", http.StatusBadRequest, pageData{
			Title:  "Инциденты ИБ",
			Active: "anomalies",
			Error:  humanError(err),
		})
		return
	}

	s.render(w, r, "anomalies.html", http.StatusOK, pageData{
		Title:  "Инциденты ИБ",
		Active: "anomalies",
		Data: struct {
			Anomalies []domain.Anomaly
			Status    domain.AnomalyStatus
		}{
			Anomalies: anomalies,
			Status:    status,
		},
	})
}

func (s *Server) handleAnomalyStatusUpdate(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		redirectWithErr(w, r, "/anomalies", "Некорректный идентификатор инцидента")
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithErr(w, r, "/anomalies", "Некорректные данные формы")
		return
	}

	status := domain.AnomalyStatus(strings.TrimSpace(r.FormValue("status")))
	if err := s.deps.Anomalies.UpdateStatus(r.Context(), sess, id, status); err != nil {
		redirectWithErr(w, r, "/anomalies", humanError(err))
		return
	}

	redirectWithMsg(w, r, "/anomalies", "Статус инцидента обновлён")
}
