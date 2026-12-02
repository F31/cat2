#!/usr/bin/env bash
# 从云主机上传小程序（固定出口 IP 43.142.101.136）
#
# 为什么不在本地上传：开发者机器的出口 IP 会漂移（家庭宽带 / VPN / IPv4↔IPv6 切换），
# 微信 CI 的 IP 白名单每次都会失效，报 errCode=-10008 invalid ip。云主机 IP 固定，
# 只需在「小程序后台 → 开发管理 → 开发设置 → 小程序代码上传 → IP 白名单」加一次。
#
# 前置（一次性）：
#   1. 云主机已装便携版 Node：/home/ubuntu/node/bin/node（见 docs/交付说明 部署记录 #16）
#   2. 云主机已装 miniprogram-ci：/home/ubuntu/wx-ci/node_modules/miniprogram-ci
#   3. 白名单包含 43.142.101.136
#
# 用法：
#   bash scripts/upload-weapp-remote.sh --key "E:\path\to\private.wx<appid>.key" \
#        --version 0.1.36 --desc "说明"
#
# 说明：本脚本在本地构建产物基础上打包 dist + 上传脚本，连同密钥临时传到云主机
#      /home/ubuntu/wx-ci（密钥权限 600），上传完成后可选清理密钥。

set -euo pipefail

HOST="${WX_CI_HOST:-ubuntu@43.142.101.136}"
SSH_KEY="${WX_CI_SSH_KEY:-$HOME/.ssh/id_ed25519}"
APPID="${WX_APPID:-wx0faa231afc0dafcb}"
REMOTE_DIR=/home/ubuntu/wx-ci
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

KEY_PATH=""
VERSION=""
DESC=""
CLEAN="1"
while [ $# -gt 0 ]; do
  case "$1" in
    --key) KEY_PATH="$2"; shift 2 ;;
    --version) VERSION="$2"; shift 2 ;;
    --desc) DESC="$2"; shift 2 ;;
    --keep-key) CLEAN="0"; shift ;;
    *) echo "未知参数：$1"; exit 2 ;;
  esac
done

[ -n "$KEY_PATH" ] && [ -n "$VERSION" ] || { echo "缺少 --key 或 --version"; exit 2; }
[ -f "$KEY_PATH" ] || { echo "密钥不存在：$KEY_PATH"; exit 2; }
[ -f "$ROOT/apps/miniapp/dist/app.js" ] || { echo "缺少 apps/miniapp/dist，请先运行 make build（或 taro build --type weapp）"; exit 2; }

STAGE="$(mktemp -d)"
trap 'rm -rf "$STAGE"' EXIT

cp -r "$ROOT/apps/miniapp/dist" "$STAGE/dist"
cp "$ROOT/apps/miniapp/project.config.json" "$STAGE/"
cp "$ROOT/scripts/upload-weapp.mjs" "$STAGE/"
cp "$KEY_PATH" "$STAGE/private.key"
mkdir -p "$STAGE/src"
echo "// 占位：dist 由本地构建，服务器只负责上传" > "$STAGE/src/index.ts"

tar -czf "$STAGE/pkg.tar.gz" -C "$STAGE" dist project.config.json upload-weapp.mjs private.key src

echo "→ 上传产物到 $HOST:$REMOTE_DIR"
scp -i "$SSH_KEY" -o IdentitiesOnly=yes "$STAGE/pkg.tar.gz" "$HOST:/tmp/wx-ci-pkg.tar.gz"

echo "→ 云主机执行 miniprogram-ci"
ssh -i "$SSH_KEY" -o IdentitiesOnly=yes -o BatchMode=yes "$HOST" bash -s <<REMOTE
set -u
export PATH=/home/ubuntu/node/bin:\$PATH
rm -rf $REMOTE_DIR/dist $REMOTE_DIR/src
tar -xzf /tmp/wx-ci-pkg.tar.gz -C $REMOTE_DIR || { echo "解包失败"; exit 1; }
chmod 600 $REMOTE_DIR/private.key
cd $REMOTE_DIR
node $REMOTE_DIR/upload-weapp.mjs \
  --project $REMOTE_DIR \
  --key $REMOTE_DIR/private.key \
  --appid $APPID \
  --version $VERSION \
  --desc "$DESC"
if [ "$CLEAN" = "1" ]; then rm -f $REMOTE_DIR/private.key; echo "已清理服务器上的密钥"; fi
REMOTE
