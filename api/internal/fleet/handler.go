package fleet

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"go-rent/api/internal/platform"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) RegisterRoutes(authed *gin.RouterGroup) {
	admin := authed.Group("/admin")

	admin.GET("/cars", platform.Require("car.read"), h.listCars)
	admin.POST("/cars", platform.Require("car.write"), h.createCar)
	admin.POST("/cars/delete", platform.Require("car.write"), h.deleteCars)
	admin.GET("/cars/:id", platform.Require("car.read"), h.getCar)
	admin.PATCH("/cars/:id", platform.Require("car.write"), h.updateCar)
	admin.DELETE("/cars/:id", platform.Require("car.write"), h.deleteCar)
	admin.POST("/cars/:id/photos", platform.Require("car.write"), h.addPhoto)
	admin.DELETE("/cars/:id/photos/:photo_id", platform.Require("car.write"), h.deletePhoto)
	admin.GET("/cars/:id/maintenance", platform.Require("car.read"), h.listMaintenance)
	admin.POST("/cars/:id/maintenance", platform.Require("maintenance.write"), h.createMaintenance)
	admin.DELETE("/cars/:id/maintenance/:block_id", platform.Require("maintenance.write"), h.deleteMaintenance)

	admin.GET("/drivers", platform.Require("driver.read"), h.listDrivers)
	admin.POST("/drivers", platform.Require("driver.write"), h.createDriver)
	admin.POST("/drivers/delete", platform.Require("driver.write"), h.deleteDrivers)
	admin.GET("/drivers/:id", platform.Require("driver.read"), h.getDriver)
	admin.PATCH("/drivers/:id", platform.Require("driver.write"), h.updateDriver)
	admin.DELETE("/drivers/:id", platform.Require("driver.write"), h.deleteDriver)
	admin.GET("/drivers/:id/documents/:kind", platform.Require("driver.read"), h.getDriverDocument)
	admin.PUT("/drivers/:id/documents/:kind", platform.Require("driver.write"), h.putDriverDocument)
	admin.GET("/drivers/:id/blocks", platform.Require("driver.read"), h.listDriverBlocks)
	admin.POST("/drivers/:id/blocks", platform.Require("driver_block.write"), h.createDriverBlock)
	admin.DELETE("/drivers/:id/blocks/:block_id", platform.Require("driver_block.write"), h.deleteDriverBlock)
}

func (h *Handler) listCars(c *gin.Context) {
	var query CarListQuery
	if !bindQuery(c, &query) {
		return
	}
	cars, total, err := h.service.ListCars(c.Request.Context(), query)
	respondPage(c, cars, query.Page, query.PerPage, total, err)
}

func (h *Handler) createCar(c *gin.Context) {
	var input CreateCarInput
	if !bindJSON(c, &input) {
		return
	}
	car, err := h.service.CreateCar(c.Request.Context(), input)
	respond(c, http.StatusCreated, car, err)
}

func (h *Handler) getCar(c *gin.Context) {
	id, ok := h.carPathID(c)
	if !ok {
		return
	}
	detail, err := h.service.GetCar(c.Request.Context(), id)
	respond(c, http.StatusOK, detail, err)
}

func (h *Handler) updateCar(c *gin.Context) {
	id, ok := h.carPathID(c)
	if !ok {
		return
	}
	var input UpdateCarInput
	if !bindJSON(c, &input) {
		return
	}
	car, err := h.service.UpdateCar(c.Request.Context(), id, input)
	respond(c, http.StatusOK, car, err)
}

func (h *Handler) addPhoto(c *gin.Context) {
	id, ok := h.carPathID(c)
	if !ok {
		return
	}
	if strings.HasPrefix(c.ContentType(), "multipart/") {
		h.uploadPhoto(c, id)
		return
	}
	var input PhotoInput
	if !bindJSON(c, &input) {
		return
	}
	photo, err := h.service.AddPhoto(c.Request.Context(), id, input)
	respond(c, http.StatusCreated, photo, err)
}

func (h *Handler) deletePhoto(c *gin.Context) {
	carID, ok := h.carPathID(c)
	if !ok {
		return
	}
	photoID, ok := pathID(c, "photo_id")
	if !ok {
		return
	}
	respondEmpty(c, h.service.DeletePhoto(c.Request.Context(), carID, photoID))
}

func (h *Handler) listMaintenance(c *gin.Context) {
	id, ok := h.carPathID(c)
	if !ok {
		return
	}
	blocks, err := h.service.ListMaintenance(c.Request.Context(), id)
	respond(c, http.StatusOK, blocks, err)
}

func (h *Handler) createMaintenance(c *gin.Context) {
	id, ok := h.carPathID(c)
	if !ok {
		return
	}
	var input BlockInput
	if !bindJSON(c, &input) {
		return
	}
	block, err := h.service.CreateMaintenance(c.Request.Context(), id, input)
	respond(c, http.StatusCreated, block, err)
}

func (h *Handler) deleteMaintenance(c *gin.Context) {
	carID, ok := h.carPathID(c)
	if !ok {
		return
	}
	blockID, ok := pathID(c, "block_id")
	if !ok {
		return
	}
	respondEmpty(c, h.service.DeleteMaintenance(c.Request.Context(), carID, blockID))
}

func (h *Handler) listDrivers(c *gin.Context) {
	var query DriverListQuery
	if !bindQuery(c, &query) {
		return
	}
	drivers, total, err := h.service.ListDrivers(c.Request.Context(), query)
	respondPage(c, drivers, query.Page, query.PerPage, total, err)
}

func (h *Handler) createDriver(c *gin.Context) {
	var input CreateDriverInput
	if !bindJSON(c, &input) {
		return
	}
	driver, err := h.service.CreateDriver(c.Request.Context(), input)
	respond(c, http.StatusCreated, driver, err)
}

func (h *Handler) updateDriver(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var input UpdateDriverInput
	if !bindJSON(c, &input) {
		return
	}
	driver, err := h.service.UpdateDriver(c.Request.Context(), id, input)
	respond(c, http.StatusOK, driver, err)
}

func (h *Handler) listDriverBlocks(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	blocks, err := h.service.ListDriverBlocks(c.Request.Context(), id)
	respond(c, http.StatusOK, blocks, err)
}

func (h *Handler) createDriverBlock(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var input BlockInput
	if !bindJSON(c, &input) {
		return
	}
	block, err := h.service.CreateDriverBlock(c.Request.Context(), id, input)
	respond(c, http.StatusCreated, block, err)
}

func (h *Handler) deleteDriverBlock(c *gin.Context) {
	driverID, ok := pathID(c, "id")
	if !ok {
		return
	}
	blockID, ok := pathID(c, "block_id")
	if !ok {
		return
	}
	respondEmpty(c, h.service.DeleteDriverBlock(c.Request.Context(), driverID, blockID))
}

func bindJSON(c *gin.Context, target any) bool {
	if err := c.ShouldBindJSON(target); err != nil {
		platform.Fail(c, platform.BindError(err))
		return false
	}
	return true
}

func bindQuery(c *gin.Context, target any) bool {
	if err := c.ShouldBindQuery(target); err != nil {
		platform.Fail(c, platform.BindError(err))
		return false
	}
	return true
}

func pathID(c *gin.Context, name string) (string, bool) {
	id, ok := platform.ParsePublicID(c.Param(name))
	if !ok {
		platform.Fail(c, platform.ErrNotFound)
		return "", false
	}
	return id, true
}

func respond(c *gin.Context, status int, data any, err error) {
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, status, data)
}

func respondPage(c *gin.Context, data any, page, perPage, total int, err error) {
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.Page(c, data, page, perPage, total)
}

func respondEmpty(c *gin.Context, err error) {
	if err != nil {
		platform.Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) uploadPhoto(c *gin.Context, carID string) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxPhotoBytes+multipartOverheadBytes)
	file, _, err := c.Request.FormFile("file")
	if err != nil {
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge), strings.Contains(err.Error(), "request body too large"):
			platform.Fail(c, errFileTooLarge)
		case errors.Is(err, http.ErrMissingFile):
			platform.Fail(c, platform.InvalidRequest(gin.H{"file": "required"}))
		default:
			platform.Fail(c, platform.InvalidRequest(gin.H{"body": "invalid multipart form"}))
		}
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maxPhotoBytes+1))
	if err != nil {
		platform.Fail(c, platform.InvalidRequest(gin.H{"file": "could not be read"}))
		return
	}

	var position *int
	if raw := c.Request.FormValue("position"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			platform.Fail(c, platform.InvalidRequest(gin.H{"position": "must be an integer"}))
			return
		}
		position = &parsed
	}

	photo, err := h.service.UploadPhoto(c.Request.Context(), carID, data, position)
	respond(c, http.StatusCreated, photo, err)
}

func (h *Handler) carPathID(c *gin.Context) (string, bool) {
	if id, ok := platform.ParsePublicID(c.Param("id")); ok {
		return id, true
	}
	id, err := h.service.CarIDBySlug(c.Request.Context(), c.Param("id"))
	if err != nil {
		platform.Fail(c, err)
		return "", false
	}
	return id, true
}

type deleteCarsInput struct {
	IDs []string `json:"ids" binding:"required,min=1,max=100"`
}

func (h *Handler) deleteCars(c *gin.Context) {
	var input deleteCarsInput
	if !bindJSON(c, &input) {
		return
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(input.IDs))
	for _, raw := range input.IDs {
		id, ok := platform.ParsePublicID(raw)
		if !ok {
			platform.Fail(c, platform.InvalidRequest(gin.H{"ids": "every id must be a car id"}))
			return
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	result, err := h.service.DeleteCars(c.Request.Context(), ids)
	respond(c, http.StatusOK, result, err)
}

func (h *Handler) deleteCar(c *gin.Context) {
	id, ok := h.carPathID(c)
	if !ok {
		return
	}
	if err := h.service.DeleteCar(c.Request.Context(), id); err != nil {
		platform.Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) getDriver(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	driver, err := h.service.GetDriver(c.Request.Context(), id)
	respond(c, http.StatusOK, driver, err)
}

func (h *Handler) deleteDrivers(c *gin.Context) {
	var input deleteCarsInput
	if !bindJSON(c, &input) {
		return
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(input.IDs))
	for _, raw := range input.IDs {
		id, ok := platform.ParsePublicID(raw)
		if !ok {
			platform.Fail(c, platform.InvalidRequest(gin.H{"ids": "every id must be a driver id"}))
			return
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	result, err := h.service.DeleteDrivers(c.Request.Context(), ids)
	respond(c, http.StatusOK, result, err)
}

func (h *Handler) deleteDriver(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	respondEmpty(c, h.service.DeleteDriver(c.Request.Context(), id))
}

func (h *Handler) putDriverDocument(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxPhotoBytes+multipartOverheadBytes)
	file, _, err := c.Request.FormFile("file")
	if err != nil {
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge), strings.Contains(err.Error(), "request body too large"):
			platform.Fail(c, errFileTooLarge)
		case errors.Is(err, http.ErrMissingFile):
			platform.Fail(c, platform.InvalidRequest(gin.H{"file": "required"}))
		default:
			platform.Fail(c, platform.InvalidRequest(gin.H{"body": "invalid multipart form"}))
		}
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxPhotoBytes+1))
	if err != nil {
		platform.Fail(c, platform.InvalidRequest(gin.H{"file": "could not be read"}))
		return
	}
	driver, err := h.service.UploadDriverDocument(c.Request.Context(), id, c.Param("kind"), data)
	respond(c, http.StatusOK, driver, err)
}

func (h *Handler) getDriverDocument(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	data, contentType, err := h.service.DriverDocument(c.Request.Context(), id, c.Param("kind"))
	if err != nil {
		platform.Fail(c, err)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, contentType, data)
}
