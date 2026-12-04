package businesstrip

import (
	"timetrack/internal/adapter/permission"
	"timetrack/internal/middleware"
	"timetrack/internal/service"

	"github.com/gofiber/fiber/v3"
)

func SetupRoutes(router fiber.Router, s *Service, files *service.FileService, client *permission.Client, prefix string) {
	h := &Handler{service: s, files: files, permission: client, prefix: prefix}
	r := router.Group("/business-trip")
	require := func(action string) fiber.Handler {
		return middleware.Require(client, middleware.Params{Service: prefix, Entity: "business_trip", Action: action})
	}
	r.Post("/create", middleware.RequireFromBody(client, middleware.Params{Service: prefix, Entity: "business_trip", Action: "create"}), h.Create)
	r.Post("/:id/file", require("edit"), h.Upload)
	r.Get("/all/:year", middleware.Require(client, middleware.Params{Service: prefix, Entity: "business_trip", Action: "read", RequireAll: true}), h.ListAll)
	r.Get("/:userId/:year", require("read"), h.List)
	r.Get("/:id", require("read"), h.Get)
	r.Put("/:id", require("edit"), h.Update)
	r.Delete("/:id", require("delete"), h.Delete)
}
