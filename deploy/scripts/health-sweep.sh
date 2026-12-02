set -u
cd /home/ubuntu/cat2 || exit 1
echo "===== 线上巡检 $(date +%F' '%T) ====="
echo "--- 容器状态 ---"
docker ps --format '{{.Names}}\t{{.Status}}' | sort
echo
echo "--- 重启次数/OOM ---"
docker inspect -f '{{.Name}} restarts={{.RestartCount}} oom={{.State.OOMKilled}}' compose-api-1 compose-worker-1 2>&1
echo
echo "--- 健康与核心接口 ---"
for p in /healthz /readyz /api/mp/v1/feed; do
  printf "  %-22s -> " "$p"
  curl -s -o /dev/null -w '%{http_code}\n' "http://127.0.0.1:8080$p"
done
printf "  %-22s -> " "admin /me 无令牌"
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8080/api/admin/v1/me
printf "  %-22s -> " "dict names 批量"
curl -s -o /dev/null -w '%{http_code}\n' "http://127.0.0.1:8080/api/mp/v1/dict/industry/names?codes=0119,012"
printf "  %-22s -> " "media urls 无令牌"
curl -s -o /dev/null -w '%{http_code}\n' -X POST -H 'Content-Type: application/json' -d '{"file_ids":[]}' http://127.0.0.1:8080/api/mp/v1/media/urls
printf "  %-22s -> " "管理端首页"
curl -s -o /dev/null -w '%{http_code}\n' https://cat2.mindbase.fun/
echo
echo "--- 事件/队列健康 ---"
docker exec compose-db-1 psql -U catcube -d catcube -tAc \
  "SELECT 'outbox: status=9(死信)=' || count(*) FILTER (WHERE status=9) || ', status=3(已投递)=' || count(*) FILTER (WHERE status=3) || ', 零值时间=' || count(*) FILTER (WHERE occurred_at < '1970-01-01') FROM sys_outbox" 2>&1 | head -2
docker exec compose-db-1 psql -U catcube -d catcube -tAc \
  "SELECT 'job_queue 待执行=' || count(*) FROM sys_job_queue WHERE status=0" 2>&1 | head -2
echo
echo "--- 数据规模 ---"
docker exec compose-db-1 psql -U catcube -d catcube -tAc \
  "SELECT 'users=' || (SELECT count(*) FROM idn_user) || ', contents=' || (SELECT count(*) FROM cnt_item) || ', orders=' || (SELECT count(*) FROM trd_order) || ', cubes=' || (SELECT count(*) FROM cub_cube) || ', circles=' || (SELECT count(*) FROM cir_circle)" 2>&1 | head -2
echo
echo "--- 资源 ---"
free -m | sed -n 2p
df -h / | tail -1
echo
echo "--- 近 10 分钟错误/panic ---"
docker logs --since 10m compose-api-1 2>&1 | grep -Ei '"level":"ERROR"|panic' | tail -5
docker logs --since 10m compose-worker-1 2>&1 | grep -Ei '"level":"ERROR"|panic' | tail -5
echo "  （无输出即正常）"
echo "--- 回滚镜像留存 ---"
docker images --format '{{.Repository}}:{{.Tag}}' | grep '^catcube-server:rollback-' | sort | tail -5
echo "===== 巡检结束 ====="
