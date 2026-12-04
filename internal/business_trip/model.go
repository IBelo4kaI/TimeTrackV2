package businesstrip

import (
	"strings"
	"time"
	"unicode/utf8"

	repo "timetrack/internal/adapter/mysql/sqlc"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
)

type Request struct {
	UserID      string `json:"userId"`
	StartDate   string `json:"startDate"`
	EndDate     string `json:"endDate"`
	Destination string `json:"destination"`
	Purpose     string `json:"purpose"`
	Comment     string `json:"comment"`
}

type Employee struct {
	UserID   string `json:"userId"`
	FullName string `json:"fullName"`
}

type ListItem struct {
	repo.BusinessTrip
	Employee Employee `json:"employee"`
}

type ListResponse struct {
	EmployeesLoaded bool       `json:"employeesLoaded"`
	Trips           []ListItem `json:"trips"`
	Employees       []Employee `json:"employees"`
}

func (r *Request) validate() (time.Time, time.Time, error) {
	start, e1 := time.Parse("2006-01-02", r.StartDate)
	end, e2 := time.Parse("2006-01-02", r.EndDate)
	r.Destination = strings.TrimSpace(r.Destination)
	r.Purpose = strings.TrimSpace(r.Purpose)
	r.Comment = strings.TrimSpace(r.Comment)
	if _, err := uuid.Parse(r.UserID); err != nil {
		return start, end, fiber.NewError(400, "Некорректный сотрудник")
	}
	if e1 != nil || e2 != nil || start.Year() < 1000 || end.Year() > 9999 || start.After(end) {
		return start, end, fiber.NewError(400, "Некорректный период командировки. Используйте YYYY-MM-DD")
	}
	if r.Destination == "" || utf8.RuneCountInString(r.Destination) > 500 || r.Purpose == "" || len(r.Purpose) > 60000 || len(r.Comment) > 60000 {
		return start, end, fiber.NewError(400, "Укажите место назначения (до 500 символов) и цель; цель и комментарий — до 60000 байт")
	}
	return start, end, nil
}
