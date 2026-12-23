package web

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"traffic-service/internal/security"
	"traffic-service/internal/service"
)

func (s *Server) handleImportPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "import.html", http.StatusOK, pageData{
		Title:  "Импорт трафика",
		Active: "import",
	})
}

func (s *Server) handleImportSubmit(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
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
