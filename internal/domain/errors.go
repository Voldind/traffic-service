// Package domain содержит доменные сущности, бизнес-правила и ошибки предметной области.
package domain

import "errors"

var (
	// ErrNotFound возвращается, когда запрашиваемая сущность не найдена.
	ErrNotFound = errors.New("record not found")
	// ErrInvalidInput возвращается при нарушении доменных инвариантов или некорректных входных данных.
	ErrInvalidInput = errors.New("invalid input")
	// ErrCorruptedFile возвращается при повреждении бинарного файла или несовпадении контрольной суммы.
	ErrCorruptedFile = errors.New("corrupted binary file")
	// ErrUnauthorized возвращается при отсутствии или невалидности аутентификации.
	ErrUnauthorized = errors.New("unauthorized")
	// ErrDuplicateName возвращается при попытке создать запись с уже существующим уникальным именем/логином.
	ErrDuplicateName = errors.New("duplicate name")
)
