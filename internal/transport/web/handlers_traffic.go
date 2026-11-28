package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"traffic-coursework/internal/domain"
	"traffic-coursework/internal/service"
)

type trafficPageData struct {
	Records    []domain.TrafficRecord
	FilterType string
	Query      string
	SortBy     string
	Desc       bool
	Months     [domain.MonthsInYear]string
}

func (s *Server) handleTrafficList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	typeStr := q.Get("type")
	query := q.Get("q")
	sortBy := q.Get("sort")
	desc := q.Get("desc") == "1"

	var typeFilter domain.ConsumerType
	if typeStr != "" {
		if parsed, err := domain.ParseConsumerType(typeStr); err == nil {
			typeFilter = parsed
		}
	}

	records, err := s.traffic.List(service.ListFilter{
		TypeFilter: typeFilter,
		Query:      query,
		SortBy:     sortBy,
		Desc:       desc,
	})
	if err != nil {
		errMsg := "Ошибка чтения файла traffic.bin: " + err.Error()
		if errors.Is(err, domain.ErrCorruptedFile) {
			errMsg = "ВНИМАНИЕ: файл traffic.bin повреждён (ошибка проверки целостности SHA-256)!"
		}
		s.render(w, r, "traffic.html", http.StatusInternalServerError, pageData{
			Title:      "Файл «Трафик»",
			ActiveMenu: "traffic",
			Error:      errMsg,
			Data: trafficPageData{
				Months: monthNames,
			},
		})
		return
	}

	s.render(w, r, "traffic.html", http.StatusOK, pageData{
		Title:      "Файл «Трафик»",
		ActiveMenu: "traffic",
		Success:    q.Get("msg"),
		Error:      q.Get("err"),
		Data: trafficPageData{
			Records:    records,
			FilterType: typeStr,
			Query:      query,
			SortBy:     sortBy,
			Desc:       desc,
			Months:     monthNames,
		},
	})
}

func (s *Server) handleTrafficInit(w http.ResponseWriter, r *http.Request) {
	if err := s.traffic.CreateFile(); err != nil {
		http.Redirect(w, r, "/traffic?err="+url.QueryEscape("Ошибка создания файла: "+err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/traffic?msg="+url.QueryEscape("Создан новый пустой файл traffic.bin"), http.StatusSeeOther)
}

func (s *Server) handleTrafficAdd(w http.ResponseWriter, r *http.Request) {
	input, err := parseTrafficForm(r)
	if err != nil {
		http.Redirect(w, r, "/traffic?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}

	if _, err := s.traffic.AddRecord(input); err != nil {
		http.Redirect(w, r, "/traffic?err="+url.QueryEscape("Ошибка добавления: "+err.Error()), http.StatusSeeOther)
		return
	}

	http.Redirect(w, r, "/traffic?msg="+url.QueryEscape("Запись успешно добавлена (Операция №6)"), http.StatusSeeOther)
}

func (s *Server) handleTrafficEditPage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, err := s.traffic.GetByID(id)
	if err != nil {
		http.Redirect(w, r, "/traffic?err="+url.QueryEscape("Запись не найдена"), http.StatusSeeOther)
		return
	}

	s.render(w, r, "traffic_edit.html", http.StatusOK, pageData{
		Title:      "Редактирование записи",
		ActiveMenu: "traffic",
		Data: struct {
			Record domain.TrafficRecord
			Months [domain.MonthsInYear]string
		}{
			Record: rec,
			Months: monthNames,
		},
	})
}

func (s *Server) handleTrafficEditSubmit(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	input, err := parseTrafficForm(r)
	if err != nil {
		http.Redirect(w, r, "/traffic?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}

	if _, err := s.traffic.UpdateRecord(id, input); err != nil {
		http.Redirect(w, r, "/traffic?err="+url.QueryEscape("Ошибка обновления: "+err.Error()), http.StatusSeeOther)
		return
	}

	http.Redirect(w, r, "/traffic?msg="+url.QueryEscape("Запись обновлена"), http.StatusSeeOther)
}

func (s *Server) handleDeleteCompanies(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/traffic?err="+url.QueryEscape("Некорректные данные формы"), http.StatusSeeOther)
		return
	}

	raw := r.FormValue("companies")
	parts := strings.FieldsFunc(raw, func(c rune) bool {
		return c == ',' || c == '\n' || c == ';'
	})

	removed, err := s.traffic.DeleteCompanies(parts)
	if err != nil {
		http.Redirect(w, r, "/traffic?err="+url.QueryEscape("Ошибка удаления: "+err.Error()), http.StatusSeeOther)
		return
	}

	msg := fmt.Sprintf("Удалено предприятий (юр. лиц): %d", removed)
	http.Redirect(w, r, "/traffic?msg="+url.QueryEscape(msg), http.StatusSeeOther)
}

func (s *Server) handleUpdateAddresses(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/traffic?err="+url.QueryEscape("Некорректные данные формы"), http.StatusSeeOther)
		return
	}

	cType, err := domain.ParseConsumerType(r.FormValue("consumer_type"))
	if err != nil {
		http.Redirect(w, r, "/traffic?err="+url.QueryEscape("Укажите корректный тип потребителя"), http.StatusSeeOther)
		return
	}

	newAddr := r.FormValue("new_address")
	updated, err := s.traffic.UpdateAddressesByType(cType, newAddr)
	if err != nil {
		http.Redirect(w, r, "/traffic?err="+url.QueryEscape("Ошибка корректировки адресов: "+err.Error()), http.StatusSeeOther)
		return
	}

	msg := fmt.Sprintf("Обновлено адресов (%s): %d", cType.String(), updated)
	http.Redirect(w, r, "/traffic?msg="+url.QueryEscape(msg), http.StatusSeeOther)
}

func parseTrafficForm(r *http.Request) (service.CreateTrafficInput, error) {
	if err := r.ParseForm(); err != nil {
		return service.CreateTrafficInput{}, errors.New("некорректные данные формы")
	}

	cType, err := domain.ParseConsumerType(r.FormValue("type"))
	if err != nil {
		return service.CreateTrafficInput{}, errors.New("укажите тип потребителя (физ. или юр. лицо)")
	}

	year, err := strconv.Atoi(strings.TrimSpace(r.FormValue("year")))
	if err != nil {
		return service.CreateTrafficInput{}, errors.New("некорректный год")
	}

	var monthly [domain.MonthsInYear]float64
	for i := range domain.MonthsInYear {
		rawVal := strings.TrimSpace(r.FormValue(fmt.Sprintf("m%d", i+1)))
		if rawVal == "" {
			monthly[i] = 0
			continue
		}
		val, parseErr := strconv.ParseFloat(strings.ReplaceAll(rawVal, ",", "."), 64)
		if parseErr != nil {
			return service.CreateTrafficInput{}, fmt.Errorf("некорректное значение трафика за месяц %d", i+1)
		}
		monthly[i] = val
	}

	return service.CreateTrafficInput{
		Type:           cType,
		Name:           r.FormValue("name"),
		Address:        r.FormValue("address"),
		Year:           year,
		MonthlyTraffic: monthly,
	}, nil
}

func (s *Server) handleTrafficDeleteOne(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.traffic.DeleteRecord(id); err != nil {
		http.Redirect(w, r, "/traffic?err="+url.QueryEscape("Ошибка удаления записи: "+err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/traffic?msg="+url.QueryEscape("Запись удалена"), http.StatusSeeOther)
}

func (s *Server) handleDeleteIndividuals(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/traffic?err="+url.QueryEscape("Некорректные данные формы"), http.StatusSeeOther)
		return
	}

	raw := r.FormValue("individuals")
	parts := strings.FieldsFunc(raw, func(c rune) bool {
		return c == ',' || c == '\n' || c == ';'
	})

	removed, err := s.traffic.DeleteIndividuals(parts)
	if err != nil {
		http.Redirect(w, r, "/traffic?err="+url.QueryEscape("Ошибка удаления физ. лиц: "+err.Error()), http.StatusSeeOther)
		return
	}

	msg := fmt.Sprintf("Удалено физических лиц: %d", removed)
	http.Redirect(w, r, "/traffic?msg="+url.QueryEscape(msg), http.StatusSeeOther)
}
