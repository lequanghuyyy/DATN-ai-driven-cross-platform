package tiki

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type Handler struct {
	Config config.TikiConfig
	Repo   *Repository
	Client *Client
	Orders *OrderWorker
}

func (h Handler) Status(w http.ResponseWriter, req *http.Request) {
	ctx, cancel := context.WithTimeout(req.Context(), 5*time.Second)
	defer cancel()
	id := req.URL.Query().Get("channel_id")
	if id != "" && !uuidPattern.MatchString(id) {
		httpjson.WriteError(w, 400, "TIKI_INVALID_CHANNEL", "Mã kênh Tiki không hợp lệ.")
		return
	}
	c, err := h.Repo.Status(ctx, id)
	if err != nil {
		h.fail(w, err)
		return
	}
	caps := h.capabilities(c)
	if h.Config.PriceWriteEnabled && h.Config.WriteEnabled {
		caps["price_write"] = Capability{State: "supported", Reason: "GUARDED_PRICE_WRITE"}
	}
	if h.Config.OrderImportEnabled {
		caps["order_import"] = Capability{State: "not_verified", Reason: "QUEUE_CONFIGURATION_AND_ORDER_READ_REQUIRED"}
		if c != nil {
			verified, err := h.Repo.orderImportVerified(ctx, c.ChannelID)
			if err != nil {
				h.fail(w, err)
				return
			}
			if c.Status == "connected" && verified {
				caps["order_import"] = Capability{State: "verified", Reason: "GUARDED_INBOUND_IMPORT"}
			}
		}
	}
	h.write(w, map[string]any{"enabled": h.Config.Enabled, "configured": h.Config.ClientID != "" && h.Config.ClientSecret != "" && h.Config.ExpectedSellerID != "" && len(h.Config.TokenEncryptionKey) == 32,
		"environment": "production", "connection": c, "capabilities": caps,
		"write_enabled": h.Config.WriteEnabled, "price_write_enabled": h.Config.PriceWriteEnabled, "product_write_enabled": h.Config.Enabled && h.Config.WriteEnabled && h.Config.ProductWriteEnabled, "inventory_write_enabled": h.Config.Enabled && h.Config.WriteEnabled && h.Config.InventoryWriteEnabled, "order_write_enabled": false,
		"order_import_enabled": h.Config.OrderImportEnabled, "queue_consume_enabled": h.Config.QueueConsumeEnabled})
}
func (h Handler) Connect(w http.ResponseWriter, req *http.Request) {
	actor, ok := h.admin(w, req)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 45*time.Second)
	defer cancel()
	c, err := h.Repo.Connect(ctx, h.Client, actor)
	if err != nil {
		h.fail(w, err)
		return
	}
	h.write(w, map[string]any{"connection": c, "capabilities": h.capabilities(c)})
}
func (h Handler) Verify(w http.ResponseWriter, req *http.Request) {
	actor, ok := h.admin(w, req)
	if !ok {
		return
	}
	id, ok := h.channel(w, req)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 60*time.Second)
	defer cancel()
	if err := h.Repo.Verify(ctx, id, h.Client, actor); err != nil {
		h.fail(w, err)
		return
	}
	h.write(w, map[string]string{"status": "verified"})
}
func (h Handler) Disconnect(w http.ResponseWriter, req *http.Request) {
	actor, ok := h.admin(w, req)
	if !ok {
		return
	}
	id, ok := h.channel(w, req)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 10*time.Second)
	defer cancel()
	if err := h.Repo.Disconnect(ctx, id, actor); err != nil {
		h.fail(w, err)
		return
	}
	h.write(w, map[string]string{"status": "disconnected"})
}
func (h Handler) Catalog(w http.ResponseWriter, req *http.Request) {
	id, ok := h.channel(w, req)
	if !ok {
		return
	}
	page := 1
	if raw := req.URL.Query().Get("page"); raw != "" {
		var err error
		page, err = strconv.Atoi(raw)
		if err != nil || page < 1 || page > 200 {
			httpjson.WriteError(w, 400, "TIKI_INVALID_PAGE", "Trang danh mục phải từ 1 đến 200.")
			return
		}
	}
	ctx, cancel := context.WithTimeout(req.Context(), 60*time.Second)
	defer cancel()
	result, err := h.Repo.Catalog(ctx, id, h.Client, page)
	if err != nil {
		h.fail(w, err)
		return
	}
	h.write(w, map[string]any{"data": result.Data, "paging": result.Paging, "source": "tiki_live"})
}
func (h Handler) Product(w http.ResponseWriter, req *http.Request) {
	id, ok := h.channel(w, req)
	if !ok {
		return
	}
	product := chi.URLParam(req, "productId")
	if !numericID.MatchString(product) {
		httpjson.WriteError(w, 400, "TIKI_INVALID_PRODUCT", "Mã sản phẩm Tiki không hợp lệ.")
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 60*time.Second)
	defer cancel()
	result, err := h.Repo.Product(ctx, id, product, h.Client)
	if err != nil {
		h.fail(w, err)
		return
	}
	h.write(w, map[string]any{"data": result, "source": "tiki_live"})
}
func (h Handler) PreviewMappings(w http.ResponseWriter, req *http.Request) { h.mappings(w, req, false) }
func (h Handler) ImportMappings(w http.ResponseWriter, req *http.Request)  { h.mappings(w, req, true) }
func (h Handler) mappings(w http.ResponseWriter, req *http.Request, commit bool) {
	actor, ok := h.admin(w, req)
	if !ok {
		return
	}
	id, ok := h.channel(w, req)
	if !ok {
		return
	}
	var input struct {
		Fingerprint string `json:"fingerprint"`
	}
	if commit {
		decoder := json.NewDecoder(http.MaxBytesReader(w, req.Body, 1024))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || len(input.Fingerprint) != 64 || decoder.Decode(new(any)) != io.EOF {
			httpjson.WriteError(w, 400, "TIKI_INVALID_PREVIEW", "Cần xem trước và xác nhận liên kết SKU.")
			return
		}
	}
	ctx, cancel := context.WithTimeout(req.Context(), 2*time.Minute)
	defer cancel()
	report, err := h.Repo.Mappings(ctx, id, h.Client, input.Fingerprint, actor, commit)
	if err != nil {
		h.fail(w, err)
		return
	}
	h.write(w, report)
}
func (h Handler) admin(w http.ResponseWriter, req *http.Request) (string, bool) {
	p, ok := auth.PrincipalFromContext(req.Context())
	if !ok || p.ID == "" {
		httpjson.WriteError(w, 401, "AUTH_REQUIRED", "Cần đăng nhập.")
		return "", false
	}
	if p.Role != auth.RoleAdmin {
		httpjson.WriteError(w, 403, "FORBIDDEN", "Chỉ ADMIN được quản lý kết nối Tiki.")
		return "", false
	}
	return p.ID, true
}
func (h Handler) channel(w http.ResponseWriter, req *http.Request) (string, bool) {
	id := chi.URLParam(req, "channelId")
	if !uuidPattern.MatchString(id) {
		httpjson.WriteError(w, 400, "TIKI_INVALID_CHANNEL", "Mã kênh Tiki không hợp lệ.")
		return "", false
	}
	return id, true
}
func (h Handler) write(w http.ResponseWriter, value any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}
func (h Handler) fail(w http.ResponseWriter, err error) {
	status, code, message := http.StatusServiceUnavailable, "TIKI_UNAVAILABLE", "Không hoàn tất thao tác Tiki. Kiểm tra cấu hình máy chủ rồi thử lại."
	var apiErr *APIError
	switch {
	case errors.Is(err, ErrTenant):
		status, code, message = 409, "TIKI_SINGLE_SHOP_REQUIRED", "Tiki chỉ hỗ trợ deployment có đúng một cửa hàng Core; chưa có phân quyền tenant trong phiên đăng nhập."
	case errors.Is(err, ErrNotConnected):
		status, code, message = 409, "TIKI_NOT_CONNECTED", "Tiki chưa được bật, kết nối đã ngắt hoặc cấu hình ứng dụng đã thay đổi."
	case errors.Is(err, ErrPermission):
		status, code, message = 403, "TIKI_PERMISSION_DENIED", "Tiki từ chối truy cập API này. Kiểm tra quyền hoặc khả năng hỗ trợ API với Tiki; lỗi này không ngắt kết nối gian hàng."
	case errors.Is(err, ErrIdentity):
		status, code, message = 409, "TIKI_IDENTITY_MISMATCH", "Danh tính gian hàng hoặc SKU Tiki không khớp. Kiểm tra seller ID và quyền ứng dụng."
	case errors.Is(err, ErrConflict):
		status, code, message = 409, "TIKI_MAPPING_CONFLICT", "Preview đã hết hạn hoặc catalog, Core, mapping hay kết nối đã thay đổi. Cần xem trước lại trước khi xác nhận."
	case errors.Is(err, ErrInvalid):
		status, code, message = 502, "TIKI_INVALID_RESPONSE", "Dữ liệu Tiki chưa đầy đủ hoặc không đúng cấu trúc đã xác minh; thao tác đã bị chặn."
	case errors.Is(err, ErrBrandNotVerified):
		status, code, message = 409, "TIKI_BRAND_NOT_VERIFIED", "Chưa tìm thấy thương hiệu khớp chính xác với đầy đủ trạng thái và yêu cầu chứng từ trên Tiki. Kiểm tra lại thương hiệu của sản phẩm."
	case errors.Is(err, ErrIndividualCategory):
		status, code, message = 409, "TIKI_CATEGORY_INDIVIDUAL_NOT_ALLOWED", "Danh mục này chưa mở cho tài khoản nhà bán cá nhân. Hãy chọn danh mục khác phù hợp."
	case errors.As(err, &apiErr):
		status, code, message = 502, apiErr.Error(), "Tiki từ chối yêu cầu. Kiểm tra phương thức Basic của In-house App và kết nối ứng dụng trong Seller Center."
		if apiErr.Retryable {
			status = 503
			message = "Tiki đang giới hạn yêu cầu hoặc tạm thời lỗi. Thử lại sau."
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	httpjson.WriteError(w, status, code, message)
}

func (h Handler) capabilities(c *Connection) map[string]Capability {
	caps := capabilities(c)
	if h.Config.Enabled && h.Config.WriteEnabled && h.Config.ProductWriteEnabled {
		caps["product_write"] = Capability{State: "supported", Reason: "GUARDED_PRODUCT_REQUEST"}
		caps["active_write"] = Capability{State: "supported", Reason: "ZERO_STOCK_EXCLUDED_ONLY"}
	}
	if h.Config.Enabled {
		caps["inventory_read"] = Capability{State: "supported", Reason: "PER_LISTING_WAREHOUSE_VERIFICATION_REQUIRED"}
	}
	if h.Config.Enabled && h.Config.WriteEnabled && h.Config.InventoryWriteEnabled {
		caps["inventory_write"] = Capability{State: "supported", Reason: "APPROVED_ALLOCATION_AND_FRESH_ORDERS_REQUIRED"}
	}
	return caps
}
