package timesheetreminder

import (
	"timetrack/internal/middleware"
	"timetrack/internal/response"

	"github.com/gofiber/fiber/v3"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) Handler {
	return Handler{service: service}
}

// RunNow godoc
// POST /timesheet-reminder/run — ручной прогон проверки (см. Service.RunNow),
// не дожидаясь суточного тикера. Для проверки/на случай если нужно
// пересчитать раньше расписания.
func (h Handler) RunNow(c fiber.Ctx) error {
	results := h.service.RunNow(c.RequestCtx())

	sent := 0
	for _, r := range results {
		if r.Notified {
			sent++
		}
	}

	return response.Success(c, fiber.Map{
		"message": "Проверка выполнена",
		"sent":    sent,
		"results": results,
	})
}

func (h Handler) RunApprovalNow(c fiber.Ctx) error {
	results, err := h.service.RunApprovalNow(c.RequestCtx(), c.Cookies(middleware.SessionCookieName))
	if err != nil {
		h.service.logger.Error("timesheet approval reminder: manual check failed", "err", err)
		return response.Error(c, fiber.StatusServiceUnavailable, fiber.NewError(fiber.StatusServiceUnavailable, "Не удалось завершить проверку табелей: проверьте доступность справочника и базы данных"))
	}
	sent, failed := 0, 0
	for _, result := range results {
		if result.Notified {
			sent++
		}
		if result.Error != "" {
			failed++
		}
	}
	return response.Success(c, fiber.Map{"message": "Проверка выполнена", "sent": sent, "failed": failed, "results": results})
}
