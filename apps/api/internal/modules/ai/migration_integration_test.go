//go:build integration

package ai

import (
	"context"
	"os"
	"strings"
	"testing"
)

// The AI settings migration must be reversible and re-appliable: a rollback that leaves a table behind, or a Down that
// cannot be followed by an Up, is found out at the worst moment.
func TestTheSettingsMigrationRollsBackAndAppliesAgain(t *testing.T) {
	d := fixture(t)
	raw, err := os.ReadFile("../../../db/migrations/00110_ai_feature_settings.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	upPart, downPart, ok := strings.Cut(text, "-- +goose Down")
	if !ok {
		t.Fatal("migration has no Down section")
	}
	up := strings.Replace(upPart, "-- +goose Up", "", 1)
	ctx := context.Background()

	exists := func(table string) bool {
		var n int
		if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = $1`, table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}
	hasColumn := func() bool {
		var n int
		if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'ai_forecast_runs' AND column_name = 'requested_option'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}
	tables := []string{"ai_feature_settings", "ai_feature_setting_events", "ai_allocation_proposals"}
	for _, table := range tables {
		if !exists(table) {
			t.Fatalf("%s should exist after the migrations ran", table)
		}
	}
	if !hasColumn() {
		t.Fatal("requested_option should exist after the migrations ran")
	}

	// Later migrations hang tables off ai_allocation_proposals; this test rolls back only the settings migration, so
	// those dependants are removed first, exactly as rolling the later migrations back would do.
	if _, err := d.Pool.Exec(ctx, `DROP TABLE IF EXISTS ai_sku_mode_decisions, ai_sku_transfer_decisions, ai_sku_forecasts`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(ctx, downPart); err != nil {
		t.Fatalf("Down failed: %v", err)
	}
	for _, table := range tables {
		if exists(table) {
			t.Fatalf("%s survived the rollback", table)
		}
	}
	if hasColumn() {
		t.Fatal("requested_option survived the rollback")
	}

	if _, err := d.Pool.Exec(ctx, up); err != nil {
		t.Fatalf("Up after Down failed: %v", err)
	}
	for _, table := range tables {
		if !exists(table) {
			t.Fatalf("%s is missing after applying the migration again", table)
		}
	}
	if !hasColumn() {
		t.Fatal("requested_option is missing after applying the migration again")
	}
}
