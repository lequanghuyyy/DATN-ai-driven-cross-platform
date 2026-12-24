package lazada

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

var ErrStaleSpec = errors.New("Lazada specification is stale")

type SpecificationState struct {
	Spec          ProductSpec `json:"spec"`
	CoreVersion   int64       `json:"core_version"`
	Stale         bool        `json:"stale"`
	ChangedFields []string    `json:"changed_fields"`
}

const coreSnapshotSQL = `SELECT jsonb_build_object('name',p.name,'category',p.category,'brand',p.brand,'description',p.description,
	'metadata',p.catalog_metadata,'variants',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',v.id,'sku',v.sku,'color',v.color,
	'size',v.size,'price_minor',v.price_minor,'is_active',v.is_active) ORDER BY v.id) FROM product_variants v WHERE v.product_id=p.id),'[]'::jsonb))
	FROM products p WHERE p.id=$1::uuid`

func changedCoreFields(before, current []byte) []string {
	var oldFields, newFields map[string]any
	if json.Unmarshal(before, &oldFields) != nil || json.Unmarshal(current, &newFields) != nil {
		return []string{"product"}
	}
	changed := []string{}
	for _, key := range []string{"name", "category", "brand", "description", "variants"} {
		if !reflect.DeepEqual(oldFields[key], newFields[key]) {
			changed = append(changed, key)
		}
	}
	oldMeta, _ := oldFields["metadata"].(map[string]any)
	newMeta, _ := newFields["metadata"].(map[string]any)
	for _, key := range []string{"short_description", "attributes", "weight_grams", "length_mm", "width_mm", "height_mm", "condition"} {
		if !reflect.DeepEqual(oldMeta[key], newMeta[key]) {
			changed = append(changed, key)
		}
	}
	return changed
}

type persistedSpecification struct {
	Spec          ProductSpec
	CoreVersion   int64
	CoreBrand     string
	Found         bool
	Stale         bool
	ChangedFields []string
}

// loadSpecification reads the saved Lazada configuration without requiring a live connection
// or a stored manual image URL. Preflight uses this loader so a disconnected channel still
// reports useful data/media readiness instead of failing the whole request.
func (r *Repository) loadSpecification(ctx context.Context, channelID, productID string) (persistedSpecification, error) {
	var loaded persistedSpecification
	if !productUUID.MatchString(channelID) || !productUUID.MatchString(productID) {
		return loaded, ErrInvalidProductSpec
	}
	if err := r.pool.QueryRow(ctx, `SELECT shopify_sync_version,brand FROM products WHERE id=$1::uuid`, productID).Scan(&loaded.CoreVersion, &loaded.CoreBrand); err != nil {
		return loaded, err
	}
	loaded.Spec = ProductSpec{Attributes: map[string]string{}, Images: []string{}, SKUs: []SKUSpec{}, ExpectedCoreVersion: loaded.CoreVersion}
	var attrs, variants, savedSnapshot []byte
	err := r.pool.QueryRow(ctx, `SELECT selected_category_id,selected_category_path,brand_id,brand_name,product_attributes,variant_specs,core_snapshot,expected_core_version,metadata_version
		FROM lazada_product_specifications WHERE channel_id=$1::uuid AND product_id=$2::uuid`, channelID, productID).
		Scan(&loaded.Spec.CategoryID, &loaded.Spec.CategoryPath, &loaded.Spec.BrandID, &loaded.Spec.BrandName, &attrs, &variants, &savedSnapshot, &loaded.Spec.ExpectedCoreVersion, &loaded.Spec.MetadataVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return loaded, nil
	}
	if err != nil {
		return loaded, err
	}
	loaded.Found = true
	// The legacy images column is intentionally ignored: only lazada_image_mappings may
	// supply Lazada URLs for private Core media.
	loaded.Spec.Images = []string{}
	if err = json.Unmarshal(attrs, &loaded.Spec.Attributes); err != nil {
		return loaded, err
	}
	if err = json.Unmarshal(variants, &loaded.Spec.SKUs); err != nil {
		return loaded, err
	}
	loaded.Stale = loaded.Spec.ExpectedCoreVersion != loaded.CoreVersion
	if loaded.Stale {
		var currentSnapshot []byte
		if err = r.pool.QueryRow(ctx, coreSnapshotSQL, productID).Scan(&currentSnapshot); err != nil {
			return loaded, err
		}
		loaded.ChangedFields = changedCoreFields(savedSnapshot, currentSnapshot)
	}
	return loaded, nil
}

func (r *Repository) Specification(ctx context.Context, channelID, productID string) (SpecificationState, error) {
	var state SpecificationState
	if !productUUID.MatchString(channelID) || !productUUID.MatchString(productID) {
		return state, ErrInvalidProductSpec
	}
	if _, _, err := r.CountrySeller(ctx, channelID); err != nil {
		return state, err
	}
	loaded, err := r.loadSpecification(ctx, channelID, productID)
	if err != nil {
		return state, err
	}
	state.Spec = loaded.Spec
	state.CoreVersion = loaded.CoreVersion
	state.Stale = loaded.Stale
	state.ChangedFields = loaded.ChangedFields
	return state, nil
}

func findCategoryPath(nodes []categoryNode, id, parent string) (string, bool) {
	for _, node := range nodes {
		path := node.Name
		if parent != "" {
			path = parent + " › " + path
		}
		if string(node.ID) == id {
			return path, node.Leaf
		}
		if path, leaf := findCategoryPath(node.Children, id, path); path != "" {
			return path, leaf
		}
	}
	return "", false
}

func (r *Repository) SaveSpecification(ctx context.Context, channelID, productID string, spec ProductSpec, client *Client) (SpecificationState, error) {
	if !productUUID.MatchString(channelID) || !productUUID.MatchString(productID) || spec.ExpectedCoreVersion < 1 || spec.MetadataVersion < 0 ||
		len(spec.SKUs) > 100 || len(spec.Attributes) > 150 || len(spec.BrandID) > 40 || len(spec.BrandName) > 200 ||
		(spec.CategoryID != "" && !validCategoryID(spec.CategoryID)) || (spec.BrandID != "" && (!validCategoryID(spec.BrandID) || strings.TrimSpace(spec.BrandName) == "")) {
		return SpecificationState{}, ErrInvalidProductSpec
	}
	// Manual image URLs are not a trusted source. The field stays accepted for older clients
	// but is always cleared; product media is prepared through the image pipeline instead.
	spec.Images = []string{}
	if value, valid := normalizeDeliveryOption(spec.Attributes["delivery_option_sof"]); !valid {
		return SpecificationState{}, ErrInvalidProductSpec
	} else if value != "" {
		spec.Attributes["delivery_option_sof"] = value
	}
	state, err := r.Specification(ctx, channelID, productID)
	if err != nil {
		return state, err
	}
	if state.CoreVersion != spec.ExpectedCoreVersion || state.Spec.MetadataVersion != spec.MetadataVersion {
		return state, ErrStaleSpec
	}
	if spec.CategoryID != "" {
		token, err := r.AccessToken(ctx, channelID, client)
		if err != nil {
			return state, err
		}
		var tree struct {
			Data []categoryNode `json:"data"`
		}
		if err := client.Get(ctx, "/category/tree/get", token, url.Values{"language_code": {"vi_VN"}}, &tree); err != nil {
			return state, err
		}
		path, leaf := findCategoryPath(tree.Data, spec.CategoryID, "")
		if !leaf || path == "" {
			return state, ErrInvalidProductSpec
		}
		spec.CategoryPath = path
	} else {
		spec.CategoryPath = ""
	}
	seen := make(map[string]bool, len(spec.SKUs))
	for _, sku := range spec.SKUs {
		if !productUUID.MatchString(sku.VariantID) || seen[sku.VariantID] || len(sku.Attributes) > 100 ||
			(sku.PackageSource != "" && sku.PackageSource != "manual" && sku.PackageSource != "core_confirmed") ||
			(sku.PackageSource == "" && (sku.PackageLength != "" || sku.PackageWidth != "" || sku.PackageHeight != "" || sku.PackageWeight != "" || sku.PackageContent != "")) {
			return state, ErrInvalidProductSpec
		}
		seen[sku.VariantID] = true
	}
	attrs, _ := json.Marshal(spec.Attributes)
	variants, _ := json.Marshal(spec.SKUs)
	images, _ := json.Marshal(spec.Images)
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return state, err
	}
	defer tx.Rollback(context.Background())
	var coreVersion int64
	var coreBrand string
	if err = tx.QueryRow(ctx, `SELECT shopify_sync_version,brand FROM products WHERE id=$1::uuid FOR UPDATE`, productID).Scan(&coreVersion, &coreBrand); err != nil {
		return state, err
	}
	if coreVersion != spec.ExpectedCoreVersion {
		return state, ErrStaleSpec
	}
	var snapshot []byte
	if err = tx.QueryRow(ctx, coreSnapshotSQL, productID).Scan(&snapshot); err != nil {
		return state, err
	}
	for id := range seen {
		var exists bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM product_variants WHERE id=$1::uuid AND product_id=$2::uuid AND publication_selected($3,product_id,id))`, id, productID, channelID).Scan(&exists); err != nil {
			return state, err
		}
		if !exists {
			return state, ErrInvalidProductSpec
		}
	}
	var variantCount int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM product_variants WHERE product_id=$1::uuid AND publication_selected($2,product_id,id)`, productID, channelID).Scan(&variantCount); err != nil {
		return state, err
	}
	if len(seen) != variantCount {
		return state, ErrInvalidProductSpec
	}
	err = tx.QueryRow(ctx, `INSERT INTO lazada_product_specifications(channel_id,product_id,selected_category_id,selected_category_path,brand_id,brand_name,product_attributes,variant_specs,images,core_snapshot,expected_core_version,metadata_version)
		VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7::jsonb,$8::jsonb,$9::jsonb,$10::jsonb,$11,1)
		ON CONFLICT(channel_id,product_id) DO UPDATE SET selected_category_id=EXCLUDED.selected_category_id,selected_category_path=EXCLUDED.selected_category_path,
		brand_id=EXCLUDED.brand_id,brand_name=EXCLUDED.brand_name,product_attributes=EXCLUDED.product_attributes,variant_specs=EXCLUDED.variant_specs,images=EXCLUDED.images,
		core_snapshot=EXCLUDED.core_snapshot,expected_core_version=EXCLUDED.expected_core_version,metadata_version=lazada_product_specifications.metadata_version+1,updated_at=clock_timestamp()
		WHERE lazada_product_specifications.metadata_version=$12 RETURNING metadata_version`, channelID, productID, spec.CategoryID, spec.CategoryPath, spec.BrandID, spec.BrandName, attrs, variants, images, snapshot, coreVersion, spec.MetadataVersion).Scan(&spec.MetadataVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return state, ErrStaleSpec
	}
	if err != nil {
		return state, err
	}
	if strings.TrimSpace(coreBrand) != "" && spec.BrandID != "" && spec.BrandName != "" {
		_, err = tx.Exec(ctx, `INSERT INTO lazada_brand_mappings(channel_id,core_brand,lazada_brand_id,lazada_brand_name)
			VALUES($1::uuid,$2,$3,$4) ON CONFLICT(channel_id,core_brand) DO UPDATE SET lazada_brand_id=EXCLUDED.lazada_brand_id,
			lazada_brand_name=EXCLUDED.lazada_brand_name,updated_at=clock_timestamp()`, channelID, strings.ToLower(strings.TrimSpace(coreBrand)), spec.BrandID, spec.BrandName)
		if err != nil {
			return state, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return state, err
	}
	state.Spec, state.Stale = spec, false
	return state, nil
}

func (h Handler) GetSpecification(w http.ResponseWriter, req *http.Request) {
	ctx, cancel := context.WithTimeout(req.Context(), 8*time.Second)
	defer cancel()
	state, err := h.Repo.Specification(ctx, chi.URLParam(req, "channelId"), chi.URLParam(req, "productId"))
	if err != nil {
		h.specError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	h.write(w, state)
}

func (h Handler) PutSpecification(w http.ResponseWriter, req *http.Request) {
	var spec ProductSpec
	dec := json.NewDecoder(http.MaxBytesReader(w, req.Body, 64<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&spec) != nil {
		h.fail(w, http.StatusBadRequest, "PRODUCT_SPEC_INVALID")
		return
	}
	var extra any
	if !errors.Is(dec.Decode(&extra), io.EOF) {
		h.fail(w, http.StatusBadRequest, "PRODUCT_SPEC_INVALID")
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 30*time.Second)
	defer cancel()
	state, err := h.Repo.SaveSpecification(ctx, chi.URLParam(req, "channelId"), chi.URLParam(req, "productId"), spec, h.Client)
	if err != nil {
		h.specError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	h.write(w, state)
}

func (h Handler) specError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidProductSpec):
		h.fail(w, http.StatusBadRequest, "PRODUCT_SPEC_INVALID")
	case errors.Is(err, ErrStaleSpec):
		h.fail(w, http.StatusConflict, "PRODUCT_SPEC_STALE")
	case errors.Is(err, pgx.ErrNoRows):
		h.fail(w, http.StatusNotFound, "PRODUCT_NOT_FOUND")
	case errors.Is(err, ErrNotConnected):
		h.fail(w, http.StatusConflict, "NOT_CONNECTED")
	default:
		h.fail(w, http.StatusBadGateway, "PRODUCT_SPEC_UNAVAILABLE")
	}
}
