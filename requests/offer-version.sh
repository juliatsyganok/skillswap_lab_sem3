#!/usr/bin/env bash
set -euo pipefail

base="${BASE_URL:-http://127.0.0.1:8080}/v1/offers"
body=$(mktemp)
trap 'rm -f "$body"' EXIT

request() {
  local expected_status=$1 expected_body=$2 method=$3 actor=$4 path=$5 status
  shift 5
  status=$(curl -sS --max-time 5 -o "$body" -w '%{http_code}' -X "$method" \
    -H "X-Demo-User: $actor" -H 'Content-Type: application/json' "$base$path" "$@")
  cat "$body"
  if [[ $status != "$expected_status" ]] || ! grep -Fq -- "$expected_body" "$body"; then
    printf 'Expected HTTP %s and %s, got HTTP %s\n' "$expected_status" "$expected_body" "$status" >&2
    exit 1
  fi
}

# Use a fresh demo fixture: offer-1 starts with version 1 and empty description.
request 200 '"version":1' GET author /offer-1
request 403 '"code":"forbidden"' PUT learner /offer-1 \
  -d '{"expected_version":1,"description":"not mine"}'
request 404 '"code":"not_found"' PUT author /missing \
  -d '{"expected_version":1,"description":"missing"}'
request 200 '"version":2' PUT author /offer-1 \
  -d '{"expected_version":1,"description":"Go lessons on weekends"}'
request 409 '"code":"version_conflict"' PUT author /offer-1 \
  -d '{"expected_version":1,"description":"stale overwrite"}'
request 200 '"description":"Go lessons on weekends"' GET author /offer-1
request 200 '"version":2' GET author /offer-1
