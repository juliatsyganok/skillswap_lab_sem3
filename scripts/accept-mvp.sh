#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
command -v jq >/dev/null || { echo "accept-mvp requires jq" >&2; exit 1; }

export SKILLSWAP_SEED_DEMO=true
export SKILLSWAP_HTTP_PORT=0
export SKILLSWAP_POSTGRES_HOST_PORT=0
compose=(docker compose --project-name "skillswap-accept-$BASHPID-$RANDOM")

cleanup() {
  local status=$?
  if (( status != 0 )); then
    "${compose[@]}" ps -a >&2 || true
    "${compose[@]}" logs --no-color --tail=80 >&2 || true
  fi
  if ! "${compose[@]}" down --volumes --remove-orphans --rmi local; then
    exit 1
  fi
  exit "$status"
}
trap cleanup EXIT

request() {
  local expected=$1 method=$2 actor=$3 route=$4 response
  shift 4
  local args=()
  if [[ -n $actor ]]; then args+=(-H "X-Demo-User: $actor"); fi
  if (( $# )); then args+=(-H 'Content-Type: application/json' --data "$1"); fi
  response=$(curl -sS --max-time 8 -X "$method" "${args[@]}" -w $'\n%{http_code}' "$base$route") || return
  if [[ ${response##*$'\n'} != "$expected" ]]; then
    printf '%s %s expected %s, got %s\n' "$method" "$route" "$expected" "$response" >&2
    return 1
  fi
  printf '%s\n' "${response%$'\n'*}"
}

wait_for() {
  for (( attempt=1; attempt<=40; attempt++ )); do
    if "$@"; then return 0; fi
    sleep 0.5
  done
  echo "Timed out: $*" >&2
  return 1
}

ranking_is() {
  local expected=$1 data
  data=$(request 200 GET learner '/v1/recommendations?skill=go') || return
  jq -e --argjson expected "$expected" '.fallback == $expected and (.items | length > 0)' <<<"$data" >/dev/null
}

directory_probe() {
  local expected=$1 route=$2 response
  response=$("${compose[@]}" exec -T directory wget -S -O - "http://127.0.0.1:8081$route" 2>&1) || true
  if [[ $response != *"HTTP/1.1 $expected "* ]]; then
    printf 'Directory %s expected %s, got %s\n' "$route" "$expected" "$response" >&2
    return 1
  fi
}

database_command() {
  "${compose[@]}" exec -T postgres psql -U skillswap -d skillswap -v ON_ERROR_STOP=1 -c "$1"
}

check_agreement() {
  request 200 GET learner "/v1/agreements/$agreement" |
    jq -e '.status == "active" and .revision == 1 and
      .initiator_slot_id == "mvp-author" and .partner_slot_id == "mvp-learner"' >/dev/null
  request 200 GET author /v1/engagements/mvp-accept-response |
    jq -e --arg id "$agreement" '.status == "accepted" and .agreement_id == $id' >/dev/null
  request 403 GET mentor "/v1/agreements/$agreement" >/dev/null
}

echo 'Checking that a failed migration blocks startup'
"${compose[@]}" build
"${compose[@]}" up -d --wait --wait-timeout 120 postgres
database_command 'CREATE TABLE offers (id text)'
if "${compose[@]}" up -d --wait --wait-timeout 120; then
  echo 'Expected startup to fail with a conflicting migration' >&2
  exit 1
fi
migrate_container=$("${compose[@]}" ps -a -q migrate)
[[ $(docker inspect --format '{{.State.ExitCode}}' "$migrate_container") == 1 ]]
running_dependents=$("${compose[@]}" ps -q --status running api directory)
[[ -z $running_dependents ]]
database_command 'DROP TABLE offers'

echo 'Starting the isolated MVP stack after resolving the migration conflict'
"${compose[@]}" up -d --wait --wait-timeout 120
base="http://$("${compose[@]}" port api 8080)"
request 200 GET '' /livez >/dev/null
request 200 GET '' /readyz >/dev/null

echo 'Publishing an offer, reading a ranked recommendation and confirming an agreement'
request 201 POST author /v1/offers '{"id":"mvp-accept-offer","skill":"go","format":"online"}' |
  jq -e '.id == "mvp-accept-offer" and .version == 1' >/dev/null
wait_for ranking_is false
version=$(request 200 GET learner '/v1/recommendations?skill=go' |
  jq -er '.items[] | select(.id == "mvp-accept-offer") | .version | numbers')
response=$(jq -nc --argjson version "$version" '{
  id:"mvp-accept-response", offer_version:$version,
  author_slot_id:"mvp-author", learner_slot_id:"mvp-learner"
}')
request 201 POST learner /v1/offers/mvp-accept-offer/responses "$response" |
  jq -e '.status == "pending"' >/dev/null
request 403 PUT learner /v1/engagements/mvp-accept-response/acceptance >/dev/null

echo 'Checking that a directory outage leaves the response pending'
"${compose[@]}" stop directory
request 200 GET '' /readyz >/dev/null
outage=$(curl -sS --max-time 8 -X PUT -H 'X-Demo-User: author' -w $'\n%{http_code}' "$base/v1/engagements/mvp-accept-response/acceptance")
case ${outage##*$'\n'} in
  502) expected_code=dependency_failed ;;
  504) expected_code=dependency_timeout ;;
  *) printf 'Unexpected outage response: %s\n' "$outage" >&2; exit 1 ;;
esac
jq -e --arg code "$expected_code" '.code == $code' <<<"${outage%$'\n'*}" >/dev/null
request 200 GET learner /v1/engagements/mvp-accept-response |
  jq -e '.status == "pending" and (.agreement_id == null)' >/dev/null
"${compose[@]}" start directory
wait_for directory_probe 200 /readyz
agreement=$(request 200 PUT author /v1/engagements/mvp-accept-response/acceptance |
  jq -er 'select(.status == "accepted" and .changed == true) | .agreement_id | strings')
request 200 PUT author /v1/engagements/mvp-accept-response/acceptance |
  jq -e --arg id "$agreement" '.changed == false and .agreement_id == $id' >/dev/null
check_agreement

echo 'Checking fallback and reconnect after ranking shutdown'
"${compose[@]}" stop ranking
request 200 GET '' /readyz >/dev/null
wait_for ranking_is true
"${compose[@]}" start ranking
wait_for ranking_is false

echo 'Checking database readiness and recovery without restarting API'
api_container=$("${compose[@]}" ps -q api)
api_started=$(docker inspect --format '{{.State.StartedAt}}' "$api_container")
"${compose[@]}" stop postgres
request 200 GET '' /livez >/dev/null
wait_for request 503 GET '' /readyz >/dev/null
directory_probe 200 /livez
directory_probe 503 /readyz
"${compose[@]}" start postgres
wait_for request 200 GET '' /readyz >/dev/null
wait_for directory_probe 200 /readyz
[[ $(docker inspect --format '{{.State.StartedAt}}' "$api_container") == "$api_started" ]]
check_agreement

echo 'Checking graceful container exits and persistence after complete recreation'
"${compose[@]}" stop api directory ranking
for service in api directory ranking; do
  container=$("${compose[@]}" ps -a -q "$service")
  [[ $(docker inspect --format '{{.State.ExitCode}}' "$container") == 0 ]]
done
"${compose[@]}" down
"${compose[@]}" up -d --wait --wait-timeout 120
base="http://$("${compose[@]}" port api 8080)"
check_agreement
wait_for ranking_is false
echo 'accept-mvp passed'
