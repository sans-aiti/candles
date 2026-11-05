CREATE DATABASE IF NOT EXISTS geonera;

CREATE TABLE IF NOT EXISTS geonera.instruments
(
    `name` Enum8(
        'XAUUSD' = 1, 'AUDJPY' = 2, 'CHFJPY' = 3, 'CADJPY' = 4,
        'GBPJPY' = 5, 'EURJPY' = 6, 'NZDJPY' = 7, 'USDJPY' = 8,
        'GBPUSD' = 9, 'EURUSD' = 10, 'USDCHF' = 11, 'USDCAD' = 12,
        'AUDUSD' = 13, 'NZDUSD' = 14, 'EURGBP' = 15, 'EURNZD' = 16
    ) CODEC(ZSTD(3)),
    `description` String CODEC(ZSTD(22)),
    `asset_class` Enum8('Forex' = 1, 'Commodity' = 2) CODEC(ZSTD(22)),
    `is_active` Bool DEFAULT true CODEC(ZSTD(22))
)
ENGINE = TinyLog();

CREATE TABLE IF NOT EXISTS geonera.timeframes
(
    `name` Enum8(
        'm1' = 1, 'm2' = 2, 'm3' = 3, 'm4' = 4, 'm5' = 5, 'm6' = 6,
        'm10' = 7, 'm12' = 8, 'm15' = 9, 'm20' = 10, 'm30' = 11,
        'h1' = 12, 'h2' = 13, 'h3' = 14, 'h4' = 15, 'h6' = 16,
        'h8' = 17, 'h12' = 18, 'd1' = 19, 'w1' = 20
    ) CODEC(ZSTD(3)),
    `minutes` UInt16 CODEC(ZSTD(22)),
    `is_active` Bool DEFAULT true CODEC(ZSTD(22))
)
ENGINE = TinyLog();

CREATE TABLE IF NOT EXISTS geonera.candles
(
    `timestamp` DateTime('UTC') CODEC(Delta(8), ZSTD(3)),
    `instrument` Enum8(
        'XAUUSD' = 1, 'AUDJPY' = 2, 'CHFJPY' = 3, 'CADJPY' = 4,
        'GBPJPY' = 5, 'EURJPY' = 6, 'NZDJPY' = 7, 'USDJPY' = 8,
        'GBPUSD' = 9, 'EURUSD' = 10, 'USDCHF' = 11, 'USDCAD' = 12,
        'AUDUSD' = 13, 'NZDUSD' = 14, 'EURGBP' = 15, 'EURNZD' = 16
    ) CODEC(ZSTD(3)),
    `timeframe` Enum8(
        'm1' = 1, 'm2' = 2, 'm3' = 3, 'm4' = 4, 'm5' = 5, 'm6' = 6,
        'm10' = 7, 'm12' = 8, 'm15' = 9, 'm20' = 10, 'm30' = 11,
        'h1' = 12, 'h2' = 13, 'h3' = 14, 'h4' = 15, 'h6' = 16,
        'h8' = 17, 'h12' = 18, 'd1' = 19, 'w1' = 20
    ) CODEC(ZSTD(3)),
    `open`  Decimal32(5) CODEC(Delta(8), ZSTD(3)),
    `high`  Decimal32(5) CODEC(Delta(8), ZSTD(3)),
    `low`   Decimal32(5) CODEC(Delta(8), ZSTD(3)),
    `close` Decimal32(5) CODEC(Delta(8), ZSTD(3)),
    `ask_open`  Decimal32(5) CODEC(Delta(8), ZSTD(3)),
    `ask_high`  Decimal32(5) CODEC(Delta(8), ZSTD(3)),
    `ask_low`   Decimal32(5) CODEC(Delta(8), ZSTD(3)),
    `ask_close` Decimal32(5) CODEC(Delta(8), ZSTD(3)),

    `tick_count`       UInt32 CODEC(T64, ZSTD(3)),
    `min_spread`       Decimal32(5) CODEC(Delta(8), ZSTD(3)),
    `max_spread`       Decimal32(5) CODEC(Delta(8), ZSTD(3)),
    `avg_spread`       Decimal32(5) CODEC(Delta(8), ZSTD(3)),
    `median_spread`    Decimal32(5) CODEC(Delta(8), ZSTD(3)),
    `stddev_spread`    Decimal32(5) CODEC(Delta(8), ZSTD(3)),
    `total_bid_volume` UInt64 CODEC(T64, ZSTD(3)),
    `total_ask_volume` UInt64 CODEC(T64, ZSTD(3)),

    `vwap`    Decimal32(5) CODEC(Delta(8), ZSTD(3)),
    `version` DateTime64(3, 'UTC') CODEC(Delta(8), ZSTD(3))
)
ENGINE = ReplacingMergeTree(version)
PARTITION BY (instrument, toYYYYMM(timestamp))
ORDER BY (instrument, timeframe, timestamp)
PRIMARY KEY (instrument, timeframe, timestamp);


CREATE TABLE IF NOT EXISTS geonera.candles_status
(
    `instrument` Enum8(
        'XAUUSD' = 1, 'AUDJPY' = 2, 'CHFJPY' = 3, 'CADJPY' = 4,
        'GBPJPY' = 5, 'EURJPY' = 6, 'NZDJPY' = 7, 'USDJPY' = 8,
        'GBPUSD' = 9, 'EURUSD' = 10, 'USDCHF' = 11, 'USDCAD' = 12,
        'AUDUSD' = 13, 'NZDUSD' = 14, 'EURGBP' = 15, 'EURNZD' = 16
    ) CODEC(ZSTD(3)),

    `timeframe` Enum8(
        'm1' = 1, 'm2' = 2, 'm3' = 3, 'm4' = 4, 'm5' = 5, 'm6' = 6,
        'm10' = 7, 'm12' = 8, 'm15' = 9, 'm20' = 10, 'm30' = 11,
        'h1' = 12, 'h2' = 13, 'h3' = 14, 'h4' = 15, 'h6' = 16,
        'h8' = 17, 'h12' = 18, 'd1' = 19, 'w1' = 20
    ) CODEC(ZSTD(3)),

    `day_timestamp` DateTime('UTC') CODEC(ZSTD(3)),
    `status` Enum8('pending' = 1, 'completed' = 2) CODEC(LZ4),

    `version` DateTime64(3, 'UTC') CODEC(Delta(8), ZSTD(3))
)
ENGINE = ReplacingMergeTree(version)
PARTITION BY toYear(day_timestamp)
ORDER BY (instrument, timeframe, day_timestamp)
PRIMARY KEY (instrument, timeframe, day_timestamp);


INSERT INTO geonera.timeframes (name, minutes, is_active) VALUES
    ('m1', 1, true), ('m2', 2, true), ('m3', 3, true), ('m4', 4, true), ('m5', 5, true), ('m6', 6, true),
    ('m10', 10, true), ('m12', 12, true), ('m15', 15, true), ('m20', 20, true), ('m30', 30, true),
    ('h1', 60, true), ('h2', 120, true), ('h3', 180, true), ('h4', 240, true), ('h6', 360, true),
    ('h8', 480, true), ('h12', 720, true), ('d1', 1440, true), ('w1', 10080, true);

