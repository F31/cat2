#!/usr/bin/env bash
# 为已部署的管理后台增加一个新域名（同一台机器、同一 SPA 与后端，独立证书）。
# 用法：
#   ACME_EMAIL=ops@example.com sudo -E DOMAIN=bjmpf.com bash deploy/scripts/add-domain.sh
# 可选环境变量：
#   EXTRA_DOMAINS   额外 SAN（默认 www.$DOMAIN；留空字符串表示不加）
#   ACME_MODE       webroot（默认，需 80 端口可达且域名已备案）| alpn（80 被封时用，签发时短暂停 Nginx）
#   SKIP_DNS_CHECK  1=跳过解析检查
#
# 脚本只新增 <domain>.conf 站点文件并 reload Nginx，不修改既有站点配置。
set -euo pipefail

DOMAIN="${DOMAIN:-bjmpf.com}"
EXTRA_DOMAINS="${EXTRA_DOMAINS-www.$DOMAIN}"
EMAIL="${ACME_EMAIL:-${CERTBOT_EMAIL:-}}"
MODE="${ACME_MODE:-webroot}"
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
NGINX_SITE="/etc/nginx/sites-available/catcube-${DOMAIN}.conf"
CERT_DIR="/etc/letsencrypt/live/${DOMAIN}"
WEBROOT="/var/www/certbot"

log() { printf '[add-domain] %s\n' "$*"; }
die() { printf '[add-domain] ERROR: %s\n' "$*" >&2; exit 1; }

[[ $EUID -eq 0 ]] || die "请用 root 或 sudo 执行"
command -v nginx >/dev/null || die "未安装 nginx"
command -v systemctl >/dev/null || die "需要 systemd"
if [[ -z "$EMAIL" ]]; then
  # 已有 acme.sh 账号（/root/.acme.sh）时可复用，不必重复提供邮箱
  [[ -f /root/.acme.sh/account.conf ]] || die "首次签发需设置 ACME_EMAIL（证书到期提醒邮箱）"
  log "未提供 ACME_EMAIL，复用已有 acme.sh 账号"
fi

# 1) 解析检查：域名必须已经指向本机公网 IP，否则证书签发必然失败
if [[ "${SKIP_DNS_CHECK:-0}" != "1" ]]; then
  RESOLVED="$(getent ahostsv4 "$DOMAIN" | awk 'NR==1{print $1}' || true)"
  [[ -n "$RESOLVED" ]] || die "域名 $DOMAIN 尚未解析（请先添加 A 记录指向本机）"
  LOCAL_IP="$(curl -fsS --max-time 5 https://api.ipify.org 2>/dev/null || true)"
  if [[ -n "$LOCAL_IP" && "$RESOLVED" != "$LOCAL_IP" ]]; then
    log "警告：$DOMAIN 解析到 $RESOLVED，本机公网 IP 为 $LOCAL_IP（如经 CDN/代理可忽略）"
  fi
fi

# 2) 依赖
if ! command -v acme.sh >/dev/null; then
  apt-get update
  DEBIAN_FRONTEND=noninteractive apt-get install -y acme.sh
fi
command -v acme.sh >/dev/null || die "acme.sh 安装失败"
install -d -m 755 "$WEBROOT" "$CERT_DIR"

# 3) 证书已存在则直接启用 HTTPS；否则先装 HTTP 引导配置再签发
if openssl x509 -in "$CERT_DIR/fullchain.pem" -noout -checkend 86400 >/dev/null 2>&1; then
  log "证书已存在，跳过签发（直接启用 HTTPS）"
else
  install -m 644 "$REPO_ROOT/deploy/nginx/catcube-bjmpf-http.conf" "$NGINX_SITE"
  ln -sf "$NGINX_SITE" "/etc/nginx/sites-enabled/catcube-${DOMAIN}.conf"
  nginx -t
  systemctl reload nginx
  log "已启用 HTTP 引导配置：$NGINX_SITE"

  # 4) 签发证书
  ISSUE_ARGS=(-d "$DOMAIN")
  if [[ -n "$EXTRA_DOMAINS" ]]; then
    for d in ${EXTRA_DOMAINS//,/ }; do ISSUE_ARGS+=(-d "$d"); done
  fi
  ACCOUNT_ARGS=()
  [[ -n "$EMAIL" ]] && ACCOUNT_ARGS=(--accountemail "$EMAIL")

  case "$MODE" in
    webroot)
      log "使用 HTTP-01（webroot）签发：${ISSUE_ARGS[*]}"
      acme.sh --issue --server letsencrypt --keylength 2048 "${ISSUE_ARGS[@]}" \
        "${ACCOUNT_ARGS[@]}" \
        -w "$WEBROOT" \
        --key-file "$CERT_DIR/privkey.pem" \
        --cert-file "$CERT_DIR/cert.pem" \
        --ca-file "$CERT_DIR/chain.pem" \
        --fullchain-file "$CERT_DIR/fullchain.pem" \
        --reloadcmd "systemctl reload nginx"
      ;;
    alpn)
      log "使用 TLS-ALPN-01 签发（会短暂停止 Nginx，所有站点约 10-30s 不可用）"
      acme.sh --issue --alpn --server letsencrypt --keylength 2048 "${ISSUE_ARGS[@]}" \
        "${ACCOUNT_ARGS[@]}" \
        --pre-hook "systemctl stop nginx" \
        --post-hook "systemctl start nginx" \
        --key-file "$CERT_DIR/privkey.pem" \
        --cert-file "$CERT_DIR/cert.pem" \
        --ca-file "$CERT_DIR/chain.pem" \
        --fullchain-file "$CERT_DIR/fullchain.pem" \
        --reloadcmd "systemctl start nginx"
      ;;
    *) die "ACME_MODE 只能是 webroot 或 alpn" ;;
  esac
fi

# 5) 启用 HTTPS 配置（覆盖引导配置，保留备份）
if [[ -f "$NGINX_SITE" ]]; then
  cp -a "$NGINX_SITE" "${NGINX_SITE}.bak.$(date +%Y%m%d%H%M%S)"
fi
install -m 644 "$REPO_ROOT/deploy/nginx/catcube-bjmpf.conf" "$NGINX_SITE"
nginx -t
systemctl reload nginx
systemctl is-active --quiet nginx || die "nginx 未处于运行状态"

# 6) 校验（reload 后 worker 切换有毫秒级延迟，重试几次避免误报）
log "本机校验 https://${DOMAIN}/readyz"
OK=0
for i in 1 2 3 4 5; do
  if curl -fsS --resolve "${DOMAIN}:443:127.0.0.1" "https://${DOMAIN}/readyz" >/dev/null 2>&1; then
    OK=1
    break
  fi
  sleep 1
done
[[ $OK -eq 1 ]] || die "HTTPS 校验失败，请检查证书与 Nginx 配置"
openssl s_client -connect 127.0.0.1:443 -servername "$DOMAIN" </dev/null 2>/dev/null \
  | grep -E 'subject=|issuer=|Verify return code' || true

log "完成：https://${DOMAIN}"
log "证书续期沿用 acme.sh 的 cron（/etc/cron.d/acme.sh），无需额外配置"
