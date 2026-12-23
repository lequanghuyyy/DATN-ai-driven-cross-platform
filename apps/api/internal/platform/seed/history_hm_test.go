package seed

import (
	"testing"
	"time"
)

func TestRecentSalesUsesCalendarDaysAndKeepsAllRowsOnBoundary(t *testing.T) {
	sales := []HistorySale{{Date: day("2020-09-21")}, {Date: day("2020-09-22")}, {Date: day("2020-09-19")}, {Date: day("2020-09-21")}}
	got, err := recentSales(sales, 2)
	if err != nil || len(got) != 3 || got[0].Date != sales[0].Date || got[1].Date != sales[1].Date || got[2].Date != sales[3].Date {
		t.Fatalf("selected %+v, %v", got, err)
	}
	if all, err := recentSales(sales, 0); err != nil || len(all) != 4 {
		t.Fatal("default must keep full history")
	}
	if _, err := recentSales(sales, -1); err == nil {
		t.Fatal("invalid window accepted")
	}
}

func day(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestShiftKeepsWeekdaysAndNeverGoesBack(t *testing.T) {
	last := day("2020-09-22") // a Tuesday
	if got := ShiftDays(last, day("2026-12-18")); got%7 != 0 || last.AddDate(0, 0, got).Weekday() != time.Tuesday {
		t.Fatalf("shift %d does not keep the weekday", got)
	}
	if got := last.AddDate(0, 0, ShiftDays(last, day("2026-12-18"))); got != day("2026-12-15") {
		t.Fatalf("the last day lands on %s, want the Tuesday on or before the end", got.Format("2006-01-02"))
	}
	if got := ShiftDays(last, day("2020-01-01")); got != 0 {
		t.Fatalf("history must never move backwards, got %d", got)
	}
}

func TestRepeatLastDaysCopiesTheSameWeekdaysOfTheWeekBefore(t *testing.T) {
	last := day("2020-09-22")
	sales := []HistorySale{
		{Date: day("2020-09-15"), SKU: "A", Units: 9, UnitPrice: 100}, // exactly a week before the last day: not part of a 3-day gap
		{Date: day("2020-09-16"), SKU: "A", Units: 4, UnitPrice: 100},
		{Date: day("2020-09-16"), SKU: "B", Units: 1, UnitPrice: 250},
		{Date: day("2020-09-18"), SKU: "A", Units: 2, UnitPrice: 100},
		{Date: day("2020-09-19"), SKU: "A", Units: 7, UnitPrice: 100}, // fourth day after: outside a 3-day gap
		{Date: day("2020-09-22"), SKU: "A", Units: 5, UnitPrice: 100},
	}
	extra := RepeatLastDays(sales, last, 3)
	if len(extra) != 3 {
		t.Fatalf("three sales fall on the three repeated days, got %d: %+v", len(extra), extra)
	}
	want := map[string]int64{"2020-09-23/A": 4, "2020-09-23/B": 1, "2020-09-25/A": 2}
	for _, sale := range extra {
		key := sale.Date.Format("2006-01-02") + "/" + sale.SKU
		if want[key] != sale.Units {
			t.Fatalf("unexpected repeated sale %s = %d", key, sale.Units)
		}
		if !sale.Date.After(last) || sale.Date.After(last.AddDate(0, 0, 3)) {
			t.Fatalf("%s is outside the gap", key)
		}
		delete(want, key)
	}
	if len(want) != 0 {
		t.Fatalf("missing repeated sales: %v", want)
	}
	if sales[1].Date != day("2020-09-16") {
		t.Fatal("the original history must not be changed")
	}
	for _, gap := range []int{0, -1, 7, 30} {
		if got := RepeatLastDays(sales, last, gap); got != nil {
			t.Fatalf("a gap of %d days is not something a whole-week shift leaves; nothing should be repeated, got %d", gap, len(got))
		}
	}
}
