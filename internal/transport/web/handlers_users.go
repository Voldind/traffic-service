package web

import (
	"errors"
	"net/http"

	"github.com/google/uuid"

	"traffic-service/internal/domain"
	"traffic-service/internal/security"
)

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

	// Скрываем текущего администратора — его настройки и смена пароля находятся в «Профиле».
	others := make([]domain.User, 0, len(users))
	for _, u := range users {
		if u.ID != sess.UserID {
			others = append(others, u)
		}
	}

	s.render(w, r, "users.html", http.StatusOK, pageData{
		Title:  "Пользователи",
		Active: "users",
		Data:   others,
	})
}

func (s *Server) handleUserCreate(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	if err := r.ParseForm(); err != nil {
		redirectWithErr(w, r, "/users", "Некорректные данные формы")
		return
	}

	password := r.FormValue("password")
	confirmPassword := r.FormValue("confirm_password")
	if password != confirmPassword {
		redirectWithErr(w, r, "/users", "Пароли не совпадают")
		return
	}

	_, err := s.deps.Auth.CreateUser(
		r.Context(),
		sess,
		r.FormValue("username"),
		password,
		domain.UserRole(r.FormValue("role")),
	)
	if err != nil {
		if errors.Is(err, domain.ErrConflict) {
			redirectWithErr(w, r, "/users", "Пользователь с таким логином уже существует")
			return
		}
		redirectWithErr(w, r, "/users", humanError(err))
		return
	}

	redirectWithMsg(w, r, "/users", "Пользователь создан")
}

func (s *Server) handleUserUsernameUpdate(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		redirectWithErr(w, r, "/users", "Некорректный идентификатор пользователя")
		return
	}
	if id == sess.UserID {
		redirectWithErr(w, r, "/users", "Собственную учётную запись нельзя редактировать в этом разделе")
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithErr(w, r, "/users", "Некорректные данные формы")
		return
	}

	if _, err := s.deps.Auth.UpdateUsername(r.Context(), sess, id, r.FormValue("username")); err != nil {
		if errors.Is(err, domain.ErrConflict) {
			redirectWithErr(w, r, "/users", "Такой логин уже занят")
			return
		}
		redirectWithErr(w, r, "/users", humanError(err))
		return
	}

	redirectWithMsg(w, r, "/users", "Имя пользователя обновлено")
}

func (s *Server) handleUserPasswordUpdate(w http.ResponseWriter, r *http.Request) {
	sess, _ := security.SessionFromContext(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		redirectWithErr(w, r, "/users", "Некорректный идентификатор пользователя")
		return
	}
	if id == sess.UserID {
		redirectWithErr(w, r, "/users", "Собственный пароль меняется во вкладке «Профиль»")
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithErr(w, r, "/users", "Некорректные данные формы")
		return
	}

	newPassword := r.FormValue("new_password")
	confirmPassword := r.FormValue("confirm_password")
	if newPassword != confirmPassword {
		redirectWithErr(w, r, "/users", "Новые пароли не совпадают")
		return
	}

	if err := s.deps.Auth.ChangePassword(r.Context(), sess, id, newPassword); err != nil {
		redirectWithErr(w, r, "/users", humanError(err))
		return
	}

	redirectWithMsg(w, r, "/users", "Пароль пользователя обновлён")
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
