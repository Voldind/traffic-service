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
	"github.com/shopspring/decimal"

	"traffic-service/internal/domain"
	"traffic-service/internal/security"
	"traffic-service/internal/service"
	"traffic-service/internal/storage/postgres"
)

func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	if token := security.ReadCookie(r); token != "" {
		if _, err := s.deps.Auth.Authenticate(token); err == nil {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
	}
	s.render(w, r, "login.html", http.StatusOK, pageData{Title: "Вход в систему"})
}

func (s *Server) handleLoginSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.render(w, r, "login.html", http.StatusBadRequest, pageData{
			Title: "Вход в систему",
			Error: "Некорректные данные формы",
		})
		return
	}

	sess, err := s.deps.Auth.Login(r.Context(), r.FormValue("username"), r.FormValue("password"))
	if err != nil {
		s.render(w, r, "login.html", http.StatusUnauthorized, pageData{
			Title: "Вход в систему",
			Error: "Неверный логин или пароль",
		})
		return
	}

	s.deps.Sessions.SetCookie(w, sess)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if token := security.ReadCookie(r); token != "" {
		s.deps.Auth.Logout(token)
	}
	s.deps.Sessions.ClearCookie(w)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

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

	anomalies, err := s.deps.Anomalies.List(r.Context(), sess, "", 10)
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

func (s *Server) handleConsumersPage(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())

	filter := postgres.ConsumerFilter{
		ConsumerType: domain.ConsumerType(strings.TrimSpace(r.URL.Query().Get("type"))),
		Query:        strings.TrimSpace(r.URL.Query().Get("q")),
		SortBy:       strings.TrimSpace(r.URL.Query().Get("sort")),
		Desc:         r.URL.Query().Get("dir") == "desc",
	}

	consumers, err := s.deps.Consumers.ListConsumers(r.Context(), sess, filter)
	if err != nil {
		s.render(w, r, "consumers.html", http.StatusBadRequest, pageData{
			Title:  "Абоненты и тарифы",
			Active: "consumers",
			Error:  humanError(err),
		})
		return
	}

	tariffs, err := s.deps.Consumers.ListTariffs(r.Context(), sess)
	if err != nil {
		s.logger.Warn("list tariffs failed", slog.Any("error", err))
	}

	tariffNames := make(map[uuid.UUID]string, len(tariffs))
	for _, t := range tariffs {
		tariffNames[t.ID] = t.Name
	}

	s.render(w, r, "consumers.html", http.StatusOK, pageData{
		Title:  "Абоненты и тарифы",
		Active: "consumers",
		Data: struct {
			Consumers   []domain.Consumer
			Tariffs     []domain.Tariff
			TariffNames map[uuid.UUID]string
			Filter      postgres.ConsumerFilter
		}{
			Consumers:   consumers,
			Tariffs:     tariffs,
			TariffNames: tariffNames,
			Filter:      filter,
		},
	})
}

func (s *Server) handleConsumerCreate(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	if err := r.ParseForm(); err != nil {
		redirectWithErr(w, r, "/consumers", "Некорректные данные формы")
		return
	}

	tariffID, err := uuid.Parse(strings.TrimSpace(r.FormValue("tariff_id")))
	if err != nil {
		redirectWithErr(w, r, "/consumers", "Выберите тарифный план")
		return
	}

	_, err = s.deps.Consumers.CreateConsumer(r.Context(), sess, domain.Consumer{
		ConsumerType: domain.ConsumerType(r.FormValue("consumer_type")),
		Name:         r.FormValue("name"),
		Address:      r.FormValue("address"),
		TariffID:     tariffID,
		IsActive:     true,
	})
	if err != nil {
		redirectWithErr(w, r, "/consumers", humanError(err))
		return
	}

	redirectWithMsg(w, r, "/consumers", "Абонент добавлен")
}

func (s *Server) handleConsumerDelete(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		redirectWithErr(w, r, "/consumers", "Некорректный идентификатор абонента")
		return
	}

	if err := s.deps.Consumers.DeleteConsumer(r.Context(), sess, id); err != nil {
		s.logger.Error("delete consumer failed",
			slog.String("consumer_id", id.String()),
			slog.Any("error", err),
		)
		redirectWithErr(w, r, "/consumers", humanError(err))
		return
	}
	redirectWithMsg(w, r, "/consumers", "Абонент удалён")
}

func (s *Server) handleUpdateAddresses(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	if err := r.ParseForm(); err != nil {
		redirectWithErr(w, r, "/consumers", "Некорректные данные формы")
		return
	}

	affected, err := s.deps.Consumers.UpdateAddressByType(
		r.Context(),
		sess,
		domain.ConsumerType(r.FormValue("consumer_type")),
		r.FormValue("address"),
	)
	if err != nil {
		redirectWithErr(w, r, "/consumers", humanError(err))
		return
	}

	redirectWithMsg(w, r, "/consumers", fmt.Sprintf("Адрес обновлён у записей: %d", affected))
}

func (s *Server) handleDeleteCompanies(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	if err := r.ParseForm(); err != nil {
		redirectWithErr(w, r, "/consumers", "Некорректные данные формы")
		return
	}

	raw := strings.ReplaceAll(r.FormValue("names"), "\r\n", "\n")
	names := strings.Split(raw, "\n")

	deleted, err := s.deps.Consumers.DeleteCompaniesByNames(r.Context(), sess, names)
	if err != nil {
		redirectWithErr(w, r, "/consumers", humanError(err))
		return
	}

	redirectWithMsg(w, r, "/consumers", fmt.Sprintf("Удалено предприятий: %d", deleted))
}

func (s *Server) handleTariffCreate(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	if err := r.ParseForm(); err != nil {
		redirectWithErr(w, r, "/consumers", "Некорректные данные формы")
		return
	}

	limitGB, err1 := decimal.NewFromString(strings.TrimSpace(r.FormValue("monthly_limit_gb")))
	basePrice, err2 := decimal.NewFromString(strings.TrimSpace(r.FormValue("base_price")))
	overagePrice, err3 := decimal.NewFromString(strings.TrimSpace(r.FormValue("overage_price_per_gb")))
	if err1 != nil || err2 != nil || err3 != nil {
		redirectWithErr(w, r, "/consumers", "Лимит и цены тарифа должны быть числами")
		return
	}

	_, err := s.deps.Consumers.CreateTariff(r.Context(), sess, domain.Tariff{
		Name:              r.FormValue("name"),
		ConsumerType:      domain.ConsumerType(r.FormValue("consumer_type")),
		MonthlyLimitGB:    limitGB,
		BasePrice:         basePrice,
		OveragePricePerGB: overagePrice,
	})
	if err != nil {
		redirectWithErr(w, r, "/consumers", humanError(err))
		return
	}

	redirectWithMsg(w, r, "/consumers", "Тариф создан")
}

func (s *Server) handleBillingPage(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())

	invoices, err := s.deps.Billing.ListInvoices(r.Context(), sess, 200)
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

func (s *Server) handleReportsPage(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())

	year := time.Now().UTC().Year()
	if raw := strings.TrimSpace(r.URL.Query().Get("year")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			year = parsed
		}
	}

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

	s.render(w, r, "reports.html", http.StatusOK, pageData{
		Title:  "Отчёты",
		Active: "reports",
		Data: struct {
			Year        int
			Legal       []domain.LegalAnnualReportRow
			Individuals []domain.IndividualExportRow
		}{
			Year:        year,
			Legal:       legalRows,
			Individuals: individualRows,
		},
	})
}

func (s *Server) handleIndividualsCSV(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())

	year := time.Now().UTC().Year()
	if raw := strings.TrimSpace(r.URL.Query().Get("year")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			year = parsed
		}
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="individuals_%d.csv"`, year))

	if err := s.deps.Billing.WriteIndividualsCSV(r.Context(), sess, year, w); err != nil {
		s.logger.Error("export individuals csv failed", slog.Any("error", err))
		http.Error(w, humanError(err), http.StatusBadRequest)
	}
}

func (s *Server) handleAnomaliesPage(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())

	status := domain.AnomalyStatus(strings.TrimSpace(r.URL.Query().Get("status")))
	anomalies, err := s.deps.Anomalies.List(r.Context(), sess, status, 100)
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

func (s *Server) handleImportPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "import.html", http.StatusOK, pageData{
		Title:  "Импорт трафика",
		Active: "import",
	})
}

func (s *Server) handleImportSubmit(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	// Оставляем небольшой запас на multipart-заголовки сверх лимита файла.
	r.Body = http.MaxBytesReader(w, r.Body, s.deps.MaxImportBytes+(64<<10))

	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			redirectWithErr(w, r, "/import", "Файл превышает максимально допустимый размер")
			return
		}
		redirectWithErr(w, r, "/import", "Не удалось прочитать загруженный файл")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		redirectWithErr(w, r, "/import", "Выберите файл CSV или JSONL")
		return
	}
	defer func() {
		_ = file.Close()
	}()

	format := strings.ToLower(strings.TrimSpace(r.FormValue("format")))
	if format == "" {
		if strings.HasSuffix(strings.ToLower(header.Filename), ".csv") {
			format = "csv"
		} else {
			format = "jsonl"
		}
	}

	var report service.ImportReport
	switch format {
	case "csv":
		report, err = s.deps.Import.ImportCSV(r.Context(), sess, file)
	case "jsonl":
		report, err = s.deps.Import.ImportJSONL(r.Context(), sess, file)
	default:
		redirectWithErr(w, r, "/import", "Поддерживаются только форматы CSV и JSONL")
		return
	}

	if err != nil {
		redirectWithErr(w, r, "/import", humanError(err))
		return
	}

	redirectWithMsg(w, r, "/import", fmt.Sprintf(
		"Импорт завершён: всего %d, принято %d, отклонено в DLQ %d",
		report.Total, report.Accepted, report.Rejected,
	))
}

func (s *Server) handleUsersPage(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())

	users, err := s.deps.Auth.ListUsers(r.Context(), sess)
	if err != nil {
		s.render(w, r, "users.html", http.StatusForbidden, pageData{
			Title:  "Пользователи",
			Active: "users",
			Error:  humanError(err),
		})
		return
	}

	s.render(w, r, "users.html", http.StatusOK, pageData{
		Title:  "Пользователи",
		Active: "users",
		Data:   users,
	})
}

func (s *Server) handleUserCreate(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	if err := r.ParseForm(); err != nil {
		redirectWithErr(w, r, "/users", "Некорректные данные формы")
		return
	}

	_, err := s.deps.Auth.CreateUser(
		r.Context(),
		sess,
		r.FormValue("username"),
		r.FormValue("password"),
		domain.UserRole(r.FormValue("role")),
	)
	if err != nil {
		redirectWithErr(w, r, "/users", humanError(err))
		return
	}

	redirectWithMsg(w, r, "/users", "Пользователь создан")
}

func (s *Server) handleUserDelete(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		redirectWithErr(w, r, "/users", "Некорректный идентификатор пользователя")
		return
	}

	if err := s.deps.Auth.DeleteUser(r.Context(), sess, id); err != nil {
		redirectWithErr(w, r, "/users", humanError(err))
		return
	}

	redirectWithMsg(w, r, "/users", "Пользователь удалён")
}

func (s *Server) handleUserPasswordChange(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		redirectWithErr(w, r, "/users", "Некорректный идентификатор пользователя")
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithErr(w, r, "/users", "Некорректные данные формы")
		return
	}

	if err := s.deps.Auth.ChangePassword(r.Context(), sess, id, r.FormValue("password")); err != nil {
		redirectWithErr(w, r, "/users", humanError(err))
		return
	}

	// Если админ сменил пароль себе, сессия уже отозвана — перенаправляем на вход.
	if id == sess.UserID {
		s.deps.Sessions.ClearCookie(w)
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	redirectWithMsg(w, r, "/users", "Пароль пользователя обновлён")
}

func (s *Server) handleProfilePage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "profile.html", http.StatusOK, pageData{
		Title:  "Профиль",
		Active: "profile",
	})
}

func (s *Server) handleProfilePasswordChange(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	if err := r.ParseForm(); err != nil {
		redirectWithErr(w, r, "/profile", "Некорректные данные формы")
		return
	}

	currentPassword := r.FormValue("current_password")
	newPassword := r.FormValue("new_password")
	confirmPassword := r.FormValue("confirm_password")

	if newPassword != confirmPassword {
		redirectWithErr(w, r, "/profile", "Новые пароли не совпадают")
		return
	}

	if err := s.deps.Auth.ChangeOwnPassword(r.Context(), sess, currentPassword, newPassword); err != nil {
		if errors.Is(err, domain.ErrUnauthorized) {
			redirectWithErr(w, r, "/profile", "Неверный текущий пароль")
			return
		}
		redirectWithErr(w, r, "/profile", humanError(err))
		return
	}

	s.deps.Sessions.ClearCookie(w)
	redirectWithMsg(w, r, "/login", "Пароль успешно изменён. Войдите с новым паролем")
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