#!/usr/bin/env bash
set -Eeuo pipefail

APP_DIR=${BOTUAPI_INSTALL_DIR:-/opt/botuapi}
ENV_FILE="$APP_DIR/.env"
COMPOSE_DIR="$APP_DIR/deploy"
COMPOSE_FILE="$APP_DIR/deploy/compose.production.yaml"

die() {
  printf 'Erro: %s\n' "$*" >&2
  exit 1
}

[[ $EUID -eq 0 ]] || die "execute com sudo"
[[ -f $ENV_FILE ]] || die "instalacao nao encontrada em $APP_DIR"
[[ -f $COMPOSE_FILE ]] || die "arquivo de producao ausente"

set -a
# shellcheck disable=SC1090
source "$ENV_FILE"
set +a

compose() {
  docker compose --project-directory "$COMPOSE_DIR" --env-file "$ENV_FILE" -f "$COMPOSE_FILE" "$@"
}

show_credentials() {
  cat <<EOF
Site:              https://${BOTUAPI_DOMAIN}
Cadastro:          https://${BOTUAPI_DOMAIN}/cadastro/
Portal do cliente: https://${BOTUAPI_DOMAIN}/entrar/
Painel admin:      https://${BOTUAPI_DOMAIN}/admin/
Token admin:       ${BOTUAPI_API_TOKEN}
Segredo webhook:   ${BOTUAPI_WEBHOOK_SECRET}
Banco MySQL:       ${MYSQL_DATABASE}
Usuario MySQL:     ${MYSQL_USER}
Senha MySQL:       ${MYSQL_PASSWORD}
Senha root MySQL:  ${MYSQL_ROOT_PASSWORD}
EOF
}

case "${1:-help}" in
  status)
    compose ps
    ;;
  health)
    curl --fail --silent --show-error --max-time 15 "https://${BOTUAPI_DOMAIN}/readyz"
    printf '\n'
    ;;
  logs)
    compose logs --tail "${2:-200}" -f
    ;;
  start)
    compose up -d
    ;;
  stop)
    compose stop
    ;;
  restart)
    compose restart
    ;;
  credentials)
    show_credentials
    ;;
  backup)
    mkdir -p "$APP_DIR/backups"
    (
      cd "$APP_DIR"
      COMPOSE_FILE="$COMPOSE_FILE" ./scripts/backup.sh "$APP_DIR/backups"
    )
    ;;
  update)
    git -C "$APP_DIR" pull --ff-only
    compose build --pull botuapi
    compose up -d --remove-orphans
    compose ps
    ;;
  help|--help|-h)
    cat <<'EOF'
Uso: sudo botuapi-ctl COMANDO

  status                 mostra os containers
  health                 verifica a API pelo HTTPS publico
  logs [quantidade]      acompanha os logs (padrao: 200 linhas)
  start|stop|restart     controla os servicos
  credentials            mostra URLs, tokens e senhas locais
  backup                 cria um backup verificado
  update                 baixa e publica uma atualizacao
EOF
    ;;
  *)
    die "comando desconhecido: $1 (use: botuapi-ctl help)"
    ;;
esac
