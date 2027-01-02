#!/usr/bin/env bash
# 检查所有 /api/v1 路由是否显式声明了权限或超管约束。
# 规则：管理接口只能使用 a.perm(...)、a.super(...)、a.loginRequired(...)；
# 匿名白名单仅限 ping、显式 a.public(...) 包装的 /api/v1/public/forms/ 公开表单接口
# 与显式 a.public(...) 包装的 /api/v1/crypto/params 公开加密参数接口。
set -euo pipefail

ROUTER="internal/httpapi/router.go"
fail=0

while IFS= read -r line; do
  if echo "$line" | grep -qE 'mux\.Handle\("(GET|POST|PATCH|PUT|DELETE) /api/v1'; then
    # 匿名白名单：探针与 ping（ping 仅用于前端启动探测）。
    if echo "$line" | grep -qE '/api/v1/ping'; then
      continue
    fi
    # 公开表单接口必须同时满足路径前缀与显式 a.public(...) 包装。
    if echo "$line" | grep -qE '/api/v1/public/forms/' && echo "$line" | grep -qE 'a\.public\('; then
      continue
    fi
    # 公开加密参数接口必须同时满足精确路径与显式 a.public(...) 包装。
    if echo "$line" | grep -qE '/api/v1/crypto/params' && echo "$line" | grep -qE 'a\.public\('; then
      continue
    fi
    if ! echo "$line" | grep -qE 'a\.(perm|super|loginRequired)\('; then
      echo "未声明权限的路由: $line"
      fail=1
    fi
  fi
done < "$ROUTER"

# 防止在短链端口的 mux 中出现管理路由。
if grep -nE '"/api|"/auth|"/_media' internal/redirect/*.go >/dev/null 2>&1; then
  echo "短链端口出现了管理路由，这是禁止的。"
  fail=1
fi

if [ "$fail" -ne 0 ]; then
  exit 1
fi
echo "权限声明检查通过。"
