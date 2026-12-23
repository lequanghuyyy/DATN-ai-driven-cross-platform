package onboarding

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type ReviewMetadataOverride struct {
	Name *string `json:"name,omitempty"`
	SKU  *string `json:"sku,omitempty"`
}
type ReviewProposedMetadata struct {
	Name string `json:"name"`
	SKU  string `json:"sku"`
}

var reviewCoreSKU = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._-]{0,63}$`)

func (o *ReviewMetadataOverride) UnmarshalJSON(b []byte) error {
	type plain ReviewMetadataOverride
	var fields map[string]json.RawMessage
	if json.Unmarshal(b, &fields) != nil || len(fields) < 1 || len(fields) > 2 {
		return ErrSessionInvalid
	}
	for key, value := range fields {
		if key != "name" && key != "sku" || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return ErrSessionInvalid
		}
	}
	var p plain
	if e := strictMatcherJSON(b, &p); e != nil {
		return e
	}
	*o = ReviewMetadataOverride(p)
	return nil
}
func (c *ReviewChoice) UnmarshalJSON(b []byte) error {
	type plain ReviewChoice
	var fields map[string]json.RawMessage
	if json.Unmarshal(b, &fields) != nil || fields == nil {
		return ErrSessionInvalid
	}
	if value, ok := fields["metadata_override"]; ok && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
		return ErrSessionInvalid
	}
	if value, ok := fields["price_source_id"]; ok {
		var id string
		if json.Unmarshal(value, &id) != nil || !sessionUUID.MatchString(id) {
			return ErrSessionInvalid
		}
	}
	var p plain
	if e := strictMatcherJSON(b, &p); e != nil {
		return e
	}
	*c = ReviewChoice(p)
	return nil
}
func validProposedName(name string) bool {
	if !utf8.ValidString(name) || strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > 200 {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
func validateMetadataOverride(choice ReviewChoice) error {
	if choice.PriceSourceID != "" && (choice.Kind != "create" ||
		!sessionUUID.MatchString(choice.PriceSourceID) || !contains(choice.Members, choice.PriceSourceID)) {
		return ErrSessionInvalid
	}
	o := choice.MetadataOverride
	if o == nil {
		return nil
	}
	if choice.Kind != "create" || o.Name == nil && o.SKU == nil {
		return ErrSessionInvalid
	}
	if o.Name != nil && !validProposedName(*o.Name) || o.SKU != nil && !reviewCoreSKU.MatchString(*o.SKU) {
		return ErrSessionInvalid
	}
	return nil
}
func proposedReviewMetadata(choice ReviewChoice, nodes []reviewNode) (ReviewProposedMetadata, error) {
	var out ReviewProposedMetadata
	if choice.Kind != "create" {
		return out, ErrSessionInvalid
	}
	if e := validateMetadataOverride(choice); e != nil {
		return out, e
	}
	found := false
	for _, n := range nodes {
		if n.Kind == "snapshot" && n.ID == choice.MetadataSourceID {
			out.Name = n.Title
			out.SKU = n.SKU
			found = true
			break
		}
	}
	if !found {
		return out, ErrSessionInvalid
	}
	if o := choice.MetadataOverride; o != nil {
		if o.Name != nil {
			out.Name = *o.Name
		}
		if o.SKU != nil {
			out.SKU = *o.SKU
		}
	}
	if !validProposedName(out.Name) || !reviewCoreSKU.MatchString(out.SKU) {
		return out, ErrSessionInvalid
	}
	return out, nil
}
func checkProposedCoreSKU(ctx context.Context, tx pgx.Tx, sku string) error {
	var duplicate bool
	if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM product_variants WHERE sku=$1)`, sku).Scan(&duplicate); e != nil {
		return e
	}
	if duplicate {
		return ErrReviewGroup
	}
	return nil
}
func checkCreateReviewMetadata(ctx context.Context, tx pgx.Tx, choices []ReviewChoice, proof []reviewChoiceEvidence) error {
	if len(choices) != len(proof) {
		return ErrReviewEvidence
	}
	skus := map[string]bool{}
	familyNames := map[string]string{}
	for i, choice := range choices {
		if choice.Kind != "create" {
			continue
		}
		metadata, e := proposedReviewMetadata(choice, proof[i].Nodes)
		if e != nil {
			return e
		}
		if skus[metadata.SKU] {
			return ErrReviewGroup
		}
		skus[metadata.SKU] = true
		if e = checkProposedCoreSKU(ctx, tx, metadata.SKU); e != nil {
			return e
		}
		if choice.NewFamilyKey != "" {
			if name, ok := familyNames[choice.NewFamilyKey]; ok && name != metadata.Name {
				return ErrReviewGroup
			}
			familyNames[choice.NewFamilyKey] = metadata.Name
		}
	}
	return nil
}
