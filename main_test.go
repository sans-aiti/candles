package main

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func mustMonth(t *testing.T, value string) time.Time {
	t.Helper()
	month, err := parseMonth(value)
	if err != nil {
		t.Fatalf("parseMonth(%q): %v", value, err)
	}
	return month
}

func TestParseMonth(t *testing.T) {
	month, err := parseMonth("2026-07")
	if err != nil {
		t.Fatal(err)
	}
	if got := month.Format("2006-01-02"); got != "2026-07-01" {
		t.Fatalf("got %s", got)
	}
	if _, err := parseMonth("2026-7"); err == nil {
		t.Fatal("expected non-zero-padded month to fail")
	}
}

func TestBuildHalfYearBatchesAlignsCalendarSemesters(t *testing.T) {
	start := mustMonth(t, "2021-03")
	endExclusive := mustMonth(t, "2022-09")
	batches := buildBatches(start, endExclusive, 6)

	want := [][2]string{
		{"2021-03", "2021-07"},
		{"2021-07", "2022-01"},
		{"2022-01", "2022-07"},
		{"2022-07", "2022-09"},
	}
	if len(batches) != len(want) {
		t.Fatalf("got %d batches, want %d", len(batches), len(want))
	}
	for i, batch := range batches {
		got := [2]string{batch.Start.Format("2006-01"), batch.EndExclusive.Format("2006-01")}
		if got != want[i] {
			t.Fatalf("batch %d got %v, want %v", i, got, want[i])
		}
	}
}

func TestBuildMonthlyBatches(t *testing.T) {
	batches := buildBatches(mustMonth(t, "2025-11"), mustMonth(t, "2026-03"), 1)
	if len(batches) != 4 {
		t.Fatalf("got %d batches, want 4", len(batches))
	}
	for _, batch := range batches {
		if got := int(batch.EndExclusive.Sub(batch.Start).Hours() / 24); got < 28 || got > 31 {
			t.Fatalf("unexpected month length %d days", got)
		}
	}
}

func TestValidateTimeframesRequiresUniqueM1(t *testing.T) {
	if err := validateTimeframes([]Timeframe{{Name: "m1", Minutes: 1}, {Name: "h1", Minutes: 60}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := validateTimeframes([]Timeframe{{Name: "h1", Minutes: 60}}); err == nil {
		t.Fatal("expected missing m1 to fail")
	}
	if err := validateTimeframes([]Timeframe{{Name: "m1", Minutes: 1}, {Name: "m1", Minutes: 1}}); err == nil {
		t.Fatal("expected duplicate timeframe to fail")
	}
}

func TestMonthFromLegacyDate(t *testing.T) {
	if got := monthFromLegacyDate("2025-10-31"); got != "2025-10" {
		t.Fatalf("got %q", got)
	}
	if got := monthFromLegacyDate("bad"); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestAggregationQueriesIncludeAskOHLCAndSpreadDistribution(t *testing.T) {
	columns := []string{"ask_open", "ask_high", "ask_low", "ask_close", "median_spread", "stddev_spread"}
	queries := map[string]string{
		"m1":     m1AggregationQuery,
		"higher": higherTimeframeAggregationQuery,
	}

	for name, query := range queries {
		t.Run(name, func(t *testing.T) {
			for _, column := range columns {
				if !strings.Contains(query, column) {
					t.Errorf("query does not contain %s", column)
				}
			}
		})
	}
}

func TestAggregationQueriesExplain(t *testing.T) {
	if os.Getenv("CANDLE_INTEGRATION") != "1" {
		t.Skip("set CANDLE_INTEGRATION=1 to validate SQL against ClickHouse")
	}

	port, err := strconv.Atoi(os.Getenv("CLICKHOUSE_PORT"))
	if err != nil {
		t.Fatalf("CLICKHOUSE_PORT: %v", err)
	}
	maxMemory, err := strconv.ParseUint(os.Getenv("MAX_MEMORY_USAGE"), 10, 64)
	if err != nil {
		t.Fatalf("MAX_MEMORY_USAGE: %v", err)
	}
	cfg := Config{
		ClickHouseHost: os.Getenv("CLICKHOUSE_HOST"),
		ClickHousePort: port,
		ClickHouseUser: os.Getenv("CLICKHOUSE_USER"),
		ClickHousePass: os.Getenv("CLICKHOUSE_PASSWORD"),
		ClickHouseDB:   os.Getenv("CLICKHOUSE_DB"),
		MaxThreads:     2,
		MaxMemory:      maxMemory,
	}
	db, err := connectToClickHouse(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	start := time.Date(2021, time.January, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0)
	tests := []struct {
		name  string
		query string
		args  []any
	}{
		{name: "source validation", query: sourceStatsQuery, args: []any{onlySupportedInstrument, start, end, onlySupportedInstrument, start, end}},
		{name: "m1", query: m1AggregationQuery, args: []any{onlySupportedInstrument, start, end}},
		{name: "higher", query: higherTimeframeAggregationQuery, args: []any{onlySupportedInstrument, start, end, onlySupportedInstrument, start, end}},
		{name: "candle validation", query: candleValidationQuery, args: []any{onlySupportedInstrument, start, end}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			bodyIndex := strings.Index(test.query, "\n\tWITH\n")
			if bodyIndex < 0 {
				bodyIndex = strings.Index(test.query, "\n\tSELECT\n")
			}
			if bodyIndex < 0 {
				t.Fatal("query has no WITH or SELECT body")
			}
			selectQuery := test.query[bodyIndex+1:]
			rows, err := db.QueryContext(context.Background(), "EXPLAIN PLAN "+selectQuery, test.args...)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			for rows.Next() {
				var line string
				if err := rows.Scan(&line); err != nil {
					t.Fatal(err)
				}
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
