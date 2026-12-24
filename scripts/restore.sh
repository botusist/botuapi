#!/usr/bin/env sh
set -eu

usage() {
  printf '%s\n' "Uso: $0 DIRETORIO_DO_BACKUP --confirm"
  exit 2
}

[ "$#" -eq 2 ] || usage
backup_dir=${1%/}
[ "$2" = "--confirm" ] || usage
[ -d "$backup_dir" ] || { printf '%s\n' "Backup não encontrado: $backup_dir" >&2; exit 1; }

for required in mysql.sql.gz credentials.tar.gz SHA256SUMS; do
  [ -f "$backup_dir/$required" ] || { printf '%s\n' "Arquivo ausente: $required" >&2; exit 1; }
done

(
  cd "$backup_dir"
  sha256sum -c SHA256SUMS
)

mysql_tmp=$(mktemp "${TMPDIR:-/tmp}/botuapi-restore.XXXXXX.sql")
app_stopped=0
cleanup() {
  rm -f -- "$mysql_tmp"
  if [ "$app_stopped" -eq 1 ]; then
    docker compose start botuapi >/dev/null
  fi
}
trap cleanup EXIT HUP INT TERM

gzip -dc "$backup_dir/mysql.sql.gz" > "$mysql_tmp"
test -s "$mysql_tmp"

docker compose stop botuapi >/dev/null
app_stopped=1

docker compose exec -T mysql sh -eu -c '
  MYSQL_PWD=$MYSQL_ROOT_PASSWORD
  export MYSQL_PWD
  exec mysql --user=root "$MYSQL_DATABASE"
' < "$mysql_tmp"

# The target is intentionally fixed inside the named application volume.
docker compose run --rm --no-deps --entrypoint sh botuapi -eu -c '
  find /var/lib/botuapi -mindepth 1 -maxdepth 1 -exec rm -rf -- {} +
  tar -C /var/lib/botuapi -xzf -
' < "$backup_dir/credentials.tar.gz"

docker compose start botuapi >/dev/null
app_stopped=0
rm -f -- "$mysql_tmp"
trap - EXIT HUP INT TERM
printf '%s\n' "Restauração concluída a partir de $backup_dir"
