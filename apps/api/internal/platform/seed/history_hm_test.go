package seed

import (
	"strings"
	"testing"
	"time"
)

func day(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestShiftDaysIsAWholeNumberOfWeeksAndNeverNegative(t *testing.T) {
	last := day("2020-09-22")
	end := day("2026-10-25")
	shift := ShiftDays(last, end)
	if shift%7 != 0 || shift <= 0 {
		t.Fatalf("shift = %d, want a positive multiple of 7", shift)
	}
	shifted := last.AddDate(0, 0, shift)
	if shifted.After(end) || end.Sub(shifted) >= 7*24*time.Hour {
		t.Fatalf("shifted last day %v should land within a week before %v", shifted, end)
	}
	if shifted.Weekday() != last.Weekday() {
		t.Fatalf("weekday changed: %v -> %v", last.Weekday(), shifted.Weekday())
	}
	if ShiftDays(day("2030-01-01"), end) != 0 {
		t.Fatal("history already in the future must not be moved backwards")
	}
}

func TestReadHistoryCSVParsesAndRejectsMalformedRows(t *testing.T) {
	good := "date,sku,qty,orders,unit_price,returned_qty\n2020-09-21,HM-1-BLACK,3,3,390000,0\n2020-09-22,HM-1-BLACK,1,1,380000,0\n"
	sales, err := ReadHistoryCSV(strings.NewReader(good))
	if err != nil || len(sales) != 2 || sales[0].Units != 3 || sales[1].UnitPrice != 380000 || sales[0].SKU != "HM-1-BLACK" {
		t.Fatalf("sales=%+v err=%v", sales, err)
	}
	for name, body := range map[string]string{
		"missing column": "date,sku,qty\n2020-09-21,A,1\n",
		"bad date":       "date,sku,qty,unit_price\n21/09/2020,A,1,10\n",
		"zero qty":       "date,sku,qty,unit_price\n2020-09-21,A,0,10\n",
		"fractional qty": "date,sku,qty,unit_price\n2020-09-21,A,1.5,10\n",
		"negative price": "date,sku,qty,unit_price\n2020-09-21,A,1,-5\n",
		"empty sku":      "date,sku,qty,unit_price\n2020-09-21, ,1,10\n",
		"no rows":        "date,sku,qty,unit_price\n",
	} {
		if _, err := ReadHistoryCSV(strings.NewReader(body)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
