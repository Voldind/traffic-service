package web

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"traffic-service/internal/domain"
	"traffic-service/internal/security"
	"traffic-service/internal/storage/postgres"
)

func (s *Server) handleConsumersPage(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())

	filter := postgres.ConsumerFilter{
		ConsumerType: domain.ConsumerType(strings.TrimSpace(r.URL.Query().Get("type"))),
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

func (s *Server) handleConsumerUpdate(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		redirectWithErr(w, r, "/consumers", "Некорректный идентификатор абонента")
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithErr(w, r, "/consumers", "Некорректные данные формы")
		return
	}

	tariffID, err := uuid.Parse(strings.TrimSpace(r.FormValue("tariff_id")))
	if err != nil {
		redirectWithErr(w, r, "/consumers", "Выберите тарифный план")
		return
	}

	_, err = s.deps.Consumers.UpdateConsumer(r.Context(), sess, domain.Consumer{
		ID:           id,
		ConsumerType: domain.ConsumerType(r.FormValue("consumer_type")),
		Name:         r.FormValue("name"),
		Address:      r.FormValue("address"),
		TariffID:     tariffID,
		IsActive:     r.FormValue("is_active") == "on",
	})
	if err != nil {
		redirectWithErr(w, r, "/consumers", humanError(err))
		return
	}

	redirectWithMsg(w, r, "/consumers", "Данные абонента обновлены")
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
		if errors.Is(err, domain.ErrConflict) {
			redirectWithErr(w, r, "/consumers", "Нельзя удалить абонента: у него есть выставленные счета")
			return
		}
		redirectWithErr(w, r, "/consumers", humanError(err))
		return
	}
	redirectWithMsg(w, r, "/consumers", "Абонент удалён")
}

func (s *Server) handleTariffCreate(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	if err := r.ParseForm(); err != nil {
		redirectWithErr(w, r, "/consumers", "Некорректные данные формы")
		return
	}

	limitGB, basePrice, overagePrice, err := parseTariffNumbers(r)
	if err != nil {
		redirectWithErr(w, r, "/consumers", "Лимит и цены тарифа должны быть числами")
		return
	}

	_, err = s.deps.Consumers.CreateTariff(r.Context(), sess, domain.Tariff{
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

func (s *Server) handleTariffUpdate(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		redirectWithErr(w, r, "/consumers", "Некорректный идентификатор тарифа")
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithErr(w, r, "/consumers", "Некорректные данные формы")
		return
	}

	limitGB, basePrice, overagePrice, err := parseTariffNumbers(r)
	if err != nil {
		redirectWithErr(w, r, "/consumers", "Лимит и цены тарифа должны быть числами")
		return
	}

	_, err = s.deps.Consumers.UpdateTariff(r.Context(), sess, domain.Tariff{
		ID:                id,
		Name:              r.FormValue("name"),
		MonthlyLimitGB:    limitGB,
		BasePrice:         basePrice,
		OveragePricePerGB: overagePrice,
	})
	if err != nil {
		redirectWithErr(w, r, "/consumers", humanError(err))
		return
	}

	redirectWithMsg(w, r, "/consumers", "Тариф обновлён")
}

func (s *Server) handleTariffDelete(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		redirectWithErr(w, r, "/consumers", "Некорректный идентификатор тарифа")
		return
	}

	if err := s.deps.Consumers.DeleteTariff(r.Context(), sess, id); err != nil {
		s.logger.Error("delete tariff failed",
			slog.String("tariff_id", id.String()),
			slog.Any("error", err),
		)
		if errors.Is(err, domain.ErrConflict) {
			redirectWithErr(w, r, "/consumers", "Нельзя удалить тариф: к нему привязаны абоненты")
			return
		}
		redirectWithErr(w, r, "/consumers", humanError(err))
		return
	}

	redirectWithMsg(w, r, "/consumers", "Тариф удалён")
}

func parseTariffNumbers(r *http.Request) (limitGB, basePrice, overagePrice decimal.Decimal, err error) {
	limitGB, err = decimal.NewFromString(strings.TrimSpace(r.FormValue("monthly_limit_gb")))
	if err != nil {
		return decimal.Zero, decimal.Zero, decimal.Zero, err
	}
	basePrice, err = decimal.NewFromString(strings.TrimSpace(r.FormValue("base_price")))
	if err != nil {
		return decimal.Zero, decimal.Zero, decimal.Zero, err
	}
	overagePrice, err = decimal.NewFromString(strings.TrimSpace(r.FormValue("overage_price_per_gb")))
	if err != nil {
		return decimal.Zero, decimal.Zero, decimal.Zero, err
	}
	return limitGB, basePrice, overagePrice, nil
}
