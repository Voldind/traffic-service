package web

import (
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"traffic-service/internal/domain"
	"traffic-service/internal/security"
	"traffic-service/internal/service"
)

var shortMonthNames = [12]string{
	"Янв", "Фев", "Мар", "Апр", "Май", "Июн",
	"Июл", "Авг", "Сен", "Окт", "Ноя", "Дек",
}

var fullMonthNames = [12]string{
	"Январь", "Февраль", "Март", "Апрель", "Май", "Июнь",
	"Июль", "Август", "Сентябрь", "Октябрь", "Ноябрь", "Декабрь",
}

type chartBar struct {
	Label        string
	TotalGB      decimal.Decimal
	LegalGB      decimal.Decimal
	IndividualGB decimal.Decimal
	LegalHeight  int // проценты высоты от максимума за год (0..100)
	IndivHeight  int
}

func (s *Server) handleReportsPage(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	year := parseReportYear(r)

	legalRows, err := s.deps.Billing.LegalAnnualReport(r.Context(), sess, year)
	if err != nil {
		s.render(w, r, "reports.html", http.StatusBadRequest, pageData{
			Title:  "Отчёты",
			Active: "reports",
			Error:  humanError(err),
		})
		return
	}

	individualRows, err := s.deps.Billing.IndividualExportReport(r.Context(), sess, year)
	if err != nil {
		s.render(w, r, "reports.html", http.StatusBadRequest, pageData{
			Title:  "Отчёты",
			Active: "reports",
			Error:  humanError(err),
		})
		return
	}

	monthly, err := s.deps.Billing.MonthlyTrafficByYear(r.Context(), sess, year)
	if err != nil {
		s.render(w, r, "reports.html", http.StatusBadRequest, pageData{
			Title:  "Отчёты",
			Active: "reports",
			Error:  humanError(err),
		})
		return
	}

	summary := service.BuildAnnualSummary(legalRows, individualRows, monthly)
	peakMonthLabel := "—"
	if summary.PeakMonth >= 1 && summary.PeakMonth <= 12 {
		peakMonthLabel = fullMonthNames[summary.PeakMonth-1]
	}

	s.render(w, r, "reports.html", http.StatusOK, pageData{
		Title:  "Отчёты",
		Active: "reports",
		Data: struct {
			Year           int
			Summary        domain.AnnualSummary
			PeakMonthLabel string
			Chart          []chartBar
			Legal          []domain.LegalAnnualReportRow
			Individuals    []domain.IndividualExportRow
		}{
			Year:           year,
			Summary:        summary,
			PeakMonthLabel: peakMonthLabel,
			Chart:          buildMonthlyChart(monthly),
			Legal:          legalRows,
			Individuals:    individualRows,
		},
	})
}

func (s *Server) handleLegalCSV(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	year := parseReportYear(r)

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="legal_%d.csv"`, year))

	if err := s.deps.Billing.WriteLegalCSV(r.Context(), sess, year, w); err != nil {
		s.logger.Error("export legal csv failed", slog.Any("error", err))
		http.Error(w, humanError(err), http.StatusBadRequest)
	}
}

func (s *Server) handleIndividualsCSV(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	year := parseReportYear(r)

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="individuals_%d.csv"`, year))

	if err := s.deps.Billing.WriteIndividualsCSV(r.Context(), sess, year, w); err != nil {
		s.logger.Error("export individuals csv failed", slog.Any("error", err))
		http.Error(w, humanError(err), http.StatusBadRequest)
	}
}

func parseReportYear(r *http.Request) int {
	year := time.Now().UTC().Year()
	if raw := strings.TrimSpace(r.URL.Query().Get("year")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			return parsed
		}
	}
	return year
}

func buildMonthlyChart(points []domain.MonthlyTrafficPoint) []chartBar {
	var maxGB decimal.Decimal
	for _, p := range points {
		if p.TotalGB.GreaterThan(maxGB) {
			maxGB = p.TotalGB
		}
	}

	hundred := decimal.NewFromInt(100)
	bars := make([]chartBar, 0, len(points))
	for _, p := range points {
		label := fmt.Sprintf("%02d", p.Month)
		if p.Month >= 1 && p.Month <= 12 {
			label = shortMonthNames[p.Month-1]
		}

		var legalH, indivH int
		if maxGB.IsPositive() {
			legalH = int(p.LegalGB.Mul(hundred).Div(maxGB).Round(0).IntPart())
			indivH = int(p.IndividualGB.Mul(hundred).Div(maxGB).Round(0).IntPart())
			// Чтобы малый ненулевой объём оставался видимым на графике.
			if p.LegalGB.IsPositive() && legalH == 0 {
				legalH = 2
			}
			if p.IndividualGB.IsPositive() && indivH == 0 {
				indivH = 2
			}
			if legalH+indivH > 100 {
				indivH = max(0, 100-legalH)
			}
		}

		bars = append(bars, chartBar{
			Label:        label,
			TotalGB:      p.TotalGB,
			LegalGB:      p.LegalGB,
			IndividualGB: p.IndividualGB,
			LegalHeight:  legalH,
			IndivHeight:  indivH,
		})
	}
	return bars
}
