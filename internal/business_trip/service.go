package businesstrip

import (
	"context"
	"database/sql"
	"time"

	repo "timetrack/internal/adapter/mysql/sqlc"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
)

type Service struct {
	repo *repo.Queries
	db   *sql.DB
}

func NewService(q *repo.Queries, db *sql.DB) *Service { return &Service{repo: q, db: db} }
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
func (s *Service) Create(ctx context.Context, r Request) (repo.BusinessTrip, error) {
	start, end, err := r.validate()
	if err != nil {
		return repo.BusinessTrip{}, err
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
