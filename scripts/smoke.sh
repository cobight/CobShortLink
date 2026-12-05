#!/usr/bin/env bash
# 在已启动的服务上跑一遍核心冒烟：登录、双域名、302、410、只读设置。
# 用法：
#   BASE=http://127.0.0.1:8080 SHORT=http://127.0.0.1:8081 \
#   ADMIN_USER=admin ADMIN_PASS=devpassword123 ./scripts/smoke.sh
set -euo pipefail

BASE="${BASE:-http://127.0.0.1:8080}"
SHORT="${SHORT:-http://127.0.0.1:8081}"
ADMIN_USER="${ADMIN_USER:-admin}"
ADMIN_PASS="${ADMIN_PASS:-}"
ORIGIN="$BASE"
JAR="$(mktemp)"
trap 'rm -f "$JAR"' EXIT

if [ -z "$ADMIN_PASS" ]; then
  echo "请设置 ADMIN_PASS（首次启动注入的 COB_SHORT_LINK_INIT_ADMIN_PASSWORD）" >&2
  exit 2
fi

csrf=(-H "X-Requested-With: fetch" -H "Origin: $ORIGIN" -H "Content-Type: application/json")
req() { curl -fsS -b "$JAR" -c "$JAR" "${csrf[@]}" "$@"; }
code() { curl -sS -o /dev/null -w '%{http_code}' "$@"; }

echo "[1/8] 探针"
[ "$(code "$BASE/healthz")" = "200" ]
[ "$(code "$SHORT/healthz")" = "200" ]

echo "[2/8] 登录"
req -X POST "$BASE/auth/login" \
  --data-binary "{\"username\":\"$ADMIN_USER\",\"password\":\"$ADMIN_PASS\"}" >/dev/null
req "$BASE/auth/me" | grep -q '"permissions"'

DOMAIN="smoke-$RANDOM.test"
CODE="smoke$RANDOM"
echo "[3/8] 创建域名 $DOMAIN"
domain_json="$(req -X POST "$BASE/api/v1/domains" \
  --data-binary "{\"host\":\"$DOMAIN\",\"baseUrl\":\"https://$DOMAIN\",\"name\":\"smoke\"}")"
DOMAIN_ID="$(echo "$domain_json" | grep -o '"id":[0-9]*' | head -n1 | cut -d: -f2)"
[ -n "$DOMAIN_ID" ]

echo "[4/8] 创建链接 /$CODE"
link_json="$(req -X POST "$BASE/api/v1/links" \
  --data-binary "{\"domainId\":$DOMAIN_ID,\"code\":\"$CODE\",\"mode\":\"redirect\",\"targetUrl\":\"https://example.com/smoke\"}")"
LINK_ID="$(echo "$link_json" | grep -o '"id":[0-9]*' | head -n1 | cut -d: -f2)"
[ -n "$LINK_ID" ]

echo "[5/8] 短链 302"
location="$(curl -sS -o /dev/null -D - -H "Host: $DOMAIN" "$SHORT/$CODE" | tr -d '\r' | awk 'tolower($1)=="location:"{print $2}')"
[ "$location" = "https://example.com/smoke" ]

echo "[6/8] 停用 -> 410 + no-store"
req -X POST "$BASE/api/v1/links/$LINK_ID/status" --data-binary '{"status":0}' >/dev/null
headers="$(curl -sS -o /dev/null -D - -H "Host: $DOMAIN" "$SHORT/$CODE" | tr -d '\r')"
echo "$headers" | head -n1 | grep -q "410"
echo "$headers" | grep -qi "cache-control: no-store"
req -X POST "$BASE/api/v1/links/$LINK_ID/status" --data-binary '{"status":1}' >/dev/null

echo "[7/8] 设置只读（PUT 必须不存在）"
settings_code="$(code -b "$JAR" -X PUT "${csrf[@]}" "$BASE/api/v1/settings" --data-binary '{"adminAddr":":1"}')"
[ "$settings_code" = "404" ] || [ "$settings_code" = "405" ]

echo "[8/8] 清理"
req -X DELETE "$BASE/api/v1/links/$LINK_ID" >/dev/null
req -X DELETE "$BASE/api/v1/domains/$DOMAIN_ID" >/dev/null

echo "冒烟通过。"
