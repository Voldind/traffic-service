package web

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"traffic-service/internal/domain"
	"traffic-service/internal/security"
)

func (s *Server) handleBillingPage(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())

	invoices, err := s.deps.Billing.ListInvoices(r.Context(), sess, 500)
	if err != nil {
		s.render(w, r, "billing.html", http.StatusInternalServerError, pageData{
			Title:  "Биллинг",
			Active: "billing",
			Error:  humanError(err),
		})
		return
	}

	now := time.Now().UTC()
	s.render(w, r, "billing.html", http.StatusOK, pageData{
		Title:  "Биллинг",
		Active: "billing",
		Data: struct {
			Invoices     []domain.InvoiceView
			DefaultYear  int
			DefaultMonth int
		}{
			Invoices:     invoices,
			DefaultYear:  now.Year(),
			DefaultMonth: int(now.Month()),
		},
	})
}

func (s *Server) handleBillingGenerate(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	if err := r.ParseForm(); err != nil {
		redirectWithErr(w, r, "/billing", "Некорректные данные формы")
		return
	}

	year, err1 := strconv.Atoi(strings.TrimSpace(r.FormValue("year")))
	monthNum, err2 := strconv.Atoi(strings.TrimSpace(r.FormValue("month")))
	if err1 != nil || err2 != nil {
		redirectWithErr(w, r, "/billing", "Укажите корректные год и месяц")
		return
	}

	created, err := s.deps.Billing.GenerateMonthlyInvoices(r.Context(), sess, year, time.Month(monthNum))
	if err != nil {
		if errors.Is(err, domain.ErrConflict) {
			redirectWithErr(w, r, "/billing", fmt.Sprintf("Счета за %02d.%d уже выставлены", monthNum, year))
			return
		}
		redirectWithErr(w, r, "/billing", humanError(err))
		return
	}

	redirectWithMsg(w, r, "/billing", fmt.Sprintf("Сформировано счетов за %02d.%d: %d", monthNum, year, len(created)))
}

func (s *Server) handleBillingConfirm(w http.ResponseWriter, r *http.Request) {
	s.handleBillingInvoiceDelete(w, r, "confirm", "Счёт подтверждён и отправлен")
}

func (s *Server) handleBillingCancel(w http.ResponseWriter, r *http.Request) {
	s.handleBillingInvoiceDelete(w, r, "cancel", "Счёт отменён")
}

func (s *Server) handleBillingInvoiceDelete(w http.ResponseWriter, r *http.Request, action, successMsg string) {
	sess, _ := security.SessionFromContext(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		redirectWithErr(w, r, "/billing", "Некорректный идентификатор счёта")
		return
	}

	if err := s.deps.Billing.DeleteInvoice(r.Context(), sess, id); err != nil {
		s.logger.Error("billing invoice action failed",
			slog.String("action", action),
			slog.String("invoice_id", id.String()),
			slog.Any("error", err),
		)
		redirectWithErr(w, r, "/billing", humanError(err))
		return
	}

	s.logger.Info("billing invoice processed",
		slog.String("action", action),
		slog.String("invoice_id", id.String()),
		slog.String("actor", sess.Username),
	)
	redirectWithMsg(w, r, "/billing", successMsg)
}
