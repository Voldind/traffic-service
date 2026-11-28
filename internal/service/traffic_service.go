package service

import (
	"cmp"
	"fmt"
	"strings"

	"traffic-coursework/internal/domain"
	"traffic-coursework/internal/pkg/cache"
	"traffic-coursework/internal/pkg/collections"
)

const allRecordsCacheKey = "all_records"

// ListFilter задаёт параметры фильтрации и сортировки для операции №2.
type ListFilter struct {
	TypeFilter domain.ConsumerType // 0 (ConsumerUnknown) — без фильтра по типу
	Query      string              // поиск по подстроке в имени или адресе
	SortBy     string              // "name", "type", "total", "address"
	Desc       bool
}

// CreateTrafficInput содержит входные данные для добавления новой записи (операция №6).
type CreateTrafficInput struct {
	Type           domain.ConsumerType
	Name           string
	Address        string
	Year           int
	MonthlyTraffic [domain.MonthsInYear]float64
}

// TrafficService реализует операции №1, №2, №6, №7 и №8 над файлом «Трафик».
type TrafficService struct {
	repo  RecordRepository
	cache *cache.Cache[string, []domain.TrafficRecord]
}

// NewTrafficService создаёт новый экземпляр TrafficService.
func NewTrafficService(repo RecordRepository) *TrafficService {
	return &TrafficService{
		repo:  repo,
		cache: cache.New[string, []domain.TrafficRecord](),
	}
}

// CreateFile (Операция №1) создаёт или пересоздаёт пустой исходный файл «Трафик».
func (s *TrafficService) CreateFile() error {
	if err := s.repo.InitEmpty(); err != nil {
		return fmt.Errorf("init traffic file: %w", err)
	}
	s.cache.InvalidateAll()
	return nil
}

// List (Операция №2) возвращает записи с применением фильтрации и сортировки.
func (s *TrafficService) List(filter ListFilter) ([]domain.TrafficRecord, error) {
	records, err := s.loadAllCached()
	if err != nil {
		return nil, err
	}

	query := strings.ToLower(strings.TrimSpace(filter.Query))

	filtered := collections.Filter(records, func(rec domain.TrafficRecord) bool {
		if filter.TypeFilter.IsValid() && rec.Type != filter.TypeFilter {
			return false
		}
		if query != "" {
			nameMatch := strings.Contains(strings.ToLower(rec.Name), query)
			addrMatch := strings.Contains(strings.ToLower(rec.Address), query)
			if !nameMatch && !addrMatch {
				return false
			}
		}
		return true
	})

	sorted := collections.SortBy(filtered, func(a, b domain.TrafficRecord) int {
		var res int
		switch strings.ToLower(strings.TrimSpace(filter.SortBy)) {
		case "type":
			res = cmp.Compare(a.Type, b.Type)
		case "total":
			res = cmp.Compare(a.TotalTraffic(), b.TotalTraffic())
		case "address":
			res = strings.Compare(strings.ToLower(a.Address), strings.ToLower(b.Address))
		default: // "name"
			res = strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		}
		if filter.Desc {
			return -res
		}
		return res
	})

	return sorted, nil
}

// GetByID возвращает одну запись по идентификатору.
func (s *TrafficService) GetByID(id string) (domain.TrafficRecord, error) {
	return s.repo.GetByID(id)
}

// AddRecord (Операция №6) валидирует и добавляет новую запись в исходный файл.
func (s *TrafficService) AddRecord(input CreateTrafficInput) (domain.TrafficRecord, error) {
	id, err := newID()
	if err != nil {
		return domain.TrafficRecord{}, err
	}

	rec, err := domain.NewTrafficRecord(
		id,
		input.Type,
		input.Name,
		input.Address,
		input.Year,
		input.MonthlyTraffic,
	)
	if err != nil {
		return domain.TrafficRecord{}, err
	}

	if err := s.repo.Create(rec); err != nil {
		return domain.TrafficRecord{}, fmt.Errorf("create traffic record: %w", err)
	}

	s.cache.InvalidateAll()
	return rec, nil
}

// UpdateRecord выполняет точечное редактирование существующей записи.
func (s *TrafficService) UpdateRecord(id string, input CreateTrafficInput) (domain.TrafficRecord, error) {
	existing, err := s.repo.GetByID(id)
	if err != nil {
		return domain.TrafficRecord{}, err
	}

	updated, err := domain.NewTrafficRecord(
		existing.ID,
		input.Type,
		input.Name,
		input.Address,
		input.Year,
		input.MonthlyTraffic,
	)
	if err != nil {
		return domain.TrafficRecord{}, err
	}
	updated.CreatedAt = existing.CreatedAt
	updated.Touch()

	if err := s.repo.Update(updated); err != nil {
		return domain.TrafficRecord{}, fmt.Errorf("update traffic record: %w", err)
	}

	s.cache.InvalidateAll()
	return updated, nil
}

// UpdateAddressesByType (Операция №8) массово изменяет адрес всех потребителей заданного типа.
// Возвращает количество обновлённых записей.
func (s *TrafficService) UpdateAddressesByType(consumerType domain.ConsumerType, newAddress string) (int, error) {
	if !consumerType.IsValid() {
		return 0, fmt.Errorf("%w: invalid consumer type %d", domain.ErrInvalidInput, consumerType)
	}

	addr := strings.TrimSpace(newAddress)
	if addr == "" {
		return 0, fmt.Errorf("%w: new address must not be empty", domain.ErrInvalidInput)
	}

	records, err := s.repo.GetAll()
	if err != nil {
		return 0, fmt.Errorf("load records: %w", err)
	}

	updatedCount := 0
	for i := range records {
		if records[i].Type == consumerType {
			records[i].Address = addr
			records[i].Touch()
			updatedCount++
		}
	}

	if updatedCount == 0 {
		return 0, nil
	}

	if err := s.repo.ReplaceAll(records); err != nil {
		return 0, fmt.Errorf("save records after address update: %w", err)
	}

	s.cache.InvalidateAll()
	return updatedCount, nil
}

func (s *TrafficService) loadAllCached() ([]domain.TrafficRecord, error) {
	if cached, ok := s.cache.Get(allRecordsCacheKey); ok {
		return cached, nil
	}

	records, err := s.repo.GetAll()
	if err != nil {
		return nil, fmt.Errorf("load records: %w", err)
	}

	s.cache.Set(allRecordsCacheKey, records)
	return records, nil
}

// DeleteRecord удаляет одну запись (физ. или юр. лица) по её идентификатору.
func (s *TrafficService) DeleteRecord(id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: record id must not be empty", domain.ErrInvalidInput)
	}
	if err := s.repo.Delete(id); err != nil {
		return fmt.Errorf("delete traffic record: %w", err)
	}
	s.cache.InvalidateAll()
	return nil
}

// DeleteCompanies удаляет записи указанных предприятий (юр. лиц) по списку наименований.
// Возвращает количество удалённых записей.
func (s *TrafficService) DeleteCompanies(companyNames []string) (int, error) {
	return s.deleteByTypeAndNames(domain.ConsumerLegal, companyNames)
}

// DeleteIndividuals удаляет записи указанных физических лиц по списку Ф. И. О.
// Возвращает количество удалённых записей.
func (s *TrafficService) DeleteIndividuals(fullNames []string) (int, error) {
	return s.deleteByTypeAndNames(domain.ConsumerIndividual, fullNames)
}

func (s *TrafficService) deleteByTypeAndNames(consumerType domain.ConsumerType, names []string) (int, error) {
	targets := make(map[string]struct{}, len(names))
	for _, name := range names {
		normalized := strings.ToLower(strings.TrimSpace(name))
		if normalized != "" {
			targets[normalized] = struct{}{}
		}
	}
	if len(targets) == 0 {
		return 0, fmt.Errorf("%w: names list must not be empty", domain.ErrInvalidInput)
	}

	records, err := s.repo.GetAll()
	if err != nil {
		return 0, fmt.Errorf("load records: %w", err)
	}

	remaining := collections.Filter(records, func(rec domain.TrafficRecord) bool {
		if rec.Type != consumerType {
			return true
		}
		_, shouldDelete := targets[strings.ToLower(strings.TrimSpace(rec.Name))]
		return !shouldDelete
	})

	removed := len(records) - len(remaining)
	if removed == 0 {
		return 0, nil
	}

	if err := s.repo.ReplaceAll(remaining); err != nil {
		return 0, fmt.Errorf("save records after deletion: %w", err)
	}

	s.cache.InvalidateAll()
	return removed, nil
}
