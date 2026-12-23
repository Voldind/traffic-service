package web

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

const sseKeepAliveInterval = 15 * time.Second

type sseAnomalyPayload struct {
	ID               string   `json:"id"`
	ConsumerID       string   `json:"consumer_id"`
	DetectedAt       string   `json:"detected_at"`
	AnomalyType      string   `json:"anomaly_type"`
	AnomalyTypeLabel string   `json:"anomaly_type_label"`
	Severity         string   `json:"severity"`
	SeverityLabel    string   `json:"severity_label"`
	ZScore           *float64 `json:"z_score,omitempty"`
	Details          string   `json:"details"`
	Status           string   `json:"status"`
	StatusLabel      string   `json:"status_label"`
}

func (s *Server) handleAnomaliesSSE(w http.ResponseWriter, r *http.Request) {
	if s.deps.SSE == nil {
		http.Error(w, "SSE broker unavailable", http.StatusServiceUnavailable)
		return
	}

	rc := http.NewResponseController(w)

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	if _, err := fmt.Fprint(w, ": connected\n\n"); err != nil {
		return
	}
	if err := rc.Flush(); err != nil {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	subCh, unsubscribe := s.deps.SSE.Subscribe()
	defer unsubscribe()

	keepAlive := time.NewTicker(sseKeepAliveInterval)
	defer keepAlive.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case a, ok := <-subCh:
			if !ok {
				return
			}
			payload := sseAnomalyPayload{
				ID:               a.ID.String(),
				ConsumerID:       a.ConsumerID.String(),
				DetectedAt:       a.DetectedAt.UTC().Format("02.01.2006 15:04"),
				AnomalyType:      string(a.AnomalyType),
				AnomalyTypeLabel: anomalyTypeLabel(a.AnomalyType),
				Severity:         string(a.Severity),
				SeverityLabel:    severityLabel(a.Severity),
				ZScore:           a.ZScore,
				Details:          a.Details,
				Status:           string(a.Status),
				StatusLabel:      statusLabel(a.Status),
			}
			raw, err := json.Marshal(payload)
			if err != nil {
				s.logger.Error("sse marshal anomaly failed", slog.Any("error", err))
				continue
			}
			if _, err := fmt.Fprintf(w, "event: anomaly\ndata: %s\n\n", raw); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		case <-keepAlive.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		}
	}
}
