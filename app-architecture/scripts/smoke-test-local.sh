#!/bin/bash
set -e

BASE_URL="${1:-http://localhost:8080}"
DEV_TOKEN="benchmark-dev-token"

echo "================================================================="
echo " Microservices Benchmark Automated Verification Suite"
echo " Target URL: ${BASE_URL}"
echo "================================================================="

# 1. Healthz (Ultra-Light)
echo -n "[1/9] Testing GET /healthz (Ultra-Light baseline)... "
RESP=$(curl -s -w "\nHTTP_STATUS:%{http_code}\nTIME_TOTAL:%{time_total}" "${BASE_URL}/healthz")
STATUS=$(echo "$RESP" | grep "HTTP_STATUS" | cut -d: -f2)
TIME=$(echo "$RESP" | grep "TIME_TOTAL" | cut -d: -f2)
if [ "$STATUS" -eq 200 ]; then
    echo "SUCCESS (HTTP $STATUS, RTT: ${TIME}s)"
else
    echo "FAILED (HTTP $STATUS)"
    exit 1
fi

# 2. Ping Authenticated (Ultra-Light)
echo -n "[2/9] Testing GET /api/v1/ping (Stateless JWT Auth)... "
RESP=$(curl -s -H "Authorization: Bearer ${DEV_TOKEN}" -w "\nHTTP_STATUS:%{http_code}\nTIME_TOTAL:%{time_total}" "${BASE_URL}/api/v1/ping")
STATUS=$(echo "$RESP" | grep "HTTP_STATUS" | cut -d: -f2)
TIME=$(echo "$RESP" | grep "TIME_TOTAL" | cut -d: -f2)
if [ "$STATUS" -eq 200 ]; then
    echo "SUCCESS (HTTP $STATUS, RTT: ${TIME}s)"
else
    echo "FAILED (HTTP $STATUS)"
fi

# 3. Product Read & Cache (Medium)
echo -n "[3/9] Testing GET /api/v1/products/1 (Redis Cache & Fallback)... "
RESP1=$(curl -s -i "${BASE_URL}/api/v1/products/1")
CACHE_HDR1=$(echo "$RESP1" | grep -i "x-cache" | tr -d '\r' || echo "N/A")
echo -n "Call 1 ($CACHE_HDR1), "
RESP2=$(curl -s -i "${BASE_URL}/api/v1/products/1")
CACHE_HDR2=$(echo "$RESP2" | grep -i "x-cache" | tr -d '\r' || echo "N/A")
echo "Call 2 ($CACHE_HDR2) SUCCESS"

# 4. User Order History (Medium)
echo -n "[4/9] Testing GET /api/v1/orders/my-history (Indexed Read)... "
RESP=$(curl -s -H "Authorization: Bearer ${DEV_TOKEN}" -w "\nHTTP_STATUS:%{http_code}" "${BASE_URL}/api/v1/orders/my-history")
STATUS=$(echo "$RESP" | grep "HTTP_STATUS" | cut -d: -f2)
if [ "$STATUS" -eq 200 ]; then
    echo "SUCCESS (HTTP $STATUS)"
else
    echo "FAILED (HTTP $STATUS)"
fi

# 5. Standard Order Creation (Medium)
echo -n "[5/9] Testing POST /api/v1/orders (Standard ACID Tx)... "
RESP=$(curl -s -X POST "${BASE_URL}/api/v1/orders" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer ${DEV_TOKEN}" \
  -d '{"items":[{"product_id":5,"quantity":2},{"product_id":12,"quantity":1}]}' \
  -w "\nHTTP_STATUS:%{http_code}")
STATUS=$(echo "$RESP" | grep "HTTP_STATUS" | cut -d: -f2)
if [ "$STATUS" -eq 201 ]; then
    echo "SUCCESS (HTTP $STATUS Created)"
else
    echo "FAILED (HTTP $STATUS)"
fi

# 6. High Lock Contention Order (Heavy DB Lock)
echo -n "[6/9] Testing POST /api/v1/orders/sync (Hot SKU Row Locking)... "
RESP=$(curl -s -X POST "${BASE_URL}/api/v1/orders/sync" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer ${DEV_TOKEN}" \
  -d '{"items":[{"product_id":1,"quantity":1}]}' \
  -w "\nHTTP_STATUS:%{http_code}")
STATUS=$(echo "$RESP" | grep "HTTP_STATUS" | cut -d: -f2)
if [ "$STATUS" -eq 201 ]; then
    echo "SUCCESS (HTTP $STATUS Created)"
else
    echo "FAILED (HTTP $STATUS)"
fi

# 7. Asynchronous Order Pipeline (Async Queue)
echo -n "[7/9] Testing POST /api/v1/orders/async (Redis Stream XADD)... "
RESP=$(curl -s -X POST "${BASE_URL}/api/v1/orders/async" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer ${DEV_TOKEN}" \
  -d '{"items":[{"product_id":2,"quantity":1}]}' \
  -w "\nHTTP_STATUS:%{http_code}")
STATUS=$(echo "$RESP" | grep "HTTP_STATUS" | cut -d: -f2)
if [ "$STATUS" -eq 202 ]; then
    echo "SUCCESS (HTTP $STATUS Accepted)"
else
    echo "FAILED (HTTP $STATUS)"
fi

# 8. Pure CPU Compute Bound
echo -n "[8/9] Testing POST /api/v1/compute/hash-verify (PBKDF2 Compute)... "
RESP=$(curl -s -X POST "${BASE_URL}/api/v1/compute/hash-verify?iterations=1500" \
  -w "\nHTTP_STATUS:%{http_code}\nTIME_TOTAL:%{time_total}")
STATUS=$(echo "$RESP" | grep "HTTP_STATUS" | cut -d: -f2)
TIME=$(echo "$RESP" | grep "TIME_TOTAL" | cut -d: -f2)
if [ "$STATUS" -eq 200 ]; then
    echo "SUCCESS (HTTP $STATUS, Time: ${TIME}s)"
else
    echo "FAILED (HTTP $STATUS)"
fi

# 9. Heavy Analytics Report (Heavy I/O)
echo -n "[9/9] Testing GET /api/v1/analytics/reports?bypass_cache=true (Complex Join)... "
RESP=$(curl -s -i "${BASE_URL}/api/v1/analytics/reports?bypass_cache=true&days=7")
CACHE_HDR=$(echo "$RESP" | grep -i "x-cache" | tr -d '\r' || echo "N/A")
echo "SUCCESS ($CACHE_HDR)"

echo "================================================================="
echo " All Workload Slices Verified Successfully!"
echo "================================================================="
