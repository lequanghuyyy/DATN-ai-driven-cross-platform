package onboarding

import (
	"fmt"
	"sort"
	"strings"
)

type PairResult struct {
	Version        string            `json:"version"`
	LeftID         string            `json:"left_id"`
	RightID        string            `json:"right_id"`
	Fields         map[string]string `json:"fields"`
	HardConflict   bool              `json:"hard_conflict"`
	RequiresReview bool              `json:"requires_review"`
	Eligible       bool              `json:"eligible"`
	ReasonCodes    []string          `json:"reason_codes"`
}
type GroupResult struct {
	Version        string       `json:"version"`
	Pairs          []PairResult `json:"pairs"`
	HardConflict   bool         `json:"hard_conflict"`
	RequiresReview bool         `json:"requires_review"`
	Eligible       bool         `json:"eligible"`
	ReasonCodes    []string     `json:"reason_codes"`
}

// ReasonTextVI returns stable Vietnamese explanations, independent of ML scores.
func ReasonTextVI(code string) string {
	base := map[string]string{
		"COMBO_UNSUPPORTED":        "Một listing phải tương ứng một đơn vị kho; combo chưa được hỗ trợ.",
		"DUPLICATE_CHANNEL":        "Có nhiều listing cùng kênh trong một nhóm biến thể.",
		"DUPLICATE_LISTING":        "Danh tính listing bị lặp trong nhóm.",
		"INVALID_IDENTITY":         "Thiếu danh tính listing hoặc kênh không hợp lệ.",
		"EXTERNAL_SKU_MISSING":     "Mã ngoài còn thiếu, cần xác minh trước khi kích hoạt.",
		"LISTING_KIND_UNVERIFIED":  "Chưa xác minh listing bán một đơn vị hàng vật lý.",
		"GROUP_TOO_SMALL":          "Nhóm cần ít nhất hai listing để đối chiếu.",
		"SIZE_SYSTEM_UNCOMPARABLE": "Khác hoặc chưa rõ hệ size; cần bảng quy đổi được xác minh.",
		"TITLE_OPTION_CONFLICT":    "Tiêu đề mâu thuẫn với thuộc tính lựa chọn; cần xác minh nguồn.",
		"INVALID_GTIN":             "GTIN sai độ dài, ký tự hoặc chữ số kiểm tra.",
	}
	if value := base[code]; value != "" {
		return value
	}
	names := map[string]string{"brand": "Thương hiệu", "model": "Model", "color": "Màu", "size": "Kích cỡ", "pack": "Quy cách", "gtin": "GTIN"}
	for field, name := range names {
		if code == "REQUIRED_"+strings.ToUpper(field)+"_MISSING" {
			return name + " bắt buộc còn thiếu."
		}
		for suffix, message := range map[string]string{"CONFLICT": "đã xác minh khác nhau, chặn ghép.", "AMBIGUOUS": "còn mơ hồ, cần xác minh.", "UNVERIFIED": "chưa đủ bằng chứng xác minh.", "EVIDENCE_CONFLICT": "có bằng chứng nguồn đã xác minh mâu thuẫn."} {
			if code == strings.ToUpper(field)+"_"+suffix {
				return name + " " + message
			}
		}
	}
	return ""
}

func sortedCodes(codes map[string]bool) []string {
	result := []string{}
	for code := range codes {
		result = append(result, code)
	}
	sort.Strings(result)
	return result
}
func snapshotIssues(snapshot NormalizedSnapshot) (map[string]bool, bool) {
	codes := map[string]bool{}
	hard := false
	if strings.TrimSpace(snapshot.Raw.ListingID) == "" || !contains([]string{"core", "shopify", "woocommerce", "lazada", "tiki"}, snapshot.Raw.Channel) {
		codes["INVALID_IDENTITY"] = true
		hard = true
	}
	if strings.TrimSpace(snapshot.Raw.ExternalSKU) == "" {
		codes["EXTERNAL_SKU_MISSING"] = true
	}
	if snapshot.Raw.ListingKind == "combo" || snapshot.Raw.ListingKind == "bundle" {
		codes["COMBO_UNSUPPORTED"] = true
		hard = true
	} else if snapshot.Raw.ListingKind != "single" {
		codes["LISTING_KIND_UNVERIFIED"] = true
	}
	for field, result := range snapshot.Fields {
		values := []string{}
		for _, e := range result.Evidence {
			if reliable(e, field) {
				values = append(values, e.Value)
			}
			if field == "pack" && e.State == "known" && e.Value != "1" {
				codes["COMBO_UNSUPPORTED"] = true
				hard = true
			}
		}
		for _, a := range values {
			for _, b := range values {
				if incompatible(field, a, b) {
					codes[strings.ToUpper(field)+"_EVIDENCE_CONFLICT"] = true
					hard = true
				}
			}
		}
		for _, warning := range result.Warnings {
			if ReasonTextVI(warning) != "" {
				codes[warning] = true
			}
		}
	}
	return codes, hard
}

// ComparePair rechecks evidence supplied by trusted Go adapters, never model verdicts.
// required is server policy, not a permission or client-controlled approval override.
func ComparePair(left, right Snapshot, required []string) (PairResult, error) {
	if required == nil {
		required = defaultRequiredFields
	}
	for _, field := range required {
		if !contains(identityFields, field) {
			return PairResult{}, fmt.Errorf("unknown required identity field: %s", field)
		}
	}
	a, b := NormalizeSnapshot(left), NormalizeSnapshot(right)
	codes, hard := snapshotIssues(a)
	other, otherHard := snapshotIssues(b)
	hard = hard || otherHard
	for code := range other {
		codes[code] = true
	}
	if left.ListingID == right.ListingID {
		codes["DUPLICATE_LISTING"] = true
		hard = true
	}
	sameChannel := left.Channel == right.Channel
	if left.ConnectionID != "" && right.ConnectionID != "" {
		sameChannel = left.ConnectionID == right.ConnectionID
	}
	if sameChannel {
		codes["DUPLICATE_CHANNEL"] = true
		hard = true
	}
	states := map[string]string{}
	for _, field := range identityFields {
		x, y := a.Fields[field], b.Fields[field]
		conflict := false
		for _, p := range x.Evidence {
			for _, q := range y.Evidence {
				if reliable(p, field) && reliable(q, field) && incompatible(field, p.Value, q.Value) {
					conflict = true
				}
			}
		}
		state, code := "", ""
		switch {
		case conflict:
			state, code, hard = "conflict", strings.ToUpper(field)+"_CONFLICT", true
		case x.State == "missing" || y.State == "missing":
			state = "missing"
			if contains(required, field) {
				code = "REQUIRED_" + strings.ToUpper(field) + "_MISSING"
			}
		case field == "size" && strings.SplitN(x.Value, ":", 2)[0] != strings.SplitN(y.Value, ":", 2)[0]:
			state, code = "ambiguous", "SIZE_SYSTEM_UNCOMPARABLE"
		case x.State == "known" && y.State == "known" && x.Value == y.Value && x.Trusted && y.Trusted:
			state = "match"
		default:
			state = "ambiguous"
			code = strings.ToUpper(field) + "_AMBIGUOUS"
			if x.State == "known" && y.State == "known" && x.Value == y.Value {
				code = strings.ToUpper(field) + "_UNVERIFIED"
			}
		}
		states[field] = state
		if code != "" {
			codes[code] = true
		}
	}
	return PairResult{NormalizationVersion, left.ListingID, right.ListingID, states, hard, len(codes) > 0 && !hard, len(codes) == 0, sortedCodes(codes)}, nil
}

func CompareGroup(snapshots []Snapshot, required []string) (GroupResult, error) {
	for _, field := range required {
		if !contains(identityFields, field) {
			return GroupResult{}, fmt.Errorf("unknown required identity field")
		}
	}
	pairs := []PairResult{}
	codes := map[string]bool{}
	hard := false
	for i, left := range snapshots {
		for _, right := range snapshots[i+1:] {
			pair, err := ComparePair(left, right, required)
			if err != nil {
				return GroupResult{}, err
			}
			pairs = append(pairs, pair)
			hard = hard || pair.HardConflict
			for _, code := range pair.ReasonCodes {
				codes[code] = true
			}
		}
	}
	for _, snapshot := range snapshots {
		local, localHard := snapshotIssues(NormalizeSnapshot(snapshot))
		hard = hard || localHard
		for code := range local {
			codes[code] = true
		}
	}
	if len(snapshots) < 2 {
		codes["GROUP_TOO_SMALL"] = true
	}
	return GroupResult{NormalizationVersion, pairs, hard, len(codes) > 0 && !hard, len(codes) == 0, sortedCodes(codes)}, nil
}

type RuleBatch struct {
	Version        string              `json:"version"`
	RequiredFields []string            `json:"required_fields"`
	Snapshots      map[string]Snapshot `json:"snapshots"`
	Pairs          map[string][]string `json:"pairs"`
	Groups         map[string][]string `json:"groups"`
}
type BatchResult struct {
	Version        string                                `json:"version"`
	Normalizations map[string]map[string]NormalizedField `json:"normalizations"`
	Pairs          map[string]PairResult                 `json:"pairs"`
	Groups         map[string]GroupResult                `json:"groups"`
}

func CheckBatch(batch RuleBatch) (BatchResult, error) {
	if batch.Version != NormalizationVersion {
		return BatchResult{}, fmt.Errorf("unsupported normalization version")
	}
	for _, field := range batch.RequiredFields {
		if !contains(identityFields, field) {
			return BatchResult{}, fmt.Errorf("unknown required identity field")
		}
	}
	result := BatchResult{NormalizationVersion, map[string]map[string]NormalizedField{}, map[string]PairResult{}, map[string]GroupResult{}}
	for key, snapshot := range batch.Snapshots {
		result.Normalizations[key] = NormalizeSnapshot(snapshot).Fields
	}
	for key, ids := range batch.Pairs {
		if len(ids) != 2 {
			return BatchResult{}, fmt.Errorf("pair requires exactly two IDs")
		}
		left, ok1 := batch.Snapshots[ids[0]]
		right, ok2 := batch.Snapshots[ids[1]]
		if !ok1 || !ok2 {
			return BatchResult{}, fmt.Errorf("unknown pair snapshot")
		}
		pair, err := ComparePair(left, right, batch.RequiredFields)
		if err != nil {
			return BatchResult{}, err
		}
		result.Pairs[key] = pair
	}
	for key, ids := range batch.Groups {
		snapshots := []Snapshot{}
		for _, id := range ids {
			snapshot, ok := batch.Snapshots[id]
			if !ok {
				return BatchResult{}, fmt.Errorf("unknown group snapshot")
			}
			snapshots = append(snapshots, snapshot)
		}
		group, err := CompareGroup(snapshots, batch.RequiredFields)
		if err != nil {
			return BatchResult{}, err
		}
		result.Groups[key] = group
	}
	return result, nil
}
