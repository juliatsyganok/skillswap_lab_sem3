#!/usr/bin/env bash
set -euo pipefail

base="${BASE_URL:-http://127.0.0.1:8080}/v1/agreements"
: "${SKILLSWAP_DATABASE_URL:?Set SKILLSWAP_DATABASE_URL to a fresh demo database}"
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

request 403 '"code":"forbidden"' PUT mentor /agreement-1/cancellation
request 404 '"code":"not_found"' PUT author /missing/cancellation
request 400 '"code":"body_not_allowed"' PUT author /agreement-1/cancellation -d '{}'
request 400 '"code":"query_not_allowed"' PUT author '/agreement-1/cancellation?actor=mentor'
request 200 '"status":"active"' POST author /agreement-1/transfers \
  -d '{"command_id":"demo-transfer","proposal_id":"proposal-1","expected_revision":1}'
request 200 '"changed":true' PUT learner /agreement-1/cancellation
request 200 '"changed":false' PUT author /agreement-1/cancellation
request 403 '"code":"forbidden"' PUT mentor /agreement-1/cancellation
request 200 '"status":"canceled"' GET learner /agreement-1
request 409 '"code":"invalid_transition"' POST author /agreement-1/transfers \
  -d '{"command_id":"new-transfer","proposal_id":"proposal-1","expected_revision":2}'
request 409 '"code":"invalid_transition"' POST author /agreement-1/completion \
  -d '{"summary":"done","rating":5}'
# A delayed retry of the original transfer returns its historical result only.
request 200 '"status":"active"' POST author /agreement-1/transfers \
  -d '{"command_id":"demo-transfer","proposal_id":"proposal-1","expected_revision":1}'
request 200 '"status":"canceled"' GET author /agreement-1

state=$(psql "$SKILLSWAP_DATABASE_URL" -At -v ON_ERROR_STOP=1 -c "
  SELECT a.status, a.revision, count(r.slot_id)
  FROM agreements a LEFT JOIN reservations r ON r.agreement_id=a.id
  WHERE a.id='agreement-1' GROUP BY a.id")
test "$state" = 'canceled|3|0'
other=$(psql "$SKILLSWAP_DATABASE_URL" -At -v ON_ERROR_STOP=1 -c "
  SELECT a.status, a.revision, count(r.slot_id)
  FROM agreements a LEFT JOIN reservations r ON r.agreement_id=a.id
  WHERE a.id='agreement-2' GROUP BY a.id")
test "$other" = 'active|1|2'
printf 'PostgreSQL: %s; other agreement: %s\n' "$state" "$other"
