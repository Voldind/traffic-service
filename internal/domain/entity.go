package domain

import "time"

// Identifiable описывает сущности, имеющие строковый идентификатор.
type Identifiable interface {
	GetID() string
}

// BaseEntity содержит общие метаданные для всех хранимых сущностей.
type BaseEntity struct {
	ID        string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// NewBaseEntity создаёт базовую сущность с текущими временными метками в UTC.
func NewBaseEntity(id string) BaseEntity {
	now := time.Now().UTC()
	return BaseEntity{
		ID:        id,
		CreatedAt: now,
		UpdatedAt: now,
	}
}

// GetID возвращает идентификатор сущности и удовлетворяет интерфейсу Identifiable.
func (b BaseEntity) GetID() string {
	return b.ID
}

// Touch обновляет временную метку последнего изменения сущности.
func (b *BaseEntity) Touch() {
	b.UpdatedAt = time.Now().UTC()
}
