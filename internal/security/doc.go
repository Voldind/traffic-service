// Package security реализует механизмы защиты двух контуров traffic-service:
// хэширование паролей (bcrypt), управление серверными сессиями (crypto/rand +
// HttpOnly/SameSite=Lax cookies), хранение пользователя в context.Context и
// проверку машинного заголовка X-API-Key.
package security
