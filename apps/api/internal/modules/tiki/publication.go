package tiki

import (
	"encoding/json"
	"math"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// PublicationSpec is channel configuration, not a remote request body or a write permission.
// Core owns names, descriptions, SKUs and prices; prices resolve through channel_variant_prices.
type PublicationSpec struct {
	CategoryID       string            `json:"category_id"`
	BrandID          string            `json:"brand_id,omitempty"`
	Attributes       map[string]string `json:"attributes"`
	Certificates     []Certificate     `json:"certificates"`
	ImageURLs        []string          `json:"image_urls"`
	OperationModel   string            `json:"operation_model"`
	WarehouseIDs     []string          `json:"warehouse_ids"`
	OptionAttributes []string          `json:"option_attributes"`
	InitialState     string            `json:"initial_state"`
}

type Certificate struct {
	DocumentID string `json:"document_id,omitempty"`
	Type       string `json:"type"`
	URL        string `json:"url"`
}

type PublicationIssue struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

type PublicationVariant struct {
	ImageURLs []string `json:"image_urls,omitempty"`
	SKU       string   `json:"sku"`
	Price     string   `json:"price"`
	Source    string   `json:"source"`
	Color     string   `json:"color,omitempty"`
	Size      string   `json:"size,omitempty"`
}

type PublicationProjection struct {
	PublicationCatalogFields
	Media       []PublicationMedia   `json:"media,omitempty"`
	Name        string               `json:"name"`
	Description string               `json:"description"`
	Currency    string               `json:"currency"`
	Variants    []PublicationVariant `json:"variants"`
}

// Canonical Core units travel with the reviewed projection, never with form overrides.
type PublicationCatalogFields struct {
	Attributes       map[string]string `json:"attributes,omitempty"`
	ShortDescription string            `json:"short_description,omitempty"`
	WeightGrams      *int64            `json:"weight_grams,omitempty"`
	LengthMM         *int64            `json:"length_mm,omitempty"`
	WidthMM          *int64            `json:"width_mm,omitempty"`
	HeightMM         *int64            `json:"height_mm,omitempty"`
}

func (p PublicationProjection) attributeValue(code string) (string, bool) {
	var amount *int64
	divisor := int64(10)
	switch code {
	case "name":
		return p.Name, true
	case "description":
		return p.Description, true
	case "price":
		var lowest int64
		for _, variant := range p.Variants {
			amount, err := strconv.ParseInt(variant.Price, 10, 64)
			if err != nil || !wholeVNDPrice.MatchString(variant.Price) {
				return "", true
			}
			if lowest == 0 || amount < lowest {
				lowest = amount
			}
		}
		if lowest > 0 {
			return strconv.FormatInt(lowest, 10), true
		}
		return "", true
	case "product_height":
		amount = p.HeightMM
	case "product_length":
		amount = p.LengthMM
	case "product_width":
		amount = p.WidthMM
	case "product_weight_kg":
		amount, divisor = p.WeightGrams, 1000
	default:
		return "", false
	}
	if amount == nil || *amount <= 0 {
		value := p.Attributes[code]
		return value, strings.TrimSpace(value) != ""
	}
	whole, fraction := *amount/divisor, *amount%divisor
	value := strconv.FormatInt(whole, 10)
	if fraction != 0 {
		decimal := strconv.FormatInt(divisor+fraction, 10)[1:]
		value += "." + strings.TrimRight(decimal, "0")
	}
	return value, true
}

type PublicationMedia struct {
	ColorCode string `json:"color_code,omitempty"`
	VariantID string `json:"variant_id,omitempty"`
	ID        string `json:"id"`
	SHA256    string `json:"sha256"`
	MimeType  string `json:"mime_type"`
}

var attributeCode = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,63}$`)
var wholeVNDPrice = regexp.MustCompile(`^[1-9][0-9]{0,13}$`)

// ValidPublicationSpec bounds persisted configuration, including URLs retained in audit evidence.
func ValidPublicationSpec(spec *PublicationSpec) bool {
	if spec == nil {
		return true
	}
	if spec.Attributes == nil || spec.Certificates == nil || spec.ImageURLs == nil || spec.WarehouseIDs == nil || spec.OptionAttributes == nil {
		return false
	}
	raw, err := json.Marshal(spec)
	if err != nil || len(raw) > 32<<10 || len(spec.Attributes) > 100 || len(spec.Certificates) > 20 ||
		len(spec.ImageURLs) > 12 || len(spec.WarehouseIDs) > 20 || len(spec.OptionAttributes) > 2 {
		return false
	}
	for _, id := range []string{spec.CategoryID, spec.BrandID} {
		if id != "" && !numericID.MatchString(id) {
			return false
		}
	}
	seen := map[string]bool{}
	for _, id := range spec.WarehouseIDs {
		if !numericID.MatchString(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	for key, value := range spec.Attributes {
		if !attributeCode.MatchString(key) || len(value) > 2048 {
			return false
		}
	}
	for _, code := range spec.OptionAttributes {
		if !attributeCode.MatchString(code) {
			return false
		}
	}
	for _, image := range spec.ImageURLs {
		if !publicPublicationURL(image) {
			return false
		}
	}
	for _, certificate := range spec.Certificates {
		if !publicPublicationURL(certificate.URL) || (certificate.Type != "brand" && certificate.Type != "category") ||
			(certificate.DocumentID != "" && !numericID.MatchString(certificate.DocumentID)) {
			return false
		}
	}
	return (spec.InitialState == "" || spec.InitialState == "inactive") &&
		(spec.OperationModel == "" || spec.OperationModel == "dropship" || spec.OperationModel == "backorder" ||
			spec.OperationModel == "seller_backorder" || spec.OperationModel == "cross_border" || spec.OperationModel == "instock")
}

func publicPublicationURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.Port() != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if !strings.Contains(host, ".") || host == "localhost" {
		return false
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".test", ".invalid", ".example"} {
		if strings.HasSuffix(host, suffix) {
			return false
		}
	}
	if ip := net.ParseIP(host); ip != nil && (!ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
		return false
	}
	return true
}

// PublicationIssues distinguishes missing data from missing evidence. No caller can turn
// seller-entered configuration or a documentation example into a verified write capability.
func PublicationIssues(spec *PublicationSpec, core PublicationProjection, operation string) []PublicationIssue {
	issues := []PublicationIssue{}
	add := func(code, message, field string) {
		issues = append(issues, PublicationIssue{code, message, field})
	}
	switch operation {
	case "draft":
		add("TIKI_CREATE_WRITE_DISABLED", "Chưa bật ghi tạo yêu cầu Tiki; cấu hình không cấp quyền ghi.", "operation")
	case "catalog_sync":
		add("TIKI_CATALOG_WRITE_UNVERIFIED", "Chưa xác minh quyền cập nhật nội dung dùng chung và quy trình duyệt Tiki.", "operation")
	case "price_sync":
		add("TIKI_PRICE_WRITE_UNVERIFIED", "Giá riêng chỉ được lưu tại OctoFlow; chưa xác minh ghi giá riêng biệt với tồn/active và readback.", "prices")
	case "publish", "unpublish":
		add("TIKI_ACTIVE_WRITE_UNVERIFIED", "Chưa xác minh mutation active riêng biệt; không tự bật/tắt bán.", "operation")
	default:
		add("TIKI_OPERATION_UNSUPPORTED", "Thao tác này không thuộc publication Tiki đã triển khai.", "operation")
	}
	if operation != "draft" && operation != "catalog_sync" {
		return issues
	}
	if strings.TrimSpace(core.Name) == "" {
		add("TIKI_CORE_CONTENT_REQUIRED", "Bổ sung tên trong Thông tin sản phẩm.", "name")
	}
	if strings.TrimSpace(core.Description) == "" {
		add("TIKI_CORE_CONTENT_REQUIRED", "Bổ sung mô tả trong Thông tin sản phẩm trước khi gửi Tiki.", "description")
	}
	if core.Currency != "VND" {
		add("TIKI_CURRENCY_UNVERIFIED", "Chỉ chuẩn bị giá nguyên VND; không tự chuyển đổi tiền tệ.", "prices")
	}
	if len(core.Variants) == 0 {
		add("TIKI_VARIANTS_REQUIRED", "Cần ít nhất một SKU Core đang hoạt động.", "variants")
	}
	for _, variant := range core.Variants {
		if strings.TrimSpace(variant.SKU) == "" || !wholeVNDPrice.MatchString(variant.Price) {
			add("TIKI_CHANNEL_PRICE_REQUIRED", "Mỗi SKU cần giá nguyên VND dương từ override theo kênh hoặc giá Core.", "prices")
			break
		}
	}
	if spec == nil {
		add("TIKI_CONFIGURATION_REQUIRED", "Bổ sung danh mục, thuộc tính, chứng từ, media, mô hình và kho Tiki.", "tiki_spec")
		return issues
	}
	if spec.CategoryID == "" {
		add("TIKI_CATEGORY_REQUIRED", "Tìm loại sản phẩm bằng tiếng Việt và chọn một danh mục từ danh sách Tiki.", "category_id")
	}
	add("TIKI_CATEGORY_SCHEMA_UNVERIFIED", "Chưa có bằng chứng danh mục lá được phép đăng và schema/giá trị thuộc tính hiện hành.", "attributes")
	add("TIKI_DOCUMENT_REQUIREMENTS_UNVERIFIED", "Chưa đối chiếu requiredDocs theo category/brand và quyền sử dụng chứng từ.", "certificates")
	if len(spec.ImageURLs) == 0 && len(core.Media) == 0 {
		add("TIKI_PUBLIC_MEDIA_REQUIRED", "Thêm ảnh vào sản phẩm trong OctoFlow hoặc bổ sung ảnh theo kênh.", "image_urls")
	}
	add("TIKI_MEDIA_CONTENT_UNVERIFIED", "Chưa xác minh ảnh/chứng từ tải được, kích thước và quyền sử dụng; URL hợp lệ không phải bằng chứng nội dung.", "image_urls")
	if spec.OperationModel == "" {
		add("TIKI_OPERATION_MODEL_REQUIRED", "Chọn mô hình vận hành theo hợp đồng seller; không suy diễn mặc định.", "operation_model")
	}
	if spec.OperationModel == "instock" {
		add("TIKI_INSTOCK_SELLER_STOCK_FORBIDDEN", "Tồn kho do Tiki giữ không được cập nhật bằng stock seller.", "operation_model")
	}
	if len(spec.WarehouseIDs) == 0 {
		add("TIKI_WAREHOUSE_REQUIRED", "Chọn phạm vi kho seller được phép quản lý.", "warehouse_ids")
	}
	add("TIKI_WAREHOUSE_SCOPE_UNVERIFIED", "Chưa xác minh owner/status/type của kho, mô hình và mapping Core; không tự tạo stock 0 hoặc phát toàn bộ ATS.", "warehouse_ids")
	if spec.InitialState != "inactive" {
		add("TIKI_INITIAL_STATE_REQUIRED", "Chọn yêu cầu inactive; lựa chọn này vẫn cần xác minh trước khi gửi.", "initial_state")
	}
	add("TIKI_SAFE_CREATE_UNVERIFIED", "Cần xác minh is_auto_turn_on=false, stock khởi tạo và phạm vi kho; không mặc định inactive/zero luôn an toàn.", "initial_state")
	add("TIKI_CREATE_RECOVERY_UNVERIFIED", "Chưa có submit-intent/tracking/remote-identity recovery bền vững; không POST create hoặc blind retry.", "operation")
	if len(core.Variants) > 1 && len(spec.OptionAttributes) == 0 {
		add("TIKI_OPTION_ATTRIBUTES_REQUIRED", "Sản phẩm nhiều SKU cần tối đa hai option attributes Tiki và mapping giá trị từng SKU.", "option_attributes")
	}
	return issues
}

// CreateIssues covers local eligibility. The queued worker validates live taxonomy,
// documents, media and warehouse ownership before it may commit a send intent.
// Tiki rejected shipments outside 0.001–10 kg for category 67159.
// Other categories must not inherit that limit.
func shippingWeightIssue(spec *PublicationSpec, core PublicationProjection) *PublicationIssue {
	if spec == nil || spec.CategoryID != "67159" {
		return nil
	}
	var values [4]float64
	for i, key := range []string{"product_length", "product_width", "product_height", "product_weight_kg"} {
		raw, owned := core.attributeValue(key)
		if !owned {
			raw = spec.Attributes[key]
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil || v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return &PublicationIssue{"TIKI_MEASURE_REQUIRED", "Nhập đủ dài, rộng, cao theo cm và trọng lượng theo kg. Mỗi số đo phải lớn hơn 0.", key}
		}
		values[i] = v
	}
	kg := math.Max(values[3], values[0]*values[1]*values[2]/6000)
	if kg < 0.001 || kg > 10 {
		return &PublicationIssue{"TIKI_SHIPPING_WEIGHT_OUT_OF_RANGE", "Trọng lượng vận chuyển phải từ 0,001 đến 10 kg. Kiểm tra cân nặng và kích thước sau đóng gói (dài × rộng × cao / 6.000).", "product_weight_kg"}
	}
	return nil
}

func CreateIssues(spec *PublicationSpec, core PublicationProjection) []PublicationIssue {
	issues := PublicationIssues(spec, core, "draft")
	if issue := shippingWeightIssue(spec, core); issue != nil {
		issues = append(issues, *issue)
	}
	result := []PublicationIssue{}
	for _, issue := range issues {
		switch issue.Code {
		case "TIKI_CREATE_WRITE_DISABLED", "TIKI_CATEGORY_SCHEMA_UNVERIFIED", "TIKI_DOCUMENT_REQUIREMENTS_UNVERIFIED", "TIKI_MEDIA_CONTENT_UNVERIFIED", "TIKI_WAREHOUSE_SCOPE_UNVERIFIED", "TIKI_SAFE_CREATE_UNVERIFIED", "TIKI_CREATE_RECOVERY_UNVERIFIED", "TIKI_OPTION_ATTRIBUTES_REQUIRED":
			continue
		}
		result = append(result, issue)
	}
	if _, issue := publicationVariantOptions(spec, core.Variants); issue != nil {
		result = append(result, *issue)
	}
	if spec != nil && (len(spec.WarehouseIDs) != 1 || !supportedCreateModel(spec.OperationModel)) {
		result = append(result, PublicationIssue{"TIKI_SINGLE_SELLER_WAREHOUSE_REQUIRED", "Cần một kho seller và mô hình dropship, backorder, seller_backorder hoặc cross_border đã đăng ký.", "warehouse_ids"})
	}
	if spec != nil {
		if value, present := spec.Attributes["is_warranty_applied"]; present && value != "0" && value != "1" {
			result = append(result, PublicationIssue{"TIKI_WARRANTY_SELECTION_REQUIRED", "Chọn Có hoặc Không ở mục Sản phẩm có được bảo hành không? trước khi gửi Tiki.", "is_warranty_applied"})
		}
	}
	return result
}
