#!/usr/bin/env sh
set -eu

backup_root=${1:-backups}
timestamp=$(date -u +%Y%m%dT%H%M%SZ)
backup_dir=${backup_root%/}/botuapi-${timestamp}
mysql_tmp=${backup_dir}/mysql.sql.tmp
credentials_tmp=${backup_dir}/credentials.tar.gz.tmp
app_stopped=0

cleanup() {
  rm -f -- "$mysql_tmp" "$credentials_tmp"
  if [ "$app_stopped" -eq 1 ]; then
    docker compose start botuapi >/dev/null
  fi
}
trap cleanup EXIT HUP INT TERM

mkdir -p -- "$backup_dir"

docker compose exec -T mysql sh -eu -c '
  MYSQL_PWD=$MYSQL_ROOT_PASSWORD
  export MYSQL_PWD
  exec mysqldump --user=root --single-transaction --quick --routines --triggers --events --set-gtid-purged=OFF "$MYSQL_DATABASE"
' > "$mysql_tmp"
test -s "$mysql_tmp"
gzip -c "$mysql_tmp" > "$backup_dir/mysql.sql.gz"
rm -f -- "$mysql_tmp"

# SQLite uses WAL. Stopping the API before archiving its volume guarantees a
# consistent credential store and avoids copying a database mid-transaction.
docker compose stop botuapi >/dev/null
app_stopped=1
docker compose run --rm --no-deps --entrypoint sh botuapi -eu -c \
  'tar -C /var/lib/botuapi -czf - .' > "$credentials_tmp"
test -s "$credentials_tmp"
mv -- "$credentials_tmp" "$backup_dir/credentials.tar.gz"

(
  cd "$backup_dir"
  sha256sum mysql.sql.gz credentials.tar.gz > SHA256SUMS
)

docker compose start botuapi >/dev/null
app_stopped=0
trap - EXIT HUP INT TERM
printf '%s\n' "Backup concluído em $backup_dir"
