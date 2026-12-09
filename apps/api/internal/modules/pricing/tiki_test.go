package pricing

import "testing"

func TestTikiLocalPriceRequiresExactPositiveWholeVND(t *testing.T) {
	for value, valid := range map[string]bool{
		"1": true, "90071992547409": true, "0": false, "-1": false, "1.25": false,
		"1e3": false, "01": false, "9007199254740993": false, "NaN": false,
	} {
		if tikiAmountPattern.MatchString(value) != valid {
			t.Fatalf("incorrect Tiki amount validity: %s", value)
		}
	}
}
