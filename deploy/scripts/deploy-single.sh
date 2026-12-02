#!/usr/bin/env bash
# 单机部署：构建后端镜像并重启 api/worker，可选地切换管理端静态。
# 用法（在 /home/ubuntu/catcube 下）：
#   bash deploy/scripts/deploy-single.sh                      # 只发后端
#   bash deploy/scripts/deploy-single.sh /tmp/catcube-admin.tar.gz   # 后端 + 管理端
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

ENV_FILE="${ENV_FILE:-deploy/compose/.env.single}"
COMPOSE="${COMPOSE:-deploy/compose/docker-compose.single.yml}"
ADMIN_TAR="${1:-}"
HEALTH_URL="${HEALTH_URL:-http://127.0.0.1:8080/healthz}"

if [[ ! -f "$ENV_FILE" ]]; then
  echo "缺少 $ENV_FILE（按 deploy/compose/.env.single.example 配置）" >&2
  exit 1
fi
if [[ ! -f "$COMPOSE" ]]; then
  echo "缺少 $COMPOSE" >&2
  exit 1
fi

echo "==> 1/3 构建并重启 api / worker"
docker compose --env-file "$ENV_FILE" -f "$COMPOSE" up -d --build api worker

echo "==> 2/3 等待健康检查 $HEALTH_URL"
ok=0
for i in $(seq 1 30); do
  if curl -fsS --max-time 2 "$HEALTH_URL" >/dev/null 2>&1; then
    ok=1
    echo "    healthz OK（第 ${i} 次探测）"
    break
  fi
  sleep 2
done
if [[ "$ok" -ne 1 ]]; then
  echo "    healthz 超时，请查看：docker compose --env-file $ENV_FILE -f $COMPOSE logs --tail=120 api" >&2
  exit 1
fi

if [[ -n "$ADMIN_TAR" ]]; then
  echo "==> 3/3 发布管理端静态：$ADMIN_TAR"
  [[ -f "$ADMIN_TAR" ]] || { echo "找不到 $ADMIN_TAR" >&2; exit 1; }
  NEW=/var/www/catcube-admin.new
  sudo rm -rf "$NEW"
  sudo mkdir -p "$NEW"
  sudo tar -xzf "$ADMIN_TAR" -C "$NEW"
  if [[ -d /var/www/catcube-admin ]]; then
    sudo mv /var/www/catcube-admin "/var/www/catcube-admin.old.$(date +%s)"
  fi
  sudo mv "$NEW" /var/www/catcube-admin
  sudo nginx -t
  sudo systemctl reload nginx
  echo "    管理端已切换（旧目录保留为 /var/www/catcube-admin.old.<时间戳>）"
else
  echo "==> 3/3 跳过管理端（未传 tar 路径）"
fi

echo "==> 完成，当前状态："
docker compose --env-file "$ENV_FILE" -f "$COMPOSE" ps
