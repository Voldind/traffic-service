package service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"traffic-coursework/internal/domain"
	"traffic-coursework/internal/security"
)

type memRepo[T domain.Identifiable] struct {
	items     []T
	getAllCnt int
}

func (m *memRepo[T]) InitEmpty() error {
	m.items = []T{}
	return nil
}

func (m *memRepo[T]) GetAll() ([]T, error) {
	m.getAllCnt++
	return slices.Clone(m.items), nil
}

func (m *memRepo[T]) GetByID(id string) (T, error) {
	var zero T
	for _, it := range m.items {
		if it.GetID() == id {
			return it, nil
		}
	}
	return zero, domain.ErrNotFound
}

func (m *memRepo[T]) Create(item T) error {
	m.items = append(m.items, item)
	return nil
}

func (m *memRepo[T]) Update(item T) error {
	for i, it := range m.items {
		if it.GetID() == item.GetID() {
			m.items[i] = item
			return nil
		}
	}
	return domain.ErrNotFound
}

func (m *memRepo[T]) Delete(id string) error {
	for i, it := range m.items {
		if it.GetID() == id {
			m.items = append(m.items[:i], m.items[i+1:]...)
			return nil
		}
	}
	return domain.ErrNotFound
}

func (m *memRepo[T]) ReplaceAll(items []T) error {
	m.items = slices.Clone(items)
	return nil
}

type stubHasher struct{}

func (stubHasher) Hash(password string) (string, error) {
	if password == "" {
		return "", domain.ErrInvalidInput
	}
	return "hashed:" + password, nil
}

func (stubHasher) Verify(hash, password string) bool {
	return hash == "hashed:"+password
}

func TestTrafficServiceOperationsAndCache(t *testing.T) {
	repo := &memRepo[domain.TrafficRecord]{}
	svc := NewTrafficService(repo)

	// Операция №1: инициализация файла.
	if err := svc.CreateFile(); err != nil {
		t.Fatalf("CreateFile() error = %v", err)
	}

	// Операция №6: добавление записей.
	_, err := svc.AddRecord(CreateTrafficInput{
		Type:           domain.ConsumerIndividual,
		Name:           "Иванов Иван",
		Address:        "ул. Ленина, 1",
		Year:           2025,
		MonthlyTraffic: [domain.MonthsInYear]float64{10, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10},
	})
	if err != nil {
		t.Fatalf("AddRecord(individual) error = %v", err)
	}

	_, err = svc.AddRecord(CreateTrafficInput{
		Type:           domain.ConsumerLegal,
		Name:           "ООО Вектор",
		Address:        "пр. Маркса, 20",
		Year:           2025,
		MonthlyTraffic: [domain.MonthsInYear]float64{100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100},
	})
	if err != nil {
		t.Fatalf("AddRecord(legal) error = %v", err)
	}

	// Операция №2: чтение, фильтрация, сортировка и кэширование.
	allDesc, err := svc.List(ListFilter{SortBy: "total", Desc: true})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(allDesc) != 2 || allDesc[0].Name != "ООО Вектор" {
		t.Fatalf("unexpected sorted list: %+v", allDesc)
	}
	if repo.getAllCnt != 1 {
		t.Fatalf("expected 1 repo.GetAll() call, got %d", repo.getAllCnt)
	}

	// Повторный вызов List должен взять данные из кэша.
	onlyLegal, err := svc.List(ListFilter{TypeFilter: domain.ConsumerLegal})
	if err != nil {
		t.Fatalf("List(legal) error = %v", err)
	}
	if len(onlyLegal) != 1 || repo.getAllCnt != 1 {
		t.Fatalf("expected cache hit (getAllCnt=1), got len=%d getAllCnt=%d", len(onlyLegal), repo.getAllCnt)
	}

	// Операция №8: массовая смена адресов только для физ. лиц.
	updated, err := svc.UpdateAddressesByType(domain.ConsumerIndividual, "ул. Новая, 99")
	if err != nil {
		t.Fatalf("UpdateAddressesByType() error = %v", err)
	}
	if updated != 1 {
		t.Fatalf("updated = %d, want 1", updated)
	}

	// После мутации кэш должен быть инвалидирован.
	afterAddr, err := svc.List(ListFilter{SortBy: "name"})
	if err != nil {
		t.Fatalf("List() after address update error = %v", err)
	}
	if afterAddr[0].Address != "ул. Новая, 99" || afterAddr[1].Address != "пр. Маркса, 20" {
		t.Fatalf("unexpected addresses after UpdateAddressesByType: %+v", afterAddr)
	}

	// Операция №7: удаление указанных предприятий.
	removed, err := svc.DeleteCompanies([]string{"ООО Вектор", "ООО Несуществующее"})
	if err != nil {
		t.Fatalf("DeleteCompanies() error = %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}

	remaining, err := svc.List(ListFilter{})
	if err != nil {
		t.Fatalf("List() after delete error = %v", err)
	}
	if len(remaining) != 1 || remaining[0].Type != domain.ConsumerIndividual {
		t.Fatalf("unexpected remaining records: %+v", remaining)
	}
}

func TestAnalyticsServiceOperations(t *testing.T) {
	recRepo := &memRepo[domain.TrafficRecord]{}
	repRepo := &memRepo[domain.IndividualReportRecord]{}

	rec1, _ := domain.NewTrafficRecord("1", domain.ConsumerLegal, "ООО Альфа", "ул. А, 1", 2025, [12]float64{10, 20})
	rec2, _ := domain.NewTrafficRecord("2", domain.ConsumerIndividual, "Петров П.П.", "ул. Б, 2", 2025, [12]float64{5, 15, 30})
	_ = recRepo.ReplaceAll([]domain.TrafficRecord{rec1, rec2})

	analytics := NewAnalyticsService(recRepo, repRepo, 4)

	// Операция №3: список юр. лиц с годовым трафиком.
	legals, err := analytics.LegalEntitiesReport(context.Background())
	if err != nil {
		t.Fatalf("LegalEntitiesReport() error = %v", err)
	}
	if len(legals) != 1 || legals[0].CompanyName != "ООО Альфа" || legals[0].AnnualGB != 30 {
		t.Fatalf("unexpected legal report: %+v", legals)
	}

	// Операция №4: формирование файла физ. лиц.
	built, err := analytics.BuildIndividualsReportFile(context.Background())
	if err != nil {
		t.Fatalf("BuildIndividualsReportFile() error = %v", err)
	}
	if len(built) != 1 || built[0].FullName != "Петров П.П." || built[0].TotalGB != 50 {
		t.Fatalf("unexpected built individuals report: %+v", built)
	}

	// Операция №5: чтение сформированного файла физ. лиц.
	readBack, err := analytics.GetIndividualsReportFile()
	if err != nil {
		t.Fatalf("GetIndividualsReportFile() error = %v", err)
	}
	if len(readBack) != 1 || readBack[0].FullName != "Петров П.П." {
		t.Fatalf("unexpected readBack report: %+v", readBack)
	}
}

func TestAuthServiceScenarios(t *testing.T) {
	userRepo := &memRepo[domain.User]{}
	sessions := security.NewSessionManager(time.Minute)
	auth := NewAuthService(userRepo, stubHasher{}, sessions)

	if err := auth.EnsureDefaultAdmin("admin", "admin123"); err != nil {
		t.Fatalf("EnsureDefaultAdmin() error = %v", err)
	}

	// Дубликат логина.
	if _, err := auth.Register("admin", "other", domain.RoleOperator); !errors.Is(err, domain.ErrDuplicateName) {
		t.Fatalf("duplicate Register() error = %v, want ErrDuplicateName", err)
	}

	// Неверный пароль.
	if _, _, err := auth.Login("admin", "wrong"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("Login(wrong) error = %v, want ErrUnauthorized", err)
	}

	// Успешный вход и смена пароля.
	sess, user, err := auth.Login("admin", "admin123")
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if _, authErr := auth.Authenticate(sess.Token); authErr != nil {
		t.Fatalf("Authenticate() error = %v", authErr)
	}

	if err := auth.ChangePassword(user.ID, "admin123", "newpass456"); err != nil {
		t.Fatalf("ChangePassword() error = %v", err)
	}
	if _, _, err := auth.Login("admin", "newpass456"); err != nil {
		t.Fatalf("Login(newpass) error = %v", err)
	}

	auth.Logout(sess.Token)
	if _, authErr := auth.Authenticate(sess.Token); !errors.Is(authErr, domain.ErrUnauthorized) {
		t.Fatalf("Authenticate(after logout) error = %v, want ErrUnauthorized", authErr)
	}
}

func BenchmarkAnalyticsSequential10k(b *testing.B) {
	records := GenerateSyntheticRecords(10_000)
	b.ResetTimer()
	for b.Loop() {
		_ = ComputeLegalSummariesSequential(records)
	}
}

func BenchmarkAnalyticsWorkerPool10k(b *testing.B) {
	records := GenerateSyntheticRecords(10_000)
	ctx := context.Background()
	b.ResetTimer()
	for b.Loop() {
		_, err := ComputeLegalSummariesParallel(ctx, records, 4)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAnalyticsSequential50k(b *testing.B) {
	records := GenerateSyntheticRecords(50_000)
	b.ResetTimer()
	for b.Loop() {
		_ = ComputeLegalSummariesSequential(records)
	}
}

func BenchmarkAnalyticsWorkerPool50k(b *testing.B) {
	records := GenerateSyntheticRecords(50_000)
	ctx := context.Background()
	b.ResetTimer()
	for b.Loop() {
		_, err := ComputeLegalSummariesParallel(ctx, records, 4)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func TestAnalyticsServiceDashboardAndHelpers(t *testing.T) {
	recRepo := &memRepo[domain.TrafficRecord]{}
	repRepo := &memRepo[domain.IndividualReportRecord]{}

	records := GenerateSyntheticRecords(20)
	if len(records) != 20 {
		t.Fatalf("GenerateSyntheticRecords(20) returned %d records, want 20", len(records))
	}
	_ = recRepo.ReplaceAll(records)

	// workers <= 0 должен безопасно откатиться к значению по умолчанию.
	analytics := NewAnalyticsService(recRepo, repRepo, 0)

	stats, err := analytics.ComputeDashboardStats()
	if err != nil {
		t.Fatalf("ComputeDashboardStats() error = %v", err)
	}
	if stats.TotalRecords != 20 || stats.IndividualsCount != 10 || stats.LegalCount != 10 {
		t.Fatalf("unexpected dashboard stats: %+v", stats)
	}
	if stats.TotalTrafficGB <= 0 || stats.IndividualsGB <= 0 || stats.LegalGB <= 0 {
		t.Fatalf("expected positive traffic totals in stats: %+v", stats)
	}

	// Сверяем последовательный и параллельный расчёты.
	seq := ComputeLegalSummariesSequential(records)
	par, err := analytics.LegalEntitiesReport(context.Background())
	if err != nil {
		t.Fatalf("LegalEntitiesReport() error = %v", err)
	}
	if len(seq) != len(par) || len(seq) != 10 {
		t.Fatalf("summary length mismatch: seq=%d, par=%d", len(seq), len(par))
	}

	// Проверка отмены контекста.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := analytics.LegalEntitiesReport(canceledCtx); !errors.Is(err, context.Canceled) {
		t.Errorf("LegalEntitiesReport(canceled) error = %v, want context.Canceled", err)
	}
	if _, err := analytics.BuildIndividualsReportFile(canceledCtx); !errors.Is(err, context.Canceled) {
		t.Errorf("BuildIndividualsReportFile(canceled) error = %v, want context.Canceled", err)
	}
}

func TestTrafficServiceEdgeCasesAndUpdate(t *testing.T) {
	repo := &memRepo[domain.TrafficRecord]{}
	svc := NewTrafficService(repo)

	rec1, err := svc.AddRecord(CreateTrafficInput{
		Type:           domain.ConsumerIndividual,
		Name:           "Баранов Б.Б.",
		Address:        "ул. Гагарина, 10",
		Year:           2025,
		MonthlyTraffic: [domain.MonthsInYear]float64{5},
	})
	if err != nil {
		t.Fatalf("AddRecord() error = %v", err)
	}

	_, err = svc.AddRecord(CreateTrafficInput{
		Type:           domain.ConsumerLegal,
		Name:           "ООО Альфа",
		Address:        "пр. Строителей, 1",
		Year:           2025,
		MonthlyTraffic: [domain.MonthsInYear]float64{50},
	})
	if err != nil {
		t.Fatalf("AddRecord() error = %v", err)
	}

	// Невалидное добавление.
	if _, addErr := svc.AddRecord(CreateTrafficInput{}); !errors.Is(addErr, domain.ErrInvalidInput) {
		t.Errorf("AddRecord(invalid) error = %v, want ErrInvalidInput", addErr)
	}

	// GetByID и UpdateRecord.
	got, err := svc.GetByID(rec1.ID)
	if err != nil || got.Name != "Баранов Б.Б." {
		t.Fatalf("GetByID() = (%+v, %v), want Баранов Б.Б.", got, err)
	}

	updated, err := svc.UpdateRecord(rec1.ID, CreateTrafficInput{
		Type:           domain.ConsumerIndividual,
		Name:           "Баранов Б.Б.",
		Address:        "ул. Гагарина, 20",
		Year:           2026,
		MonthlyTraffic: [domain.MonthsInYear]float64{15},
	})
	if err != nil || updated.Address != "ул. Гагарина, 20" {
		t.Fatalf("UpdateRecord() = (%+v, %v)", updated, err)
	}
	if _, updErr := svc.UpdateRecord("missing-id", CreateTrafficInput{}); !errors.Is(updErr, domain.ErrNotFound) {
		t.Errorf("UpdateRecord(missing) error = %v, want ErrNotFound", updErr)
	}

	// Фильтрация по Query и сортировка по type / address.
	byQuery, err := svc.List(ListFilter{Query: "гагарина"})
	if err != nil || len(byQuery) != 1 {
		t.Fatalf("List(query) = (len=%d, err=%v), want 1", len(byQuery), err)
	}
	if _, err := svc.List(ListFilter{SortBy: "type"}); err != nil {
		t.Errorf("List(sort=type) error = %v", err)
	}
	if _, err := svc.List(ListFilter{SortBy: "address"}); err != nil {
		t.Errorf("List(sort=address) error = %v", err)
	}

	// Граничные случаи DeleteCompanies.
	if _, delErr := svc.DeleteCompanies([]string{"   "}); !errors.Is(delErr, domain.ErrInvalidInput) {
		t.Errorf("DeleteCompanies(empty) error = %v, want ErrInvalidInput", delErr)
	}
	if removed, delErr := svc.DeleteCompanies([]string{"ООО Несуществующее"}); delErr != nil || removed != 0 {
		t.Errorf("DeleteCompanies(non-existent) = (%d, %v), want (0, nil)", removed, delErr)
	}

	// Граничные случаи UpdateAddressesByType.
	if _, addrErr := svc.UpdateAddressesByType(domain.ConsumerUnknown, "ул. А"); !errors.Is(addrErr, domain.ErrInvalidInput) {
		t.Errorf("UpdateAddressesByType(unknown) error = %v, want ErrInvalidInput", addrErr)
	}
	if _, addrErr := svc.UpdateAddressesByType(domain.ConsumerLegal, "   "); !errors.Is(addrErr, domain.ErrInvalidInput) {
		t.Errorf("UpdateAddressesByType(empty addr) error = %v, want ErrInvalidInput", addrErr)
	}
}

func TestAuthServiceEdgeCases(t *testing.T) {
	userRepo := &memRepo[domain.User]{}
	sessions := security.NewSessionManager(time.Minute)
	auth := NewAuthService(userRepo, stubHasher{}, sessions)

	// Идемпотентность EnsureDefaultAdmin.
	if err := auth.EnsureDefaultAdmin("admin", "pass123"); err != nil {
		t.Fatalf("first EnsureDefaultAdmin() error = %v", err)
	}
	if err := auth.EnsureDefaultAdmin("admin2", "pass123"); err != nil {
		t.Fatalf("second EnsureDefaultAdmin() error = %v", err)
	}
	if all, _ := userRepo.GetAll(); len(all) != 1 {
		t.Fatalf("expected 1 user after repeated EnsureDefaultAdmin, got %d", len(all))
	}

	// Невалидная регистрация.
	if _, err := auth.Register("   ", "pass", domain.RoleOperator); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("Register(empty login) error = %v, want ErrInvalidInput", err)
	}
	if _, err := auth.Register("user1", "pass", domain.Role("guest")); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("Register(invalid role) error = %v, want ErrInvalidInput", err)
	}

	// Невалидный логин.
	if _, _, err := auth.Login("", ""); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("Login(empty) error = %v, want ErrUnauthorized", err)
	}
	if _, _, err := auth.Login("unknown", "pass"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("Login(unknown) error = %v, want ErrUnauthorized", err)
	}

	// Граничные случаи ChangePassword.
	_, admin, _ := auth.Login("admin", "pass123")
	if err := auth.ChangePassword("missing-id", "pass123", "newpass"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("ChangePassword(missing) error = %v, want ErrNotFound", err)
	}
	if err := auth.ChangePassword(admin.ID, "wrong-old", "newpass"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("ChangePassword(wrong old) error = %v, want ErrUnauthorized", err)
	}
	if err := auth.ChangePassword(admin.ID, "pass123", ""); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("ChangePassword(empty new) error = %v, want ErrInvalidInput", err)
	}
}
