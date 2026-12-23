package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/products"
)

type catalogEvidence struct {
	Decisions []ReviewDecision         `json:"decisions"`
	Proof     []reviewDecisionEvidence `json:"proof"`
	Changes   []CatalogChange          `json:"changes"`
}

// Only approved decisions are executable. Re-run hard rules and compare the full
// proof, including metadata overrides, candidate bindings and all nested scopes.
func catalogPlan(ctx context.Context, tx pgx.Tx, session, shop string, epoch reviewEpoch, ids []string) (catalogEvidence, error) {
	out := catalogEvidence{Decisions: []ReviewDecision{}, Proof: []reviewDecisionEvidence{}, Changes: []CatalogChange{}}
	if !reviewIDs(ids, 1, 32) {
		return out, ErrSessionInvalid
	}
	ordered := append([]string{}, ids...)
	sort.Strings(ordered)
	seen := map[string]bool{}
	groups := map[string][]Snapshot{}
	for _, id := range ordered {
		d, old, e := loadReviewDecision(ctx, tx, session, id)
		if e != nil {
			return out, e
		}
		if d.Status != "APPROVED" || d.SessionRevision != strconv.FormatInt(epoch.session, 10) {
			return out, &CatalogProblem{"CATALOG_REVIEW_REQUIRED", []string{id}}
		}
		var committed bool
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_catalog_choices WHERE decision_id=$1::uuid)`, id).Scan(&committed); e != nil {
			return out, e
		}
		if committed {
			return out, &CatalogProblem{"CATALOG_ALREADY_COMMITTED", []string{id}}
		}
		ev, e := validateReviewDecision(ctx, tx, session, shop, epoch, ReviewDecisionInput{Action: d.Action, Choices: d.Choices, SupersedesIDs: d.SupersedesIDs}, true)
		if e != nil || sessionHash(ev) != sessionHash(old) {
			return out, &CatalogProblem{"CATALOG_REVIEW_REQUIRED", []string{id}}
		}
		for j, c := range d.Choices {
			p := ev.Choices[j]
			for _, n := range p.Nodes {
				if n.Kind == "snapshot" {
					if seen[n.ID] {
						return out, ErrSessionConflict
					}
					seen[n.ID] = true
				}
			}
			r, e := catalogChange(ctx, tx, d.ID, j, c, p)
			if e != nil {
				return out, e
			}
			if r.VariantID != "" && c.Kind != "skip" {
				rules, e := applyReviewProof(c, p.Nodes)
				if e != nil {
					return out, e
				}
				groups[r.VariantID] = append(groups[r.VariantID], rules...)
			}
			out.Changes = append(out.Changes, r)
		}
		out.Decisions = append(out.Decisions, d)
		out.Proof = append(out.Proof, ev)
	}
	for _, rules := range groups {
		unique := []Snapshot{}
		seen := map[string]bool{}
		for _, rule := range rules {
			if !seen[rule.ListingID] {
				seen[rule.ListingID] = true
				unique = append(unique, rule)
			}
		}
		g, e := CompareGroup(unique, nil)
		if e != nil || g.HardConflict || !g.Eligible {
			return out, ErrReviewGroup
		}
	}
	// A family key groups only new parents in this exact reviewed batch. It never
	// finds/merges an existing Core parent by name or inferred similarity.
	families := map[string][]int{}
	for i, r := range out.Changes {
		if r.Create != nil {
			families[r.FamilyKey] = append(families[r.FamilyKey], i)
		}
	}
	for _, indexes := range families {
		// A family is one parent plan. A refused member must never donate its
		// master SKU or metadata to an otherwise writable sibling. Keep the whole
		// family staged; a fresh preview can explicitly select the valid subset.
		blocked := false
		for _, i := range indexes {
			blocked = blocked || out.Changes[i].Blocked
		}
		if blocked {
			for _, i := range indexes {
				out.Changes[i].Blocked = true
				out.Changes[i].ReasonCodes = append(out.Changes[i].ReasonCodes, "FAMILY_MEMBER_BLOCKED")
			}
			continue
		}
		first := out.Changes[indexes[0]].Create
		combined := *first
		combined.Variants = nil
		for _, i := range indexes {
			r := &out.Changes[i]
			other := *r.Create
			other.MasterSKU = first.MasterSKU
			other.Variants = first.Variants
			if sessionHash(other) != sessionHash(*first) {
				r.Blocked = true
				r.ReasonCodes = append(r.ReasonCodes, "FAMILY_METADATA_CONFLICT")
			}
			r.Create.MasterSKU = first.MasterSKU
			combined.Variants = append(combined.Variants, r.Create.Variants...)
		}
		if products.ValidateCatalogImport(combined) != nil {
			for _, i := range indexes {
				out.Changes[i].Blocked = true
				out.Changes[i].ReasonCodes = append(out.Changes[i].ReasonCodes, "CORE_FAMILY_NOT_REPRESENTABLE")
			}
		}
	}
	// A reviewed snapshot-to-snapshot match also creates Core when no Core target
	// exists. Apply the same SKU/GTIN collision rules to those effective creates.
	identities := map[string][]int{}
	externalIdentities := map[string][]int{}
	for i, r := range out.Changes {
		for _, l := range r.Links {
			for _, key := range []string{l.ChannelID + "\x00sku\x00" + l.SKU, l.ChannelID + "\x00id\x00" + l.ProductID + "\x00" + l.VariantID} {
				externalIdentities[key] = append(externalIdentities[key], i)
			}
		}
		if r.Create != nil {
			for _, v := range r.Create.Variants {
				identities["sku:"+v.SKU] = append(identities["sku:"+v.SKU], i)
				if v.Barcode != nil {
					identities["gtin:"+*v.Barcode] = append(identities["gtin:"+*v.Barcode], i)
				}
			}
		}
	}
	for _, indexes := range externalIdentities {
		if len(indexes) > 1 {
			for _, i := range indexes {
				out.Changes[i].Blocked = true
				out.Changes[i].ReasonCodes = append(out.Changes[i].ReasonCodes, "DUPLICATE_EXTERNAL_IDENTITY_IN_BATCH")
			}
		}
	}
	for _, indexes := range identities {
		if len(indexes) > 1 {
			for _, i := range indexes {
				out.Changes[i].Blocked = true
				out.Changes[i].ReasonCodes = append(out.Changes[i].ReasonCodes, "DUPLICATE_CORE_IDENTITY_IN_BATCH")
			}
		}
	}
	// Conflicts discovered while aggregating the batch also refuse the family.
	// No partially executable family may survive with an earlier parent's SKU.
	for _, indexes := range families {
		blocked := false
		for _, i := range indexes {
			blocked = blocked || out.Changes[i].Blocked
		}
		if blocked {
			for _, i := range indexes {
				r := &out.Changes[i]
				r.Blocked = true
				if !contains(r.ReasonCodes, "FAMILY_MEMBER_BLOCKED") {
					r.ReasonCodes = append(r.ReasonCodes, "FAMILY_MEMBER_BLOCKED")
				}
			}
		}
	}
	return out, nil
}

// Only a reviewed member can supply a price. Keep unknown prices distinct
// from zero and reject currency conversion or fractional VND.
func catalogPrice(source VariantSnapshot, override *VariantSnapshot, explicit bool) (*int64, bool) {
	if explicit && (override == nil || override.Price == nil || override.Currency != source.Currency) {
		return nil, false
	}
	if explicit {
		source = *override
	}
	if source.Price == nil {
		return nil, true
	}
	whole, fraction, decimal := strings.Cut(*source.Price, ".")
	if source.Currency != "VND" || (decimal && (fraction == "" || strings.Trim(fraction, "0") != "")) ||
		strings.Trim(whole, "0123456789") != "" {
		return nil, false
	}
	value, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return nil, false
	}
	return &value, true
}

func catalogChange(ctx context.Context, tx pgx.Tx, decision string, index int, c ReviewChoice, p reviewChoiceEvidence) (CatalogChange, error) {
	r := CatalogChange{DecisionID: decision, ChoiceIndex: index, Action: c.Kind, FamilyKey: c.NewFamilyKey, MetadataSourceID: c.MetadataSourceID, SourceImageURLs: []string{}, Links: []CatalogLink{}, ReasonCodes: []string{}}
	if r.FamilyKey == "" {
		r.FamilyKey = decision + ":" + strconv.Itoa(index)
	}
	if c.Kind == "skip" {
		r.ReasonCodes = append(r.ReasonCodes, "SKIPPED_UNLABELED")
		return r, nil
	}
	for _, n := range p.Nodes {
		if n.Kind == "core" {
			r.ProductID = n.ProductID
			r.VariantID = n.ID
			r.CoreFingerprint = n.Fingerprint
			r.ExistingCore = &CatalogCoreMetadata{}
			m := r.ExistingCore
			if e := tx.QueryRow(ctx, `SELECT p.name,v.sku,COALESCE(p.master_sku,''),v.color,v.size,p.brand,p.description,p.currency,v.price_minor,v.barcode FROM products p JOIN product_variants v ON v.product_id=p.id WHERE v.id=$1::uuid`, n.ID).Scan(&m.Name, &m.SKU, &m.MasterSKU, &m.Color, &m.Size, &m.Brand, &m.Description, &m.Currency, &m.PriceMinor, &m.Barcode); e != nil {
				return r, e
			}
		}
	}
	var priceSource *VariantSnapshot
	for _, n := range p.Nodes {
		if n.Kind != "snapshot" {
			continue
		}
		link := CatalogLink{SnapshotID: n.ID, ChannelID: n.ChannelID, Platform: n.Platform, AccountIdentity: n.AccountIdentity, Generation: strconv.FormatInt(n.Generation, 10), ProductID: n.ProductID, VariantID: n.VariantID, SKU: n.SKU, Fingerprint: n.Fingerprint, ReasonCodes: []string{"ACTIVATION_REQUIRES_SEPARATE_APPROVAL"}}
		var v VariantSnapshot
		var b []byte
		if e := tx.QueryRow(ctx, `SELECT normalized FROM onboarding_variant_snapshots WHERE id=$1::uuid`, n.ID).Scan(&b); e != nil {
			return r, e
		}
		if json.Unmarshal(b, &v) != nil {
			return r, ErrReviewEvidence
		}
		if n.ID == c.PriceSourceID {
			priceSource = &v
		}
		link.Metadata = map[string]string{}
		_ = json.Unmarshal(v.RawAllowed["source_metadata"], &link.Metadata)
		if !catalogNativeRepresentable(link) {
			r.Blocked = true
			r.ReasonCodes = append(r.ReasonCodes, "NATIVE_MAPPING_NOT_REPRESENTABLE")
		}
		if n.Platform == "shopify" && (link.Metadata["inventory_item_gid"] == "" || link.Metadata["selected_location_gid"] == "") {
			link.ReasonCodes = append(link.ReasonCodes, "SOURCE_INVENTORY_IDENTITY_MISSING")
		}
		if n.Platform == "tiki" && link.Metadata["tiki_sku"] == "" {
			link.ReasonCodes = append(link.ReasonCodes, "SOURCE_TIKI_SKU_UNVERIFIED")
		}
		if n.ID == c.MetadataSourceID {
			r.SourceImageURLs = append(r.SourceImageURLs, v.ImageURLs...)
			if len(v.ImageURLs) > 0 {
				r.ReasonCodes = append(r.ReasonCodes, "SOURCE_MEDIA_REMAINS_STAGED")
			}
		}
		link.ReasonCodes = append(link.ReasonCodes, v.ReasonCodes...)
		if !contains([]string{"active", "ACTIVE", "publish", "enabled"}, v.Status) {
			link.ReasonCodes = append(link.ReasonCodes, "SOURCE_NOT_ACTIVE")
		}
		if n.EntityKind != "listing" || strings.TrimSpace(n.SKU) == "" || utf8.RuneCountInString(n.SKU) > 128 || n.ProductID == "" || n.VariantID == "" {
			r.Blocked = true
			r.ReasonCodes = append(r.ReasonCodes, "EXTERNAL_IDENTITY_NOT_REPRESENTABLE")
		}
		var oldVariant, listing, product, variant, sku string
		var listed bool
		e := tx.QueryRow(ctx, `SELECT variant_id::text,id::text,COALESCE(external_product_id,''),COALESCE(external_variant_id,''),external_sku,listed FROM channel_listings WHERE channel_id=$1::uuid AND (external_sku=$2 OR (external_product_id=$3 AND external_variant_id=$4) OR variant_id=NULLIF($5,'')::uuid) ORDER BY id LIMIT 1 FOR SHARE`, n.ChannelID, n.SKU, n.ProductID, n.VariantID, r.VariantID).Scan(&oldVariant, &listing, &product, &variant, &sku, &listed)
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return r, e
		}
		if e == nil {
			var matches int
			if e = tx.QueryRow(ctx, `SELECT count(*) FROM channel_listings WHERE channel_id=$1::uuid AND (external_sku=$2 OR (external_product_id=$3 AND external_variant_id=$4) OR variant_id=NULLIF($5,'')::uuid)`, n.ChannelID, n.SKU, n.ProductID, n.VariantID, r.VariantID).Scan(&matches); e != nil {
				return r, e
			}
			if matches != 1 {
				r.Blocked = true
				r.ReasonCodes = append(r.ReasonCodes, "EXISTING_MAPPING_CONFLICT")
			}
			// An existing mapping is never overwritten, relabeled or deactivated.
			if r.VariantID == oldVariant && product == n.ProductID && variant == n.VariantID && sku == n.SKU {
				link.ListingID = listing
				link.Active = listed
				link.ReasonCodes = append(link.ReasonCodes, "EXISTING_MAPPING_PRESERVED")
			} else {
				r.Blocked = true
				r.ReasonCodes = append(r.ReasonCodes, "EXISTING_MAPPING_CONFLICT")
			}
		}
		var claimed bool
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_catalog_identities WHERE channel_id=$1::uuid AND account_identity=$2 AND external_product_id=$3 AND external_variant_id=$4 AND variant_id IS DISTINCT FROM NULLIF($5,'')::uuid)`, n.ChannelID, n.AccountIdentity, n.ProductID, n.VariantID, r.VariantID).Scan(&claimed); e != nil {
			return r, e
		}
		if claimed {
			r.Blocked = true
			r.ReasonCodes = append(r.ReasonCodes, "EXTERNAL_IDENTITY_ALREADY_LINKED")
		}
		if link.ListingID == "" && r.VariantID != "" {
			var active bool
			if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_write_permissions WHERE channel_id=$1::uuid AND variant_id=$2::uuid AND state='ACTIVE')`, n.ChannelID, r.VariantID).Scan(&active); e != nil {
				return r, e
			}
			if active {
				r.Blocked = true
				r.ReasonCodes = append(r.ReasonCodes, "EXISTING_OPERATIONAL_PERMISSION_REQUIRES_REVIEW")
			}
		}
		if link.ListingID != "" {
			agrees, e := catalogNativeAgrees(ctx, tx, link)
			if e != nil {
				return r, e
			}
			if !agrees {
				r.Blocked = true
				r.ReasonCodes = append(r.ReasonCodes, "EXISTING_NATIVE_METADATA_REQUIRES_REVIEW")
			}
		}
		r.Links = append(r.Links, link)
	}
	if r.VariantID == "" {
		metadataChoice := c
		metadataChoice.Kind = "create"
		m, e := proposedReviewMetadata(metadataChoice, p.Nodes)
		if e != nil {
			return r, e
		}
		var source reviewNode
		var v VariantSnapshot
		for _, n := range p.Nodes {
			if n.ID == c.MetadataSourceID {
				source = n
			}
		}
		var b []byte
		if e = tx.QueryRow(ctx, `SELECT normalized FROM onboarding_variant_snapshots WHERE id=$1::uuid`, source.ID).Scan(&b); e != nil {
			return r, e
		}
		if json.Unmarshal(b, &v) != nil {
			return r, ErrReviewEvidence
		}
		rules, e := applyReviewProof(c, p.Nodes)
		if e != nil {
			return r, e
		}
		var norm NormalizedSnapshot
		for _, rule := range rules {
			if rule.ListingID == source.ID {
				norm = NormalizeSnapshot(rule)
			}
		}
		color := strings.ToUpper(norm.Fields["color"].Value)
		size := strings.ToUpper(norm.Fields["size"].Value)
		size = strings.TrimPrefix(size, "ALPHA:")
		size = strings.ReplaceAll(size, ":", "-")
		pv := products.CreateVariantRequest{SKU: m.SKU, Color: color, Size: size}
		for _, rule := range rules {
			gtin := NormalizeSnapshot(rule).Fields["gtin"]
			if gtin.State == "known" && gtin.Trusted {
				value := gtin.Value
				pv.Barcode = &value
				break
			}
		}
		r.PriceSourceID = c.PriceSourceID
		var validPrice bool
		pv.PriceMinor, validPrice = catalogPrice(v, priceSource, c.PriceSourceID != "")
		if !validPrice {
			r.Blocked = true
			r.ReasonCodes = append(r.ReasonCodes, "CORE_PRICE_NOT_REPRESENTABLE")
		}
		metadata := map[string]string{}
		_ = json.Unmarshal(v.RawAllowed["source_metadata"], &metadata)
		brand := metadata["brand"]
		if brand == "" {
			brand = metadata["vendor"]
		}
		parentAttributes := map[string]string{}
		for k, value := range v.Attributes {
			field := attributeAliases[normalizedText(k)]
			if field != "color" && field != "size" {
				parentAttributes[k] = value
			}
		}
		modelPresent := false
		for k := range parentAttributes {
			if attributeAliases[normalizedText(k)] == "model" {
				modelPresent = true
			}
		}
		if !modelPresent && metadata["model"] != "" {
			parentAttributes["Model"] = metadata["model"]
		}
		r.Create = &products.CreateProductRequest{Name: m.Name, MasterSKU: m.SKU, Brand: brand, Description: v.Description, Currency: v.Currency, ProductCatalogFields: products.ProductCatalogFields{Attributes: parentAttributes}, Variants: []products.CreateVariantRequest{pv}}
		if e = products.ValidateCatalogImport(*r.Create); e != nil {
			r.Blocked = true
			r.ReasonCodes = append(r.ReasonCodes, "CORE_METADATA_NOT_REPRESENTABLE")
		}
		var duplicate bool
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM product_variants WHERE sku=$1) OR EXISTS(SELECT 1 FROM products WHERE master_sku=$1)`, m.SKU).Scan(&duplicate); e != nil {
			return r, e
		}
		if duplicate {
			r.Blocked = true
			r.ReasonCodes = append(r.ReasonCodes, "CORE_SKU_ALREADY_EXISTS")
		}
		if pv.Barcode != nil {
			var duplicateGTIN bool
			if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM product_variants WHERE lpad(regexp_replace(COALESCE(barcode,''),'[-[:space:]]','','g'),14,'0')=$1)`, *pv.Barcode).Scan(&duplicateGTIN); e != nil {
				return r, e
			}
			if duplicateGTIN {
				r.Blocked = true
				r.ReasonCodes = append(r.ReasonCodes, "CORE_GTIN_ALREADY_EXISTS")
			}
		}
	}
	return r, nil
}
