#!/usr/bin/env bash
# 下载并校验应用图标，装好 Pillow 后写入 ICON_FILE，供 prepare_mobile.py 生成各尺寸图标。
# 需要环境变量：CONFIG_URL、APP_ID、ICON_SHA256、RUNNER_TEMP、GITHUB_ENV、GITHUB_PATH。
set -euo pipefail
FILE="$RUNNER_TEMP/icon.png"
curl -fsS --max-time 30 -o "$FILE" "$CONFIG_URL/api/v1/apps/$APP_ID/icon.png"
ACTUAL=$(python3 -c 'import hashlib,sys; print(hashlib.sha256(open(sys.argv[1], "rb").read()).hexdigest())' "$FILE")
if [ "$ACTUAL" != "$ICON_SHA256" ]; then
  echo "图标校验失败：下载内容与构建时的指纹不一致" >&2
  exit 1
fi
python3 -m venv "$RUNNER_TEMP/venv"
"$RUNNER_TEMP/venv/bin/pip" install --quiet pillow
echo "$RUNNER_TEMP/venv/bin" >> "$GITHUB_PATH"
echo "ICON_FILE=$FILE" >> "$GITHUB_ENV"
