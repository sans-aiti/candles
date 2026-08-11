package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/joho/godotenv"
)

const (
	colorReset  = "\033[0m"
	colorRed    = "\033[31m"
	colorGreen  = "\033[32m"
	colorYellow = "\033[33m"
	colorCyan   = "\033[36m"

	onlySupportedInstrument = "XAUUSD"
)

type Config struct {
	ClickHouseHost string
	ClickHousePort int
	ClickHouseUser string
	ClickHousePass string
	ClickHouseDB   string
	Instrument     string
	StartMonth     time.Time
	EndMonth       time.Time
	BatchMonths    int
	MaxThreads     int
	MaxMemory      uint64
	ReportPath     string
}

type Timeframe struct {
	Name    string
	Minutes uint16
}

type MonthRange struct {
	Start        time.Time
	EndExclusive time.Time
}

type SourceStats struct {
	StatusHours uint64
	StatusTicks uint64
	Rows        uint64
	Unique      uint64
	Invalid     uint64
	BidVolume   uint64
	AskVolume   uint64
}

type TimeframeStats struct {
	Name      string
	Rows      uint64
	Unique    uint64
	TickCount uint64
	BidVolume uint64
	AskVolume uint64
	Invalid   uint64
}

type MonthResult struct {
	Month       string
	Ticks       uint64
	M1Candles   uint64
	AllCandles  uint64
	Timeframes  int
	WasSkipped  bool
	ElapsedTime time.Duration
}

func main() {
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)
	started := time.Now()

	if err := godotenv.Load(); err != nil {
		log.Printf(colorYellow + "[WARN] .env not found; using OS environment" + colorReset)
	}

	cfg, err := loadConfigFromEnv()
	if err != nil {
		log.Fatalf(colorRed+"[FATAL] Configuration error: %v"+colorReset, err)
	}

	db, err := connectToClickHouse(cfg)
	if err != nil {
		log.Fatalf(colorRed+"[FATAL] ClickHouse connection failed: %v"+colorReset, err)
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			log.Printf(colorYellow+"[WARN] ClickHouse close failed: %v"+colorReset, closeErr)
		}
	}()

	if err := runBackfill(context.Background(), db, cfg); err != nil {
		log.Fatalf(colorRed+"[FATAL] Candle backfill failed: %v"+colorReset, err)
	}

	log.Printf(colorGreen+"[RANGE_OK] Instrument=%s Start=%s End=%s Elapsed=%s"+colorReset,
		cfg.Instrument,
		cfg.StartMonth.Format("2006-01"),
		cfg.EndMonth.Format("2006-01"),
		time.Since(started).Round(time.Second),
	)
}

func loadConfigFromEnv() (Config, error) {
	cfg := Config{
		ClickHouseHost: getEnv("CLICKHOUSE_HOST", "localhost"),
		ClickHouseDB:   getEnv("CLICKHOUSE_DB", "geonera"),
		ClickHouseUser: getEnv("CLICKHOUSE_USER", "default"),
		Instrument:     strings.ToUpper(strings.TrimSpace(getEnv("INSTRUMENT", onlySupportedInstrument))),
		ReportPath:     strings.TrimSpace(os.Getenv("REPORT_PATH")),
	}

	if cfg.Instrument != onlySupportedInstrument {
		return Config{}, fmt.Errorf("this backfill is intentionally restricted to %s, got %q", onlySupportedInstrument, cfg.Instrument)
	}

	port, err := parsePositiveInt(getEnv("CLICKHOUSE_PORT", "9000"), "CLICKHOUSE_PORT")
	if err != nil {
		return Config{}, err
	}
	cfg.ClickHousePort = port

	batchMonths, err := parsePositiveInt(getEnv("BATCH_MONTHS", "6"), "BATCH_MONTHS")
	if err != nil {
		return Config{}, err
	}
	if batchMonths != 1 && batchMonths != 6 {
		return Config{}, fmt.Errorf("BATCH_MONTHS must be 1 or 6, got %d", batchMonths)
	}
	cfg.BatchMonths = batchMonths

	maxThreads, err := parsePositiveInt(getEnv("MAX_THREADS", "2"), "MAX_THREADS")
	if err != nil {
		return Config{}, err
	}
	cfg.MaxThreads = maxThreads

	maxMemory, err := strconv.ParseUint(getEnv("MAX_MEMORY_USAGE", "4294967296"), 10, 64)
	if err != nil || maxMemory == 0 {
		return Config{}, fmt.Errorf("MAX_MEMORY_USAGE must be a positive integer in bytes")
	}
	cfg.MaxMemory = maxMemory

	startText := strings.TrimSpace(os.Getenv("START_MONTH"))
	endText := strings.TrimSpace(os.Getenv("END_MONTH"))
	if startText == "" {
		startText = monthFromLegacyDate(os.Getenv("START_DATE"))
	}
	if endText == "" {
		endText = monthFromLegacyDate(os.Getenv("END_DATE"))
	}
	if startText == "" || endText == "" {
		return Config{}, fmt.Errorf("START_MONTH and END_MONTH are required in YYYY-MM format")
	}

	cfg.StartMonth, err = parseMonth(startText)
	if err != nil {
		return Config{}, fmt.Errorf("invalid START_MONTH: %w", err)
	}
	cfg.EndMonth, err = parseMonth(endText)
	if err != nil {
		return Config{}, fmt.Errorf("invalid END_MONTH: %w", err)
	}
	if cfg.StartMonth.After(cfg.EndMonth) {
		return Config{}, fmt.Errorf("START_MONTH must not be after END_MONTH")
	}

	cfg.ClickHousePass = os.Getenv("CLICKHOUSE_PASSWORD")
	if passwordFile := strings.TrimSpace(os.Getenv("CLICKHOUSE_PASSWORD_FILE")); passwordFile != "" {
		password, readErr := os.ReadFile(passwordFile)
		if readErr != nil {
			return Config{}, fmt.Errorf("read CLICKHOUSE_PASSWORD_FILE: %w", readErr)
		}
		cfg.ClickHousePass = strings.TrimSpace(string(password))
	}

	return cfg, nil
}

func parsePositiveInt(value, name string) (int, error) {
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("%s must be a positive integer, got %q", name, value)
	}
	return parsed, nil
}

func monthFromLegacyDate(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 7 {
		return value[:7]
	}
	return ""
}

func parseMonth(value string) (time.Time, error) {
	month, err := time.ParseInLocation("2006-01", value, time.UTC)
	if err != nil {
		return time.Time{}, fmt.Errorf("expected YYYY-MM, got %q: %w", value, err)
	}
	return month, nil
}

func getEnv(key, fallback string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return fallback
}

func connectToClickHouse(cfg Config) (*sql.DB, error) {
	db := clickhouse.OpenDB(&clickhouse.Options{
		Addr: []string{fmt.Sprintf("%s:%d", cfg.ClickHouseHost, cfg.ClickHousePort)},
		Auth: clickhouse.Auth{
			Database: cfg.ClickHouseDB,
			Username: cfg.ClickHouseUser,
			Password: cfg.ClickHousePass,
		},
		DialTimeout: 10 * time.Second,
		Settings: clickhouse.Settings{
			"max_threads":      cfg.MaxThreads,
			"max_memory_usage": cfg.MaxMemory,
		},
	})
	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(2)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		return nil, err
	}
	return db, nil
}

func runBackfill(ctx context.Context, db *sql.DB, cfg Config) error {
	timeframes, err := fetchActiveTimeframes(ctx, db)
	if err != nil {
		return err
	}
	if err := validateTimeframes(timeframes); err != nil {
		return err
	}

	report, err := newReport(cfg.ReportPath)
	if err != nil {
		return err
	}
	if report != nil {
		defer report.Close()
	}

	endExclusive := cfg.EndMonth.AddDate(0, 1, 0)
	batches := buildBatches(cfg.StartMonth, endExclusive, cfg.BatchMonths)
	log.Printf(colorCyan+"[RANGE_START] Instrument=%s Start=%s End=%s BatchMonths=%d Timeframes=%d"+colorReset,
		cfg.Instrument, cfg.StartMonth.Format("2006-01"), cfg.EndMonth.Format("2006-01"), cfg.BatchMonths, len(timeframes))

	for _, batch := range batches {
		log.Printf(colorCyan+"[BATCH_START] Start=%s End=%s"+colorReset,
			batch.Start.Format("2006-01"), batch.EndExclusive.AddDate(0, -1, 0).Format("2006-01"))

		for month := batch.Start; month.Before(batch.EndExclusive); month = month.AddDate(0, 1, 0) {
			result, processErr := processMonth(ctx, db, cfg, timeframes, month)
			if processErr != nil {
				return processErr
			}
			if report != nil {
				if err := report.Write(result); err != nil {
					return err
				}
			}
		}
		if err := generateAndValidateWeekly(ctx, db, cfg, batch.Start, batch.EndExclusive); err != nil {
			return fmt.Errorf("weekly validation for batch %s to %s: %w",
				batch.Start.Format("2006-01"), batch.EndExclusive.AddDate(0, -1, 0).Format("2006-01"), err)
		}

		log.Printf(colorGreen+"[BATCH_OK] Start=%s End=%s"+colorReset,
			batch.Start.Format("2006-01"), batch.EndExclusive.AddDate(0, -1, 0).Format("2006-01"))
	}
	return nil
}

func buildBatches(start, endExclusive time.Time, batchMonths int) []MonthRange {
	var batches []MonthRange
	for cursor := start; cursor.Before(endExclusive); {
		var next time.Time
		if batchMonths == 1 {
			next = cursor.AddDate(0, 1, 0)
		} else if cursor.Month() <= time.June {
			next = time.Date(cursor.Year(), time.July, 1, 0, 0, 0, 0, time.UTC)
		} else {
			next = time.Date(cursor.Year()+1, time.January, 1, 0, 0, 0, 0, time.UTC)
		}
		if next.After(endExclusive) {
			next = endExclusive
		}
		batches = append(batches, MonthRange{Start: cursor, EndExclusive: next})
		cursor = next
	}
	return batches
}

func fetchActiveTimeframes(ctx context.Context, db *sql.DB) ([]Timeframe, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT toString(name), minutes
		FROM geonera.timeframes
		WHERE is_active = true AND name != 'w1'
		ORDER BY minutes
	`)
	if err != nil {
		return nil, fmt.Errorf("fetch active timeframes: %w", err)
	}
	defer rows.Close()

	var result []Timeframe
	for rows.Next() {
		var timeframe Timeframe
		if err := rows.Scan(&timeframe.Name, &timeframe.Minutes); err != nil {
			return nil, err
		}
		result = append(result, timeframe)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func validateTimeframes(timeframes []Timeframe) error {
	if len(timeframes) == 0 {
		return fmt.Errorf("no active non-weekly timeframes found")
	}
	foundM1 := false
	seen := make(map[string]struct{}, len(timeframes))
	for _, timeframe := range timeframes {
		if timeframe.Name == "m1" && timeframe.Minutes == 1 {
			foundM1 = true
		}
		if _, exists := seen[timeframe.Name]; exists {
			return fmt.Errorf("duplicate active timeframe %s", timeframe.Name)
		}
		seen[timeframe.Name] = struct{}{}
	}
	if !foundM1 {
		return fmt.Errorf("active m1 timeframe is required")
	}
	return nil
}

func processMonth(ctx context.Context, db *sql.DB, cfg Config, timeframes []Timeframe, month time.Time) (MonthResult, error) {
	started := time.Now()
	endExclusive := month.AddDate(0, 1, 0)
	key := month.Format("2006-01")
	log.Printf(colorCyan+"[MONTH_START] Month=%s"+colorReset, key)

	source, err := loadAndValidateSourceStats(ctx, db, cfg.Instrument, month, endExclusive)
	if err != nil {
		return MonthResult{}, fmt.Errorf("source validation %s: %w", key, err)
	}

	completed, err := isMonthCompleted(ctx, db, cfg.Instrument, month, endExclusive, len(timeframes))
	if err != nil {
		return MonthResult{}, err
	}
	if completed {
		stats, validationErr := validateCandleMonth(ctx, db, cfg.Instrument, month, endExclusive, timeframes, source)
		if validationErr == nil {
			result := monthResult(key, source, stats, true, time.Since(started))
			log.Printf(colorGreen+"[MONTH_SKIP] Month=%s Ticks=%d Candles=%d Timeframes=%d"+colorReset,
				key, result.Ticks, result.AllCandles, result.Timeframes)
			return result, nil
		}
		log.Printf(colorYellow+"[MONTH_REBUILD] Month=%s Reason=%v"+colorReset, key, validationErr)
	}

	if _, err := db.ExecContext(ctx, m1AggregationQuery, cfg.Instrument, month, endExclusive); err != nil {
		return MonthResult{}, fmt.Errorf("generate m1 for %s: %w", key, err)
	}
	if _, err := db.ExecContext(ctx, higherTimeframeAggregationQuery, cfg.Instrument, month, endExclusive); err != nil {
		return MonthResult{}, fmt.Errorf("generate higher timeframes for %s: %w", key, err)
	}

	stats, err := validateCandleMonth(ctx, db, cfg.Instrument, month, endExclusive, timeframes, source)
	if err != nil {
		return MonthResult{}, fmt.Errorf("candle validation %s: %w", key, err)
	}
	if err := markMonthCompleted(ctx, db, cfg.Instrument, month, endExclusive); err != nil {
		return MonthResult{}, fmt.Errorf("mark month completed %s: %w", key, err)
	}

	result := monthResult(key, source, stats, false, time.Since(started))
	log.Printf(colorGreen+"[MONTH_OK] Month=%s Ticks=%d M1=%d Candles=%d Timeframes=%d Elapsed=%s"+colorReset,
		key, result.Ticks, result.M1Candles, result.AllCandles, result.Timeframes, result.ElapsedTime.Round(time.Millisecond))
	return result, nil
}

func monthResult(key string, source SourceStats, stats []TimeframeStats, skipped bool, elapsed time.Duration) MonthResult {
	result := MonthResult{Month: key, Ticks: source.Rows, Timeframes: len(stats), WasSkipped: skipped, ElapsedTime: elapsed}
	for _, stat := range stats {
		result.AllCandles += stat.Rows
		if stat.Name == "m1" {
			result.M1Candles = stat.Rows
		}
	}
	return result
}

func loadAndValidateSourceStats(ctx context.Context, db *sql.DB, instrument string, start, endExclusive time.Time) (SourceStats, error) {
	var stats SourceStats
	err := db.QueryRowContext(ctx, sourceStatsQuery, instrument, start, endExclusive, instrument, start, endExclusive).Scan(
		&stats.StatusHours,
		&stats.StatusTicks,
		&stats.Rows,
		&stats.Unique,
		&stats.Invalid,
		&stats.BidVolume,
		&stats.AskVolume,
	)
	if err != nil {
		return SourceStats{}, err
	}
	expectedHours := uint64(endExclusive.Sub(start).Hours())
	if stats.StatusHours != expectedHours {
		return SourceStats{}, fmt.Errorf("ticks_status hours=%d expected=%d", stats.StatusHours, expectedHours)
	}
	if stats.StatusTicks != stats.Rows || stats.Rows != stats.Unique {
		return SourceStats{}, fmt.Errorf("status_ticks=%d rows=%d unique=%d", stats.StatusTicks, stats.Rows, stats.Unique)
	}
	if stats.Invalid != 0 {
		return SourceStats{}, fmt.Errorf("invalid ticks=%d", stats.Invalid)
	}
	return stats, nil
}

func isMonthCompleted(ctx context.Context, db *sql.DB, instrument string, start, endExclusive time.Time, timeframeCount int) (bool, error) {
	var completed uint64
	err := db.QueryRowContext(ctx, `
		SELECT uniqExact((day_timestamp, timeframe))
		FROM geonera.candles_status FINAL
		WHERE instrument = ?
		  AND status = 'completed'
		  AND timeframe IN (SELECT name FROM geonera.timeframes WHERE is_active = true AND name != 'w1')
		  AND day_timestamp >= ? AND day_timestamp < ?
	`, instrument, start, endExclusive).Scan(&completed)
	if err != nil {
		return false, fmt.Errorf("check month status: %w", err)
	}
	expectedDays := int(endExclusive.Sub(start).Hours() / 24)
	return completed == uint64(expectedDays*timeframeCount), nil
}

func validateCandleMonth(ctx context.Context, db *sql.DB, instrument string, start, endExclusive time.Time, timeframes []Timeframe, source SourceStats) ([]TimeframeStats, error) {
	rows, err := db.QueryContext(ctx, candleValidationQuery, instrument, start, endExclusive)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	statsByName := make(map[string]TimeframeStats, len(timeframes))
	for rows.Next() {
		var stat TimeframeStats
		if err := rows.Scan(&stat.Name, &stat.Rows, &stat.Unique, &stat.TickCount, &stat.BidVolume, &stat.AskVolume, &stat.Invalid); err != nil {
			return nil, err
		}
		statsByName[stat.Name] = stat
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	result := make([]TimeframeStats, 0, len(timeframes))
	for _, timeframe := range timeframes {
		stat, exists := statsByName[timeframe.Name]
		if !exists {
			return nil, fmt.Errorf("missing timeframe %s", timeframe.Name)
		}
		if stat.Rows != stat.Unique || stat.TickCount != source.Rows || stat.BidVolume != source.BidVolume || stat.AskVolume != source.AskVolume || stat.Invalid != 0 {
			return nil, fmt.Errorf("timeframe %s rows=%d unique=%d tick_count=%d/%d bid_volume=%d/%d ask_volume=%d/%d invalid=%d",
				stat.Name, stat.Rows, stat.Unique, stat.TickCount, source.Rows,
				stat.BidVolume, source.BidVolume, stat.AskVolume, source.AskVolume, stat.Invalid)
		}
		result = append(result, stat)
	}
	if len(statsByName) != len(timeframes) {
		return nil, fmt.Errorf("unexpected timeframe count=%d expected=%d", len(statsByName), len(timeframes))
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result, nil
}

func markMonthCompleted(ctx context.Context, db *sql.DB, instrument string, start, endExclusive time.Time) error {
	days := uint64(endExclusive.Sub(start).Hours() / 24)
	_, err := db.ExecContext(ctx, `
		INSERT INTO geonera.candles_status
		    (instrument, timeframe, day_timestamp, status, version)
		SELECT
		    ?, tf.name, addDays(toDateTime(?), n.number), 'completed', now64(3)
		FROM numbers(?) AS n
		CROSS JOIN (
		    SELECT name FROM geonera.timeframes WHERE is_active = true AND name != 'w1'
		) AS tf
	`, instrument, start, days)
	return err
}

func generateAndValidateWeekly(ctx context.Context, db *sql.DB, cfg Config, start, endExclusive time.Time) error {
	weekStart := startOfWeek(start)
	weekEnd := startOfWeek(endExclusive.Add(-time.Nanosecond)).AddDate(0, 0, 7)
	log.Printf(colorCyan+"[W1_START] Start=%s EndExclusive=%s"+colorReset, weekStart.Format("2006-01-02"), weekEnd.Format("2006-01-02"))

	if _, err := db.ExecContext(ctx, weeklyAggregationQuery, cfg.Instrument, weekStart, weekEnd); err != nil {
		return fmt.Errorf("generate w1: %w", err)
	}

	var d1Ticks, d1BidVolume, d1AskVolume uint64
	if err := db.QueryRowContext(ctx, `
		SELECT sum(tick_count), sum(total_bid_volume), sum(total_ask_volume)
		FROM geonera.candles FINAL
		WHERE instrument = ? AND timeframe = 'd1' AND timestamp >= ? AND timestamp < ?
	`, cfg.Instrument, weekStart, weekEnd).Scan(&d1Ticks, &d1BidVolume, &d1AskVolume); err != nil {
		return err
	}

	var rows, unique, ticks, bidVolume, askVolume, invalid uint64
	if err := db.QueryRowContext(ctx, `
		SELECT count(), uniqExact(timestamp), sum(tick_count), sum(total_bid_volume), sum(total_ask_volume),
		       countIf(tick_count = 0 OR low > high OR open < low OR open > high OR close < low OR close > high OR min_spread < 0 OR min_spread > avg_spread OR avg_spread > max_spread)
		FROM geonera.candles FINAL
		WHERE instrument = ? AND timeframe = 'w1' AND timestamp >= ? AND timestamp < ?
	`, cfg.Instrument, weekStart, weekEnd).Scan(&rows, &unique, &ticks, &bidVolume, &askVolume, &invalid); err != nil {
		return err
	}

	if rows != unique || ticks != d1Ticks || bidVolume != d1BidVolume || askVolume != d1AskVolume || invalid != 0 {
		return fmt.Errorf("w1 validation rows=%d unique=%d ticks=%d/%d bid_volume=%d/%d ask_volume=%d/%d invalid=%d",
			rows, unique, ticks, d1Ticks, bidVolume, d1BidVolume, askVolume, d1AskVolume, invalid)
	}
	log.Printf(colorGreen+"[W1_OK] Candles=%d Ticks=%d"+colorReset, rows, ticks)
	return nil
}

func startOfWeek(value time.Time) time.Time {
	value = value.UTC()
	daysSinceMonday := (int(value.Weekday()) + 6) % 7
	date := time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
	return date.AddDate(0, 0, -daysSinceMonday)
}

type reportWriter struct {
	file *os.File
}

func newReport(path string) (*reportWriter, error) {
	if path == "" {
		return nil, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	file, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	if _, err := fmt.Fprintln(file, "month\tticks\tm1_candles\tall_candles\ttimeframes\tskipped\telapsed_ms"); err != nil {
		file.Close()
		return nil, err
	}
	return &reportWriter{file: file}, nil
}

func (writer *reportWriter) Write(result MonthResult) error {
	if _, err := fmt.Fprintf(writer.file, "%s\t%d\t%d\t%d\t%d\t%t\t%d\n",
		result.Month, result.Ticks, result.M1Candles, result.AllCandles, result.Timeframes, result.WasSkipped, result.ElapsedTime.Milliseconds()); err != nil {
		return err
	}
	return writer.file.Sync()
}

func (writer *reportWriter) Close() error {
	return writer.file.Close()
}

const sourceStatsQuery = `
	SELECT
	    s.status_hours,
	    s.status_ticks,
	    t.rows,
	    t.unique_timestamps,
	    t.invalid,
	    t.bid_volume,
	    t.ask_volume
	FROM (
	    SELECT count() AS status_hours, sum(tick_count) AS status_ticks
	    FROM geonera.ticks_status FINAL
	    WHERE instrument = ? AND status = 'completed'
	      AND hour_timestamp >= ? AND hour_timestamp < ?
	) AS s
	CROSS JOIN (
	    SELECT
	        count() AS rows,
	        uniqExact(timestamp) AS unique_timestamps,
	        countIf(bid <= 0 OR ask <= 0 OR ask < bid) AS invalid,
	        sum(toUInt64(bid_volume)) AS bid_volume,
	        sum(toUInt64(ask_volume)) AS ask_volume
	    FROM geonera.ticks FINAL
	    WHERE instrument = ? AND timestamp >= ? AND timestamp < ?
	) AS t
`

const m1AggregationQuery = `
	INSERT INTO geonera.candles (
	    timestamp, instrument, timeframe, open, high, low, close, tick_count,
	    min_spread, max_spread, avg_spread, total_bid_volume, total_ask_volume, vwap, version
	)
	SELECT
	    toStartOfMinute(t.timestamp) AS candle_timestamp,
	    t.instrument,
	    'm1' AS timeframe,
	    argMin(t.bid, t.timestamp) AS open,
	    max(t.bid) AS high,
	    min(t.bid) AS low,
	    argMax(t.bid, t.timestamp) AS close,
	    count() AS tick_count,
	    min(t.ask - t.bid) AS min_spread,
	    max(t.ask - t.bid) AS max_spread,
	    sum(toDecimal128(t.ask - t.bid, 5)) / count() AS avg_spread,
	    sum(toUInt64(t.bid_volume)) AS total_bid_volume,
	    sum(toUInt64(t.ask_volume)) AS total_ask_volume,
	    if(
	        sum(toUInt64(t.bid_volume) + toUInt64(t.ask_volume)) > 0,
	        sum(toDecimal128((t.bid + t.ask) / 2, 5) * (toUInt64(t.bid_volume) + toUInt64(t.ask_volume))) /
	            sum(toUInt64(t.bid_volume) + toUInt64(t.ask_volume)),
	        0
	    ) AS vwap,
	    now64(3) AS version
	FROM geonera.ticks AS t FINAL
	WHERE t.instrument = ? AND t.timestamp >= ? AND t.timestamp < ?
	GROUP BY candle_timestamp, t.instrument
	ORDER BY candle_timestamp
`

const higherTimeframeAggregationQuery = `
	INSERT INTO geonera.candles (
	    timestamp, instrument, timeframe, open, high, low, close, tick_count,
	    min_spread, max_spread, avg_spread, total_bid_volume, total_ask_volume, vwap, version
	)
	SELECT
	    toDateTime(intDiv(toUnixTimestamp(c.timestamp), tf.minutes * 60) * (tf.minutes * 60)) AS candle_timestamp,
	    c.instrument,
	    tf.name AS timeframe,
	    argMin(c.open, c.timestamp) AS open,
	    max(c.high) AS high,
	    min(c.low) AS low,
	    argMax(c.close, c.timestamp) AS close,
	    sum(toUInt64(c.tick_count)) AS tick_count,
	    min(c.min_spread) AS min_spread,
	    max(c.max_spread) AS max_spread,
	    sum(toDecimal128(c.avg_spread, 5) * toUInt64(c.tick_count)) / sum(toUInt64(c.tick_count)) AS avg_spread,
	    sum(c.total_bid_volume) AS total_bid_volume,
	    sum(c.total_ask_volume) AS total_ask_volume,
	    if(
	        sum(c.total_bid_volume + c.total_ask_volume) > 0,
	        sum(toDecimal128(c.vwap, 5) * (c.total_bid_volume + c.total_ask_volume)) /
	            sum(c.total_bid_volume + c.total_ask_volume),
	        0
	    ) AS vwap,
	    now64(3) AS version
	FROM geonera.candles AS c FINAL
	CROSS JOIN (
	    SELECT name, minutes
	    FROM geonera.timeframes
	    WHERE is_active = true AND name NOT IN ('m1', 'w1')
	) AS tf
	WHERE c.instrument = ? AND c.timeframe = 'm1' AND c.timestamp >= ? AND c.timestamp < ?
	GROUP BY candle_timestamp, c.instrument, tf.name
	ORDER BY candle_timestamp
`

const candleValidationQuery = `
	SELECT
	    toString(c.timeframe),
	    count() AS rows,
	    uniqExact(c.timestamp) AS unique_timestamps,
	    sum(toUInt64(c.tick_count)) AS source_tick_count,
	    sum(c.total_bid_volume) AS bid_volume,
	    sum(c.total_ask_volume) AS ask_volume,
	    countIf(
	        c.tick_count = 0 OR
	        c.low > c.high OR c.open < c.low OR c.open > c.high OR c.close < c.low OR c.close > c.high OR
	        c.min_spread < 0 OR c.min_spread > c.avg_spread OR c.avg_spread > c.max_spread
	    ) AS invalid
	FROM geonera.candles AS c FINAL
	WHERE c.instrument = ? AND c.timeframe != 'w1' AND c.timestamp >= ? AND c.timestamp < ?
	GROUP BY c.timeframe
`

const weeklyAggregationQuery = `
	INSERT INTO geonera.candles (
	    timestamp, instrument, timeframe, open, high, low, close, tick_count,
	    min_spread, max_spread, avg_spread, total_bid_volume, total_ask_volume, vwap, version
	)
	SELECT
	    toStartOfWeek(c.timestamp, 1) AS candle_timestamp,
	    c.instrument,
	    'w1' AS timeframe,
	    argMin(c.open, c.timestamp) AS open,
	    max(c.high) AS high,
	    min(c.low) AS low,
	    argMax(c.close, c.timestamp) AS close,
	    sum(toUInt64(c.tick_count)) AS tick_count,
	    min(c.min_spread) AS min_spread,
	    max(c.max_spread) AS max_spread,
	    sum(toDecimal128(c.avg_spread, 5) * toUInt64(c.tick_count)) / sum(toUInt64(c.tick_count)) AS avg_spread,
	    sum(c.total_bid_volume) AS total_bid_volume,
	    sum(c.total_ask_volume) AS total_ask_volume,
	    if(
	        sum(c.total_bid_volume + c.total_ask_volume) > 0,
	        sum(toDecimal128(c.vwap, 5) * (c.total_bid_volume + c.total_ask_volume)) /
	            sum(c.total_bid_volume + c.total_ask_volume),
	        0
	    ) AS vwap,
	    now64(3) AS version
	FROM geonera.candles AS c FINAL
	WHERE c.instrument = ? AND c.timeframe = 'd1' AND c.timestamp >= ? AND c.timestamp < ?
	GROUP BY candle_timestamp, c.instrument
	ORDER BY candle_timestamp
`
