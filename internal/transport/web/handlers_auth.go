package web

import (
	"errors"
	"net/http"
	"time"

	"traffic-coursework/internal/domain"
)

func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "login.html", http.StatusOK, pageData{
		Title:   "Вход в систему",
		Success: r.URL.Query().Get("msg"),
	})
}

func (s *Server) handleLoginSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.render(w, r, "login.html", http.StatusBadRequest, pageData{
			Title: "Вход в систему",
			Error: "Некорректные данные формы",
		})
		return
	}

	username := r.FormValue("username")
	password := r.FormValue("password")

	sess, _, err := s.auth.Login(username, password)
	if err != nil {
		s.render(w, r, "login.html", http.StatusUnauthorized, pageData{
			Title: "Вход в систему",
			Error: "Неверный логин или пароль",
		})
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sess.Token,
		Path:     "/",
		Expires:  sess.ExpiresAt,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})

	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) handleRegisterPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "register.html", http.StatusOK, pageData{
		Title: "Регистрация",
	})
}

func (s *Server) handleRegisterSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.render(w, r, "register.html", http.StatusBadRequest, pageData{
			Title: "Регистрация",
			Error: "Некорректные данные формы",
		})
		return
	}

	username := r.FormValue("username")
	password := r.FormValue("password")
	confirm := r.FormValue("confirm_password")

	if password != confirm {
		s.render(w, r, "register.html", http.StatusBadRequest, pageData{
			Title: "Регистрация",
			Error: "Пароли не совпадают",
		})
		return
	}

	if _, err := s.auth.Register(username, password, domain.RoleOperator); err != nil {
		msg := "Ошибка регистрации"
		if errors.Is(err, domain.ErrDuplicateName) {
			msg = "Пользователь с таким логином уже существует"
		} else if errors.Is(err, domain.ErrInvalidInput) {
			msg = "Логин и пароль не должны быть пустыми"
		}
		s.render(w, r, "register.html", http.StatusBadRequest, pageData{
			Title: "Регистрация",
			Error: msg,
		})
		return
	}

	http.Redirect(w, r, "/login?msg=Регистрация+успешна,+войдите+в+систему", http.StatusSeeOther)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		s.auth.Logout(cookie.Value)
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})

	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *Server) handleProfilePage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "profile.html", http.StatusOK, pageData{
		Title:      "Личный кабинет",
		ActiveMenu: "profile",
		Success:    r.URL.Query().Get("msg"),
	})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	sess, ok := SessionFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	if err := r.ParseForm(); err != nil {
		s.render(w, r, "profile.html", http.StatusBadRequest, pageData{
			Title:      "Личный кабинет",
			ActiveMenu: "profile",
			Error:      "Некорректные данные формы",
		})
		return
	}

	oldPass := r.FormValue("old_password")
	newPass := r.FormValue("new_password")

	if err := s.auth.ChangePassword(sess.UserID, oldPass, newPass); err != nil {
		msg := "Не удалось изменить пароль"
		if errors.Is(err, domain.ErrUnauthorized) {
			msg = "Текущий пароль указан неверно"
		} else if errors.Is(err, domain.ErrInvalidInput) {
			msg = "Новый пароль не должен быть пустым"
		}
		s.render(w, r, "profile.html", http.StatusBadRequest, pageData{
			Title:      "Личный кабинет",
			ActiveMenu: "profile",
			Error:      msg,
		})
		return
	}

	http.Redirect(w, r, "/profile?msg=Пароль+успешно+изменён", http.StatusSeeOther)
}
