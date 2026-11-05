# XAUUSD candle backfill

Worker ini membentuk candle XAUUSD dari ticks yang sudah tervalidasi di
ClickHouse. Pemrosesan tetap dilakukan **satu bulan pada satu waktu dan secara
berurutan**. `BATCH_MONTHS=6` hanya mengelompokkan progres serta checkpoint ke
semester kalender normal:

- Januari sampai Juni
- Juli sampai Desember

Rentang awal atau akhir yang tidak genap satu semester akan dipotong sesuai
`START_MONTH` dan `END_MONTH`. Contohnya, `2003-05` sampai `2004-02` menjadi
batch Mei-Juni 2003, Juli-Desember 2003, lalu Januari-Februari 2004.

## Alur data

Untuk setiap bulan, worker menjalankan tahapan berikut:

1. Memvalidasi bahwa seluruh jam pada `ticks_status FINAL` berstatus
   `completed`.
2. Memastikan `sum(tick_count)` sama dengan `count(ticks FINAL)` dan
   `uniqExact(timestamp)`, serta tidak ada bid/ask/spread yang invalid.
3. Membentuk OHLC BID (`open`, `high`, `low`, `close`) dan OHLC ASK
   (`ask_open`, `ask_high`, `ask_low`, `ask_close`) M1 langsung dari
   `ticks FINAL`.
4. Membentuk M2 sampai D1 dari `candles M1 FINAL` agar ticks tidak dibaca ulang
   untuk setiap timeframe.
5. Menghitung `median_spread` dan `stddev_spread` dari seluruh tick pada setiap
   candle. Untuk timeframe di atas M1, statistik ini tetap dihitung dari tick
   sumber agar bukan median atau deviasi dari ringkasan M1.
6. Memvalidasi konsistensi OHLC BID/ASK dan statistik spread, jumlah ticks,
   serta total bid/ask volume pada setiap timeframe.
7. Menulis `candles_status=completed` per hari dan timeframe setelah validasi
   bulan berhasil.

Worker tidak membentuk W1. Candle mingguan dapat diturunkan dari D1 secara
terpisah bila kelak dibutuhkan, tanpa membebani backfill utama M1 sampai D1.

Tabel `ReplacingMergeTree` selalu dibaca memakai `FINAL`. Karena versi baru
ditulis saat suatu bulan diulang, worker aman dilanjutkan kembali setelah gagal;
bulan yang status dan datanya sudah valid akan dilewati.

## Konfigurasi

| Variabel | Default | Keterangan |
|---|---:|---|
| `INSTRUMENT` | `XAUUSD` | Hanya XAUUSD yang diizinkan oleh worker ini. |
| `START_MONTH` | - | Bulan pertama, format `YYYY-MM`. |
| `END_MONTH` | - | Bulan terakhir, inklusif, format `YYYY-MM`. |
| `BATCH_MONTHS` | `6` | Pilihan `1` atau `6`. |
| `MAX_THREADS` | `2` | Batas thread per query ClickHouse. |
| `MAX_MEMORY_USAGE` | `4294967296` | Batas memori query ClickHouse dalam byte. |
| `REPORT_PATH` | kosong | Lokasi report TSV bulanan. |
| `CLICKHOUSE_HOST` | `localhost` | Host native ClickHouse. |
| `CLICKHOUSE_PORT` | `9000` | Port native ClickHouse, bukan HTTP 8123. |
| `CLICKHOUSE_DB` | `geonera` | Database target. |
| `CLICKHOUSE_USER` | `default` | User ClickHouse. |
| `CLICKHOUSE_PASSWORD` | kosong | Password langsung dari environment. |
| `CLICKHOUSE_PASSWORD_FILE` | kosong | Alternatif file secret; lebih diprioritaskan. |

`START_DATE` dan `END_DATE` lama masih diterima sebagai kompatibilitas, tetapi
hanya bagian `YYYY-MM` yang digunakan.

## Menjalankan tes

```bash
go test ./...
go vet ./...
```

Integration test hanya melakukan `EXPLAIN` terhadap query agregasi dan tidak
menulis candle:

```bash
CANDLE_INTEGRATION=1 go test -run TestAggregationQueriesExplain -v
```

## Menjalankan worker server

File `docker-compose.worker.server.yml` sudah memakai XAUUSD, rentang Mei 2003
sampai Juli 2026, dan batch enam bulan. Compose tersebut menggunakan network
ClickHouse server dan file password yang sudah ada.

```bash
docker compose -f docker-compose.worker.server.yml up -d
docker logs -f geonera-candles-xauusd-2003-2026-07
```

Indikator berhasil adalah `MONTH_OK` untuk setiap bulan, `BATCH_OK` untuk setiap
semester, dan terakhir `RANGE_OK`. Report akhir tersimpan di
`/home/ubuntu/geonera/candles-worker/data/reports/` pada server.
