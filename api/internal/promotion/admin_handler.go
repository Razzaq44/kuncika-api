package promotion

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"go-rent/api/internal/platform"
)

type AdminHandler struct {
	service *AdminService
}

func NewAdminHandler(service *AdminService) *AdminHandler {
	return &AdminHandler{service: service}
}

func (h *AdminHandler) RegisterRoutes(authed *gin.RouterGroup, writeLimit gin.HandlerFunc) {
	admin := authed.Group("/admin")
	admin.GET("/promotions", platform.RequireAny("promotion.manage", "voucher.manage"), h.list)
	admin.GET("/promotions/cars", platform.RequireAny("promotion.manage", "voucher.manage"), h.cars)
	admin.POST("/promotions", platform.RequireAny("promotion.manage", "voucher.manage"), writeLimit, h.create)
	admin.POST("/promotions/delete", platform.RequireAny("promotion.manage", "voucher.manage"), writeLimit, h.deleteMany)
	admin.GET("/promotions/:id", platform.RequireAny("promotion.manage", "voucher.manage"), h.get)
	admin.PUT("/promotions/:id", platform.RequireAny("promotion.manage", "voucher.manage"), writeLimit, h.replace)
	admin.PATCH("/promotions/:id", platform.RequireAny("promotion.manage", "voucher.manage"), writeLimit, h.setStatus)
	admin.DELETE("/promotions/:id", platform.RequireAny("promotion.manage", "voucher.manage"), writeLimit, h.deleteOne)
	admin.PUT("/promotions/:id/banner", platform.RequireAny("promotion.manage", "voucher.manage"), writeLimit, h.setBanner)
	admin.POST("/promotions/:id/banner/image", platform.RequireAny("promotion.manage", "voucher.manage"), writeLimit, h.uploadImage)
	admin.DELETE("/promotions/:id/banner/image", platform.RequireAny("promotion.manage", "voucher.manage"), writeLimit, h.deleteImage)
	admin.DELETE("/promotions/:id/banner", platform.RequireAny("promotion.manage", "voucher.manage"), writeLimit, h.deleteBanner)
}

func (h *AdminHandler) RegisterPublicRoutes(public *gin.RouterGroup) {
	public.GET("/storefront", h.storefront)
}

func (h *AdminHandler) storefront(c *gin.Context) {
	banners, err := h.service.Banners(c.Request.Context())
	platform.Respond(c, http.StatusOK, gin.H{"banners": banners}, err)
}

func (h *AdminHandler) list(c *gin.Context) {
	var query AdminListQuery
	if !platform.BindQuery(c, &query) {
		return
	}
	kinds := kindsOf(c)
	if query.Kind != nil {
		wantsVouchers := *query.Kind == "voucher"
		if (wantsVouchers && !kinds.Vouchers) || (!wantsVouchers && !kinds.Promotions) {
			platform.Fail(c, platform.ErrForbidden)
			return
		}
		kinds = Kinds{Promotions: !wantsVouchers, Vouchers: wantsVouchers}
	}
	list, total, err := h.service.List(c.Request.Context(), query, kinds)
	platform.RespondPage(c, list, query.Page, query.PerPage, total, err)
}

func (h *AdminHandler) create(c *gin.Context) {
	var input AdminInput
	if !platform.BindJSON(c, &input) {
		return
	}
	if !h.may(c, hasCode(input.Code)) {
		return
	}
	item, err := h.service.Create(c.Request.Context(), input)
	platform.Respond(c, http.StatusCreated, item, err)
}

func (h *AdminHandler) get(c *gin.Context) {
	id, ok := platform.PathID(c, "id")
	if !ok {
		return
	}
	if _, ok := h.guard(c, id); !ok {
		return
	}
	item, err := h.service.Get(c.Request.Context(), id)
	platform.Respond(c, http.StatusOK, item, err)
}

func (h *AdminHandler) replace(c *gin.Context) {
	id, ok := platform.PathID(c, "id")
	if !ok {
		return
	}
	existing, ok := h.guard(c, id)
	if !ok {
		return
	}
	var input AdminInput
	if !platform.BindJSON(c, &input) {
		return
	}
	if hasCode(input.Code) != existing {
		message := "a promotion has no code; vouchers are managed apart"
		if existing {
			message = "a voucher keeps its code"
		}
		platform.Fail(c, platform.InvalidRequest(gin.H{"code": message}))
		return
	}
	item, err := h.service.Replace(c.Request.Context(), id, input)
	platform.Respond(c, http.StatusOK, item, err)
}

func (h *AdminHandler) setBanner(c *gin.Context) {
	id, ok := platform.PathID(c, "id")
	if !ok {
		return
	}
	if _, ok := h.guard(c, id); !ok {
		return
	}
	var input BannerInput
	if !platform.BindJSON(c, &input) {
		return
	}
	item, err := h.service.SetBanner(c.Request.Context(), id, input)
	platform.Respond(c, http.StatusOK, item, err)
}

func (h *AdminHandler) setStatus(c *gin.Context) {
	id, ok := platform.PathID(c, "id")
	if !ok {
		return
	}
	if _, ok := h.guard(c, id); !ok {
		return
	}
	var input BannerStatus
	if !platform.BindJSON(c, &input) {
		return
	}
	item, err := h.service.SetStatus(c.Request.Context(), id, input.Status)
	platform.Respond(c, http.StatusOK, item, err)
}

func (h *AdminHandler) uploadImage(c *gin.Context) {
	id, ok := platform.PathID(c, "id")
	if !ok {
		return
	}
	if _, ok := h.guard(c, id); !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBannerImageBytes+multipartOverheadBytes)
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
	data, err := io.ReadAll(io.LimitReader(file, maxBannerImageBytes+1))
	if err != nil {
		platform.Fail(c, platform.InvalidRequest(gin.H{"file": "could not be read"}))
		return
	}
	item, err := h.service.UploadBannerImage(c.Request.Context(), id, data)
	platform.Respond(c, http.StatusOK, item, err)
}

func (h *AdminHandler) deleteImage(c *gin.Context) {
	id, ok := platform.PathID(c, "id")
	if !ok {
		return
	}
	if _, ok := h.guard(c, id); !ok {
		return
	}
	platform.RespondEmpty(c, h.service.DeleteBannerImage(c.Request.Context(), id))
}

func (h *AdminHandler) deleteBanner(c *gin.Context) {
	id, ok := platform.PathID(c, "id")
	if !ok {
		return
	}
	if _, ok := h.guard(c, id); !ok {
		return
	}
	platform.RespondEmpty(c, h.service.DeleteBanner(c.Request.Context(), id))
}

func (h *AdminHandler) deleteOne(c *gin.Context) {
	id, ok := platform.PathID(c, "id")
	if !ok {
		return
	}
	if _, ok := h.guard(c, id); !ok {
		return
	}
	platform.RespondEmpty(c, h.service.DeleteOne(c.Request.Context(), id, kindsOf(c)))
}

func (h *AdminHandler) deleteMany(c *gin.Context) {
	var input DeleteInput
	if !platform.BindJSON(c, &input) {
		return
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(input.IDs))
	for _, raw := range input.IDs {
		id, ok := platform.ParsePublicID(raw)
		if !ok {
			platform.Fail(c, platform.InvalidRequest(gin.H{"ids": "every id must be a promotion id"}))
			return
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	result, err := h.service.DeleteMany(c.Request.Context(), ids, kindsOf(c))
	platform.Respond(c, http.StatusOK, result, err)
}

type CarSearch struct {
	Query *string `form:"q" binding:"omitempty,max=100"`
}

func (h *AdminHandler) cars(c *gin.Context) {
	var query CarSearch
	if !platform.BindQuery(c, &query) {
		return
	}
	if query.Query != nil && strings.TrimSpace(*query.Query) == "" {
		query.Query = nil
	}
	list, err := h.service.SearchCars(c.Request.Context(), query.Query)
	platform.Respond(c, http.StatusOK, list, err)
}

func kindsOf(c *gin.Context) Kinds {
	role := platform.CurrentUser(c).Role
	return Kinds{Promotions: platform.HasPermission(role, "promotion.manage"), Vouchers: platform.HasPermission(role, "voucher.manage")}
}

func hasCode(code *string) bool {
	return code != nil && strings.TrimSpace(*code) != ""
}

func (h *AdminHandler) may(c *gin.Context, voucher bool) bool {
	kinds := kindsOf(c)
	if (voucher && kinds.Vouchers) || (!voucher && kinds.Promotions) {
		return true
	}
	platform.Fail(c, platform.ErrForbidden)
	return false
}

func (h *AdminHandler) guard(c *gin.Context, id string) (bool, bool) {
	voucher, err := h.service.HasCode(c.Request.Context(), id)
	if err != nil {
		platform.Fail(c, err)
		return false, false
	}
	return voucher, h.may(c, voucher)
}
