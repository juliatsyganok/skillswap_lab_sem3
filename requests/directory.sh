set -euo pipefail

API="${API_URL:-http://127.0.0.1:8080}"
DIRECTORY="${DIRECTORY_URL:-http://127.0.0.1:8081}"

BODY=$(mktemp)
HEADERS=$(mktemp)

cleanup() {
    curl -fsS --max-time 5 -X PUT "$DIRECTORY/admin/mode/ok" >/dev/null || true
    rm -f "$BODY" "$HEADERS"
}

trap cleanup EXIT

request() {
    local method="$1"
    local user="$2"
    local path="$3"
    local expected_status="$4"
    local expected_body="$5"

    local status

    status=$(curl -sS --max-time 15 \
        -X "$method" \
        -H "X-Demo-User: $user" \
        -D "$HEADERS" \
        -o "$BODY" \
        -w "%{http_code}" \
        "$API$path")

    echo "$method $path"
    echo "Expected: $expected_status"
    echo "Actual:   $status"
    cat "$BODY"
    echo

    if [[ "$status" != "$expected_status" ]]; then
        echo "FAIL: unexpected HTTP status"
        exit 1
    fi

    if ! grep -Fq "$expected_body" "$BODY"; then
        echo "FAIL: unexpected response body"
        exit 1
    fi

    if ! grep -qi '^X-Request-ID:' "$HEADERS"; then
        echo "FAIL: missing request ID"
        exit 1
    fi

    echo "PASS"
    echo
}

set_mode() {
    echo "========== MODE: $1 =========="
    curl -fsS --max-time 5 -X PUT "$DIRECTORY/admin/mode/$1"
    echo
}

check_pending() {
    request GET learner \
        /v1/engagements/response-1 \
        200 '"status":"pending"'
}

accept() {
    request PUT author \
        /v1/engagements/response-1/acceptance \
        "$1" "$2"
}

curl -fsS --max-time 5 "$API/healthz"
curl -fsS --max-time 5 "$DIRECTORY/healthz"

check_pending

set_mode missing
accept 404 '"code":"offer_not_found"'
check_pending

set_mode error
accept 502 '"code":"dependency_failed"'
check_pending

set_mode slow
accept 504 '"code":"dependency_timeout"'
check_pending

set_mode large
accept 502 '"code":"dependency_failed"'
check_pending

set_mode ok
accept 200 '"changed":true'
accept 200 '"changed":false'

request GET learner \
    /v1/engagements/response-1 \
    200 '"status":"accepted"'

echo "ALL CHECKS PASSED"