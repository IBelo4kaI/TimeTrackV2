package businesstrip

import (
	"database/sql"
	"errors"
	"strconv"
	"strings"

	repo "timetrack/internal/adapter/mysql/sqlc"
	"timetrack/internal/adapter/permission"
	"timetrack/internal/middleware"
	"timetrack/internal/response"
	"timetrack/internal/service"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
)

type Handler struct {
	service    *Service
	files      *service.FileService
	permission *permission.Client
	prefix     string
}

func fail(c fiber.Ctx, err error) error {
	var fe *fiber.Error
	if errors.Is(err, sql.ErrNoRows) {
		return response.Error(c, 404, errors.New("Командировка не найдена"))
	}
	if errors.As(err, &fe) {
		return response.Error(c, fe.Code, err)
	}
	return response.ServerError(c)
}
func (h *Handler) access(c fiber.Ctx, action string) (repo.BusinessTrip, error) {
	if _, err := uuid.Parse(c.Params("id")); err != nil {
		return repo.BusinessTrip{}, fiber.ErrBadRequest
	}
	trip, err := h.service.Get(c.RequestCtx(), c.Params("id"))
	if err != nil {
		return trip, err
	}
	caller, _ := c.Locals("user_id").(string)
	if caller == "" || !middleware.RequireOwnerOrAll(c, h.permission, middleware.Params{Service: h.prefix, Entity: "business_trip", Action: action}, caller, trip.UserID) {
		return trip, fiber.ErrForbidden
	}
	return trip, nil
}
func (h *Handler) List(c fiber.Ctx) error {
	year, err := strconv.Atoi(c.Params("year"))
	if err != nil || year < 1000 || year > 9999 {
		return response.BadRequest(c)
	}
	if _, err := uuid.Parse(c.Params("userId")); err != nil {
		return response.BadRequest(c)
	}
	trips, err := h.service.List(c.RequestCtx(), c.Params("userId"), year)
	if err != nil {
		return fail(c, err)
	}
	c.Set("Cache-Control", "no-store")
	return response.Success(c, trips)
}
func (h *Handler) ListAll(c fiber.Ctx) error {
	year, err := strconv.Atoi(c.Params("year"))
	if err != nil || year < 1000 || year > 9999 {
		return response.BadRequest(c)
	}
	userID := c.Query("userId")
	if userID != "" {
		if _, err := uuid.Parse(userID); err != nil {
			return response.BadRequest(c)
		}
	}
	result, err := h.service.ListAll(c.RequestCtx(), userID, year, c.Cookies(middleware.SessionCookieName))
	if err != nil {
		return fail(c, err)
	}
	c.Set("Cache-Control", "no-store")
	return response.Success(c, result)
}

func (h *Handler) Get(c fiber.Ctx) error {
	trip, err := h.access(c, "read")
	if err != nil {
		return fail(c, err)
	}
	c.Set("Cache-Control", "no-store")
	return response.Success(c, trip)
}
func (h *Handler) requireCreate(c fiber.Ctx) error {
	var r Request
	if err := c.Bind().Body(&r); err != nil {
		return response.BadRequest(c)
	}
	token := c.Cookies(middleware.SessionCookieName)
	if token == "" {
		return fiber.ErrUnauthorized
	}
	access, err := h.permission.Validate(c.RequestCtx(), &permission.PermissionRequest{
		SessionToken: token, Service: h.prefix, Entity: "business_trip", Action: "create", UserId: &r.UserID,
	})
	if err != nil {
		if errors.Is(err, permission.ErrUnauthenticated) {
			return fiber.ErrUnauthorized
		}
		return fiber.ErrForbidden
	}
	if !access.IsAccess {
		return response.Error(c, 403, errors.New("Нет права на создание командировки для выбранного сотрудника"))
	}
	if strings.TrimSpace(access.UserId) == "" {
		return fiber.ErrUnauthorized
	}
	c.Locals("user_id", access.UserId)
	return c.Next()
}

func (h *Handler) Create(c fiber.Ctx) error {
	var r Request
	if err := c.Bind().Body(&r); err != nil {
		return response.BadRequest(c)
	}
	caller, _ := c.Locals("user_id").(string)
	if r.UserID == "" {
		r.UserID = caller
	}
	trip, err := h.service.Create(c.RequestCtx(), r, caller, c.Cookies(middleware.SessionCookieName))
	if err != nil {
		return fail(c, err)
	}
	return response.JSON(c, 201, trip)
}
func (h *Handler) Update(c fiber.Ctx) error {
	trip, err := h.access(c, "edit")
	if err != nil {
		return fail(c, err)
	}
	var r Request
	if err := c.Bind().Body(&r); err != nil {
		return response.BadRequest(c)
	}
	if r.UserID != "" && r.UserID != trip.UserID {
		return response.BadRequest(c)
	}
	r.UserID = trip.UserID
	updated, err := h.service.Update(c.RequestCtx(), trip.ID, r)
	if err != nil {
		return fail(c, err)
	}
	return response.Success(c, updated)
}
func (h *Handler) Delete(c fiber.Ctx) error {
	trip, err := h.access(c, "delete")
	if err != nil {
		return fail(c, err)
	}
	if err := h.service.Delete(c.RequestCtx(), trip.ID); err != nil {
		return fail(c, err)
	}
	return response.Deleted(c)
}
func (h *Handler) Upload(c fiber.Ctx) error {
	trip, err := h.access(c, "edit")
	if err != nil {
		return fail(c, err)
	}
	file, err := c.FormFile("file")
	if err != nil {
		return response.BadRequest(c)
	}
	caller, _ := c.Locals("user_id").(string)
	f, err := h.files.Upload(c.RequestCtx(), service.UploadFileParams{File: file, EntityType: "business_trip", EntityID: trip.ID, UploaderID: caller})
	if err != nil {
		return fail(c, err)
	}
	return response.JSON(c, 201, fiber.Map{"id": f.ID, "originalName": f.OriginalName, "mimeType": f.MimeType, "fileType": f.FileType, "sizeBytes": f.SizeBytes})
}
