#!/usr/bin/env bash
set -euo pipefail

RANKING_ADDR="${SKILLSWAP_RANKING_ADDR:-127.0.0.1:19090}"
API_ADDR="${SKILLSWAP_ADDR:-127.0.0.1:18080}"

TMP_DIR=$(mktemp -d)
go build -o "$TMP_DIR/ranking" ./cmd/ranking
go build -o "$TMP_DIR/api" ./cmd/api

cleanup() {
  if [[ -n "${API_PID:-}" ]]; then
    kill "$API_PID" 2>/dev/null || true
    wait "$API_PID" 2>/dev/null || true
  fi
  if [[ -n "${RANKING_PID:-}" ]]; then
    kill "$RANKING_PID" 2>/dev/null || true
    wait "$RANKING_PID" 2>/dev/null || true
  fi
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT

start_ranking() {
  : >"$TMP_DIR/ranking.log"
  SKILLSWAP_RANKING_ADDR="$RANKING_ADDR" "$TMP_DIR/ranking" >"$TMP_DIR/ranking.log" 2>&1 &
  RANKING_PID=$!
  for _ in $(seq 1 40); do
    if grep -q "ranking server listening" "$TMP_DIR/ranking.log" 2>/dev/null; then
      return 0
    fi
    sleep 0.25
  done
  echo "ranking failed to start" >&2
  cat "$TMP_DIR/ranking.log" >&2
  exit 1
}

start_ranking

SKILLSWAP_ADDR="$API_ADDR" \
SKILLSWAP_RANKING_ADDR="$RANKING_ADDR" \
SKILLSWAP_RANKING_TIMEOUT="500ms" \
SKILLSWAP_RANKING_FALLBACK="true" \
  "$TMP_DIR/api" >"$TMP_DIR/api.log" 2>&1 &
API_PID=$!

for _ in $(seq 1 40); do
  if grep -q "server listening" "$TMP_DIR/api.log" 2>/dev/null && curl -fsS "http://$API_ADDR/healthz" >/dev/null 2>&1; then
    break
  fi
  if ! kill -0 "$API_PID" 2>/dev/null; then
    echo "api failed to start" >&2
    cat "$TMP_DIR/api.log" >&2
    exit 1
  fi
  sleep 0.25
done

echo "=== 1. Remote gRPC ranking active (expect fallback=false) ==="
resp_up=$(curl -fsS -H 'X-Demo-User: learner' "http://$API_ADDR/v1/recommendations?limit=5&offset=0")
echo "$resp_up"
echo "$resp_up" | grep -q '"fallback":false'

echo "=== 2. Stop ranking service (expect fallback=true) ==="
kill "$RANKING_PID"
wait "$RANKING_PID" || true
unset RANKING_PID

resp_down=$(curl -fsS -H 'X-Demo-User: learner' "http://$API_ADDR/v1/recommendations?limit=5&offset=0")
echo "$resp_down"
echo "$resp_down" | grep -q '"fallback":true'

echo "=== 3. Restart ranking service (expect fallback=false) ==="
start_ranking

resp_recovered=""
for _ in $(seq 1 20); do
  resp_recovered=$(curl -fsS -H 'X-Demo-User: learner' "http://$API_ADDR/v1/recommendations?limit=5&offset=0")
  if echo "$resp_recovered" | grep -q '"fallback":false'; then
    break
  fi
  sleep 0.2
done
echo "$resp_recovered"
echo "$resp_recovered" | grep -q '"fallback":false'

echo "ranking check passed"
