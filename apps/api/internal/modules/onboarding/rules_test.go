package onboarding

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

type fixtureExpectations struct {
	Normalizations []struct {
		Snapshot string   `json:"snapshot"`
		Field    string   `json:"field"`
		Value    string   `json:"value"`
		State    string   `json:"state"`
		Trusted  bool     `json:"trusted"`
		Warnings []string `json:"warnings"`
	} `json:"normalizations"`
	Pairs  map[string]PairResult `json:"pairs"`
	Groups map[string]struct {
		HardConflict   bool     `json:"hard_conflict"`
		RequiresReview bool     `json:"requires_review"`
		Eligible       bool     `json:"eligible"`
		ReasonCodes    []string `json:"reason_codes"`
		PairCount      int      `json:"pair_count"`
	} `json:"groups"`
}

func readFixture(t *testing.T) (RuleBatch, fixtureExpectations) {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	data, err := os.ReadFile(filepath.Join(filepath.Dir(file), "../../../../../docs/ai/listing-allocation/ai03/normalization/fixtures-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var batch RuleBatch
	var expected struct {
		Expected fixtureExpectations `json:"expected"`
	}
	if err = json.Unmarshal(data, &batch); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &expected); err != nil {
		t.Fatal(err)
	}
	return batch, expected.Expected
}

func TestSharedNormalizations(t *testing.T) {
	batch, expected := readFixture(t)
	for _, test := range expected.Normalizations {
		t.Run(test.Snapshot+"/"+test.Field, func(t *testing.T) {
			actual := NormalizeSnapshot(batch.Snapshots[test.Snapshot]).Fields[test.Field]
			if actual.Value != test.Value || actual.State != test.State || actual.Trusted != test.Trusted || !reflect.DeepEqual(actual.Warnings, test.Warnings) {
				t.Fatalf("got %+v, want %+v", actual, test)
			}
		})
	}
}

func TestSharedPairs(t *testing.T) {
	batch, expected := readFixture(t)
	for key, ids := range batch.Pairs {
		t.Run(key, func(t *testing.T) {
			left, right := batch.Snapshots[ids[0]], batch.Snapshots[ids[1]]
			actual, err := ComparePair(left, right, nil)
			if err != nil {
				t.Fatal(err)
			}
			want := expected.Pairs[key]
			want.Version = NormalizationVersion
			want.LeftID = left.ListingID
			want.RightID = right.ListingID
			if !reflect.DeepEqual(actual, want) {
				t.Fatalf("got %+v, want %+v", actual, want)
			}
			for _, code := range actual.ReasonCodes {
				if ReasonTextVI(code) == "" {
					t.Fatalf("missing explanation for %s", code)
				}
			}
			reversed, err := ComparePair(right, left, nil)
			if err != nil {
				t.Fatal(err)
			}
			actual.LeftID, actual.RightID = right.ListingID, left.ListingID
			if !reflect.DeepEqual(actual, reversed) {
				t.Fatal("pair verdict changed when reversed")
			}
		})
	}
}

func TestSharedGroups(t *testing.T) {
	batch, expected := readFixture(t)
	for key, ids := range batch.Groups {
		t.Run(key, func(t *testing.T) {
			snapshots := []Snapshot{}
			for _, id := range ids {
				snapshots = append(snapshots, batch.Snapshots[id])
			}
			actual, err := CompareGroup(snapshots, nil)
			if err != nil {
				t.Fatal(err)
			}
			want := expected.Groups[key]
			if actual.HardConflict != want.HardConflict || actual.RequiresReview != want.RequiresReview || actual.Eligible != want.Eligible || len(actual.Pairs) != want.PairCount || !reflect.DeepEqual(actual.ReasonCodes, want.ReasonCodes) {
				t.Fatalf("got %+v, want %+v", actual, want)
			}
		})
	}
}

func TestAllBridgePermutations(t *testing.T) {
	batch, _ := readFixture(t)
	ids := batch.Groups["bridge_conflict"]
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			if i == j {
				continue
			}
			k := 3 - i - j
			actual, err := CompareGroup([]Snapshot{batch.Snapshots[ids[i]], batch.Snapshots[ids[j]], batch.Snapshots[ids[k]]}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(actual.Pairs) != 3 || !actual.HardConflict || actual.Eligible {
				t.Fatalf("unsafe bridge verdict %+v", actual)
			}
		}
	}
}

func TestRawPreservation(t *testing.T) {
	batch, _ := readFixture(t)
	before, _ := json.Marshal(batch)
	for _, snapshot := range batch.Snapshots {
		actual := NormalizeSnapshot(snapshot)
		if !reflect.DeepEqual(actual.Raw.Attributes, snapshot.Attributes) || actual.Raw.ExternalSKU != snapshot.ExternalSKU || actual.Raw.ExternalVariantID != snapshot.ExternalVariantID || actual.Raw.ExternalProductID != snapshot.ExternalProductID {
			t.Fatal("raw identity/evidence changed")
		}
		if len(actual.Raw.Attributes) > 0 {
			actual.Raw.Attributes[0].Raw = "changed copy"
		}
	}
	after, _ := json.Marshal(batch)
	if string(before) != string(after) {
		t.Fatal("normalization mutated input")
	}
}

func TestHardConflictsCannotBeDisabledByRequiredPolicy(t *testing.T) {
	batch, _ := readFixture(t)
	for _, key := range []string{"sku_exact_color_conflict", "same_parent_image_size_conflict", "internal_reliable_conflict", "combo_kind", "r1_model_plus"} {
		ids := batch.Pairs[key]
		actual, err := ComparePair(batch.Snapshots[ids[0]], batch.Snapshots[ids[1]], []string{})
		if err != nil {
			t.Fatal(err)
		}
		if !actual.HardConflict || actual.Eligible {
			t.Fatal("hard block disabled", key)
		}
	}
}

func TestReviewTitleSyntaxKeepsTitleUntrusted(t *testing.T) {
	batch, _ := readFixture(t)
	for _, key := range []string{"r3_colon", "r3_equals", "r3_co", "r3_eu_dash"} {
		t.Run(key, func(t *testing.T) {
			result := NormalizeSnapshot(batch.Snapshots[key]).Fields["size"]
			found := false
			for _, evidence := range result.Evidence {
				if evidence.Source == "title" {
					found = true
					if evidence.Verified {
						t.Fatal("title became trusted")
					}
				}
			}
			if !found || result.State != "ambiguous" || result.Trusted || !contains(result.Warnings, "TITLE_OPTION_CONFLICT") {
				t.Fatalf("missing untrusted title conflict: %+v", result)
			}
		})
	}
}

func TestInvalidBatches(t *testing.T) {
	for _, key := range []string{"version", "field", "unknown_pair", "three_endpoints", "unknown_group"} {
		t.Run(key, func(t *testing.T) {
			batch, _ := readFixture(t)
			switch key {
			case "version":
				batch.Version = "future"
			case "field":
				batch.RequiredFields = []string{"price"}
			case "unknown_pair":
				batch.Pairs["new"] = []string{"base", "outside"}
			case "three_endpoints":
				batch.Pairs["new"] = []string{"base", "same_vi", "tiki"}
			case "unknown_group":
				batch.Groups["new"] = []string{"outside"}
			}
			if _, err := CheckBatch(batch); err == nil {
				t.Fatal("invalid batch accepted")
			}
		})
	}
}
