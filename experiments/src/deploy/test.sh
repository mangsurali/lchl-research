#!/bin/sh
set -eu

ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
ENV_FILE="$ROOT_DIR/config/environment.env"

# Environment precedence: caller > environment.env > default
CALLER_HOST_IP="${HOST_IP:-}"
[ -f "$ENV_FILE" ] && . "$ENV_FILE"

HOST_IP="${CALLER_HOST_IP:-${HOST_IP:-127.0.0.1}}"
BASE_URL="${1:-${TARGET_URL:-http://bench.${HOST_IP}.sslip.io}}"
DEV_TOKEN="${DEV_TOKEN:-benchmark-dev-token}"

echo "================================================================="
echo " Microservices Benchmark Verification Suite (10-Endpoint Smoke Test)"
echo " Target URL : $BASE_URL"
echo " Dev Token  : $DEV_TOKEN"
echo "================================================================="

FAILURES=0

run_check() {
  INDEX="$1"
  NAME="$2"
  METHOD="$3"
  ENDPOINT="$4"
  PAYLOAD="$5"
  EXPECTED_STATUS="$6"

  printf "[%s] %-50s ... " "$INDEX" "$NAME"

  AUTH_HEADER=""
  if [ -n "$DEV_TOKEN" ]; then
    AUTH_HEADER="Authorization: Bearer $DEV_TOKEN"
  fi

  if [ "$METHOD" = "GET" ]; then
    if [ -n "$AUTH_HEADER" ]; then
      RESP=$(curl -s -H "$AUTH_HEADER" -w "\nHTTP_STATUS:%{http_code}\nTIME_TOTAL:%{time_total}" "${BASE_URL}${ENDPOINT}")
    else
      RESP=$(curl -s -w "\nHTTP_STATUS:%{http_code}\nTIME_TOTAL:%{time_total}" "${BASE_URL}${ENDPOINT}")
    fi
  else
    if [ -n "$AUTH_HEADER" ]; then
      RESP=$(curl -s -X "$METHOD" -H "Content-Type: application/json" -H "$AUTH_HEADER" -d "$PAYLOAD" -w "\nHTTP_STATUS:%{http_code}\nTIME_TOTAL:%{time_total}" "${BASE_URL}${ENDPOINT}")
    else
      RESP=$(curl -s -X "$METHOD" -H "Content-Type: application/json" -d "$PAYLOAD" -w "\nHTTP_STATUS:%{http_code}\nTIME_TOTAL:%{time_total}" "${BASE_URL}${ENDPOINT}")
    fi
  fi

  STATUS=$(echo "$RESP" | grep "HTTP_STATUS" | cut -d: -f2)
  TIME=$(echo "$RESP" | grep "TIME_TOTAL" | cut -d: -f2)

  if [ "$STATUS" = "$EXPECTED_STATUS" ]; then
    printf "PASS (HTTP %s, RTT: %ss)\n" "$STATUS" "$TIME"
  else
    printf "FAIL (Expected %s, got HTTP %s)\n" "$EXPECTED_STATUS" "$STATUS"
    FAILURES=$((FAILURES + 1))
  fi
}

# 1. Healthz (Ultra-Light)
run_check "1/10" "GET /healthz (Baseline Network & Mesh)" "GET" "/healthz" "" "200"

# 2. Ping Authenticated (Ultra-Light)
run_check "2/10" "GET /api/v1/ping (Stateless JWT Auth)" "GET" "/api/v1/ping" "" "200"

# 3. Product Read & Cache (Medium Load)
run_check "3/10" "GET /api/v1/products/1 (Cache-Aside Pattern)" "GET" "/api/v1/products/1" "" "200"

# 4. User Order History (Medium Load)
run_check "4/10" "GET /api/v1/orders/my-history (Indexed Read)" "GET" "/api/v1/orders/my-history" "" "200"

# 5. Standard Order Creation (Medium Load)
run_check "5/10" "POST /api/v1/orders (Standard Multi-Table ACID)" "POST" "/api/v1/orders" \
  '{"items":[{"product_id":5,"quantity":2},{"product_id":12,"quantity":1}]}' "201"

# 6. High Lock Contention Order (Heavy DB Lock)
run_check "6/10" "POST /api/v1/orders/sync (Hot SKU Row Locking)" "POST" "/api/v1/orders/sync" \
  '{"items":[{"product_id":1,"quantity":1}]}' "201"

# 7. Asynchronous Order Pipeline (Async Queue)
run_check "7/10" "POST /api/v1/orders/async (Redis Stream Ingestion)" "POST" "/api/v1/orders/async" \
  '{"items":[{"product_id":2,"quantity":1}]}' "202"

# 8. Pure CPU Compute Bound (Heavy CPU)
run_check "8/10" "POST /api/v1/compute/hash-verify (PBKDF2 Compute)" "POST" "/api/v1/compute/hash-verify?iterations=1500" \
  "" "200"

# 9. Heavy I/O Analytics Report (Buffer Cache Depletion)
run_check "9/10" "GET /api/v1/analytics/reports (Heavy Window Joins)" "GET" "/api/v1/analytics/reports" \
  "" "200"

# 10. Frontend Interactive Studio
run_check "10/10" "GET /dashboard (Next.js Interactive Studio)" "GET" "/dashboard" \
  "" "200"

echo "================================================================="
if [ "$FAILURES" -eq 0 ]; then
  echo " Verification SUCCESS: All 10 endpoint checks passed!"
  exit 0
else
  echo " Verification WARNING: $FAILURES check(s) failed."
  exit 1
fi
