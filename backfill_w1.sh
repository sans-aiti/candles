#!/bin/sh

set -eu

cat >&2 <<'EOF'
backfill_w1.sh tidak lagi menjalankan query W1 terpisah.

Gunakan worker candle utama. Worker tersebut membentuk candle bulanan XAUUSD
secara berurutan, memvalidasi semua timeframe, lalu membentuk dan memvalidasi
W1 dari candle D1 setelah seluruh rentang selesai.

Contoh lokal:
  INSTRUMENT=XAUUSD START_MONTH=2003-05 END_MONTH=2003-10 BATCH_MONTHS=6 go run .

Contoh server:
  docker compose -f docker-compose.worker.server.yml up -d
EOF

exit 1
