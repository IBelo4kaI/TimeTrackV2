package businesstrip

import (
	"context"
	"database/sql"
	"log/slog"
	"sort"
	"time"

	repo "timetrack/internal/adapter/mysql/sqlc"
	"timetrack/internal/adapter/reference"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
)

type Service struct {
	repo      *repo.Queries
	db        *sql.DB
	directory *reference.DepartmentScopeResolver
}

func NewService(q *repo.Queries, db *sql.DB, directory *reference.DepartmentScopeResolver) *Service {
	return &Service{repo: q, db: db, directory: directory}
}
func (s *Service) Get(ctx context.Context, id string) (repo.BusinessTrip, error) {
	return s.repo.GetBusinessTrip(ctx, id)
}
func (s *Service) List(ctx context.Context, userID string, year int) ([]repo.BusinessTrip, error) {
	items, err := s.repo.ListBusinessTripsForPeriod(ctx, repo.ListBusinessTripsForPeriodParams{UserID: userID, PeriodStart: time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC), PeriodEnd: time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC)})
	if items == nil {
		items = []repo.BusinessTrip{}
	}
	return items, err
}
func (s *Service) ListAll(ctx context.Context, userID string, year int, sessionToken string) (*ListResponse, error) {
	trips, err := s.repo.ListAllBusinessTripsForPeriod(ctx, repo.ListAllBusinessTripsForPeriodParams{
		UserID:      userID,
		PeriodStart: time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC),
		PeriodEnd:   time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		return nil, err
	}
	directory, err := s.directory.Employees(ctx, sessionToken)
	employeesLoaded := err == nil
	if err != nil {
		slog.ErrorContext(ctx, "Не удалось загрузить справочник сотрудников для списка командировок", "error", err)
		directory = nil
	}
	employees := make(map[string]Employee, len(directory))
	for id, person := range directory {
		employees[id] = Employee{UserID: id, FullName: person.FullName}
	}
	result := &ListResponse{EmployeesLoaded: employeesLoaded, Trips: make([]ListItem, 0, len(trips)), Employees: make([]Employee, 0, len(employees))}
	for _, trip := range trips {
		person, ok := employees[trip.UserID]
		if !ok || person.FullName == "" {
			person = Employee{UserID: trip.UserID}
			if employeesLoaded {
				employees[trip.UserID] = person
			}
		}
		result.Trips = append(result.Trips, ListItem{BusinessTrip: trip, Employee: person})
	}
	for _, person := range employees {
		result.Employees = append(result.Employees, person)
	}
	sort.Slice(result.Employees, func(i, j int) bool {
		if result.Employees[i].FullName == result.Employees[j].FullName {
			return result.Employees[i].UserID < result.Employees[j].UserID
		}
		return result.Employees[i].FullName < result.Employees[j].FullName
	})
	return result, nil
}

func (s *Service) Create(ctx context.Context, r Request, actorID, sessionToken string) (repo.BusinessTrip, error) {
	start, end, err := r.validate()
	if err != nil {
		return repo.BusinessTrip{}, err
	}
	if r.UserID != actorID {
		employees, err := s.directory.Employees(ctx, sessionToken)
		if err != nil {
			slog.ErrorContext(ctx, "Не удалось проверить сотрудника при создании командировки", "error", err)
			return repo.BusinessTrip{}, fiber.NewError(503, "Справочник сотрудников недоступен. Создание командировки за другого сотрудника временно невозможно")
		}
		if _, exists := employees[r.UserID]; !exists {
			return repo.BusinessTrip{}, fiber.NewError(400, "Выбранный сотрудник не найден в справочнике")
		}
	}
	id := uuid.NewString()
	err = s.repo.CreateBusinessTrip(ctx, repo.CreateBusinessTripParams{ID: id, UserID: r.UserID, StartDate: start, EndDate: end, Destination: r.Destination, Purpose: r.Purpose, Comment: r.Comment})
	if err != nil {
		return repo.BusinessTrip{}, err
	}
	return s.Get(ctx, id)
}
func (s *Service) Update(ctx context.Context, id string, r Request) (repo.BusinessTrip, error) {
	start, end, err := r.validate()
	if err != nil {
		return repo.BusinessTrip{}, err
	}
	err = s.repo.UpdateBusinessTrip(ctx, repo.UpdateBusinessTripParams{ID: id, StartDate: start, EndDate: end, Destination: r.Destination, Purpose: r.Purpose, Comment: r.Comment})
	if err != nil {
		return repo.BusinessTrip{}, err
	}
	return s.Get(ctx, id)
}
func (s *Service) Delete(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := s.repo.WithTx(tx)
	if _, err = q.LockBusinessTrip(ctx, id); err != nil {
		return err
	}
	files, err := q.ListFilesByEntity(ctx, repo.ListFilesByEntityParams{EntityType: "business_trip", EntityID: id})
	if err != nil {
		return err
	}
	if len(files) > 0 {
		return fiber.NewError(409, "Сначала удалите прикреплённые файлы")
	}
	if err = q.DeleteBusinessTrip(ctx, id); err != nil {
		return err
	}
	return tx.Commit()
}
