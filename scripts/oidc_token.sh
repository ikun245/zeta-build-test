#!/usr/bin/env bash
# 向 GitHub Actions 申请 OIDC 令牌（受众为 $1）并打印；需要工作流声明 permissions: id-token: write。
set -euo pipefail
curl -fsS --max-time 30 -G \
  -H "Authorization: Bearer $ACTIONS_ID_TOKEN_REQUEST_TOKEN" \
  --data-urlencode "audience=$1" \
  "$ACTIONS_ID_TOKEN_REQUEST_URL" | python3 -c 'import json,sys; print(json.load(sys.stdin)["value"])'
