package web

import (
	"errors"
	"net/http"

	"traffic-service/internal/domain"
	"traffic-service/internal/security"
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
