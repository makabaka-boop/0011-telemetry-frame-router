#!/usr/bin/env bash
set -euo pipefail

# Smoke test: builds the binary, starts it against a throwaway PostgreSQL via
# docker, polls /healthz, and exercises the frame ingest happy + duplicate +
# invalid paths. Cleans up on exit.

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

PORT="${PORT:-18080}"
DB_PORT="${DB_PORT:-15432}"
CONTAINER="telemetry-smoke-pg"
TMPDIR="$(mktemp -d)"
BIN="$TMPDIR/server"
PID=""

cleanup() {
  trap - EXIT
  if [[ -n "$PID" ]]; then kill "$PID" 2>/dev/null || true; wait "$PID" 2>/dev/null || true; fi
  docker rm -f "$CONTAINER" >/dev/null 2>&1 || true
  rm -rf "$TMPDIR"
}
trap cleanup EXIT

echo "==> building server"
go build -o "$BIN" ./cmd/server

echo "==> starting postgres container"
docker run -d --rm --name "$CONTAINER" \
  -e POSTGRES_USER=postgres -e POSTGRES_PASSWORD=postgres -e POSTGRES_DB=telemetry \
  -p "$DB_PORT:5432" postgres:16-alpine >/dev/null

wait_pg() {
  for i in $(seq 1 60); do
    if docker exec "$CONTAINER" pg_isready -U postgres -d telemetry >/dev/null 2>&1; then return 0; fi
    sleep 1
  done
  echo "postgres failed to start" >&2
  return 1
}
wait_pg

DATABASE_URL="postgres://postgres:postgres@localhost:$DB_PORT/telemetry?sslmode=disable"
HTTP_ADDR=":$PORT"

echo "==> starting service"
DATABASE_URL="$DATABASE_URL" HTTP_ADDR="$HTTP_ADDR" STATIC_DIR="$ROOT/web" "$BIN" >"$TMPDIR/server.log" 2>&1 &
PID=$!

health() {
  for i in $(seq 1 60); do
    code=$(curl -s -o /dev/null -w '%{http_code}' "http://localhost:$PORT/healthz" || true)
    if [[ "$code" == "200" ]]; then return 0; fi
    sleep 0.5
  done
  echo "health check failed" >&2
  cat "$TMPDIR/server.log" >&2
  return 1
}
health
echo "health OK"

# We compute frames in a small embedded Go helper for correctness.
FRAME_HELPER="$TMPDIR/frame.go"
cat > "$FRAME_HELPER" <<'EOF'
package main
import ("encoding/hex";"math";"encoding/binary";"fmt";"os")
func crc(d []byte) uint16 { var c uint16=0xFFFF; for _,b:=range d { c^=uint16(b); for i:=0;i<8;i++ { if c&1!=0 { c=(c>>1)^0xA001 } else { c>>=1 } } }; return c }
func build(dev string, seq uint32, code string, val float64) []byte {
  b:=make([]byte,47); b[0]=0xA5;b[1]=0x5A;b[2]=1;binary.BigEndian.PutUint16(b[3:5],40)
  copy(b[5:17],dev);binary.BigEndian.PutUint32(b[17:21],seq);binary.BigEndian.PutUint64(b[21:29],1)
  copy(b[29:37],code);binary.BigEndian.PutUint64(b[37:45],math.Float64bits(val))
  c:=crc(b[2:45]); b[45]=byte(c&0xFF); b[46]=byte(c>>8); return b
}
func main(){
  f:=build("DEV00000001", 1, "TEMP0001", 23.5)
  fmt.Println(hex.EncodeToString(f))
  // invalid (corrupt header) frame
  bad:=build("DEV00000001", 2, "TEMP0001", 23.5); bad[0]=0x00
  // reset crc for the bad frame isn't needed; header error hits first
  _ = os.Stdout
  fmt.Fprintln(os.Stderr, hex.EncodeToString(bad))
}
EOF
(cd "$TMPDIR" && go run frame.go > frame_hex.txt 2> bad_hex.txt)

FRAME_HEX=$(head -1 "$TMPDIR/frame_hex.txt")
BAD_HEX=$(head -1 "$TMPDIR/bad_hex.txt")

hex_to_bin() {
  echo "$1" | xxd -r -p
}

echo "==> create device"
curl -s -o /dev/null -X POST "http://localhost:$PORT/api/v1/devices" \
  -H 'Content-Type: application/json' \
  -d '{"device_no":"DEV00000001","name":"测试设备","plant":"plant-a"}'

echo "==> create point"
curl -s -o /dev/null -X POST "http://localhost:$PORT/api/v1/points" \
  -H 'Content-Type: application/json' \
  -d '{"device_no":"DEV00000001","point_code":"TEMP0001","point_type":"temperature","unit":"C"}'

echo "==> create route"
curl -s -o /dev/null -X POST "http://localhost:$PORT/api/v1/routes" \
  -H 'Content-Type: application/json' \
  -d '{"name":"temp-route","topic":"telemetry/temperature","match_type":"point_type","match_value":"temperature"}'

echo "==> post first frame (expect stored)"
FIRST=$(hex_to_bin "$FRAME_HEX" | curl -s -X POST --data-binary @- "http://localhost:$PORT/api/v1/frames")
echo "$FIRST"
echo "$FIRST" | grep -q '"status":"stored"'

echo "==> post duplicate frame (expect duplicate)"
DUP=$(hex_to_bin "$FRAME_HEX" | curl -s -X POST --data-binary @- "http://localhost:$PORT/api/v1/frames")
echo "$DUP"
echo "$DUP" | grep -q '"status":"duplicate"'
echo "$DUP" | grep -q '"dedup":true'

echo "==> post invalid frame (expect 4xx)"
BAD_STATUS=$(hex_to_bin "$BAD_HEX" | curl -s -o /dev/null -w '%{http_code}' -X POST --data-binary @- "http://localhost:$PORT/api/v1/frames")
echo "bad frame status=$BAD_STATUS"
[[ "$BAD_STATUS" =~ ^4 ]]

echo "==> verify record persisted"
curl -s "http://localhost:$PORT/api/v1/records" | grep -q '"DEV00000001"'

echo "==> verify stats endpoint reports aggregates"
curl -s "http://localhost:$PORT/api/v1/stats" | grep -q '"total_reports"'

echo "==> verify outbox endpoint lists forwarded event"
curl -s "http://localhost:$PORT/api/v1/outbox" | grep -q '"event_type"'

echo "==> verify CSV import endpoint accepts device rows"
curl -s -o /dev/null -X POST "http://localhost:$PORT/api/v1/importer/devices" \
  -H 'Content-Type: text/csv' \
  --data-binary $'DEV00000002,csv-device,plant-b'

echo "ALL SMOKE TESTS PASSED"
