#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

readonly APP_DIR=${BOTUAPI_INSTALL_DIR:-/opt/botuapi}
readonly REPO_URL=${BOTUAPI_REPO_URL:-https://github.com/botusist/botuapi.git}
readonly REPO_BRANCH=${BOTUAPI_BRANCH:-main}
readonly ENV_FILE="$APP_DIR/.env"
readonly COMPOSE_DIR="$APP_DIR/deploy"
readonly COMPOSE_FILE="$APP_DIR/deploy/compose.production.yaml"

DOMAIN=${BOTUAPI_DOMAIN:-}
ACME_CONTACT=${ACME_EMAIL:-}

info() { printf '\n\033[1;36m==> %s\033[0m\n' "$*"; }
ok() { printf '\033[1;32mOK:\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33mAVISO:\033[0m %s\n' "$*" >&2; }
die() { printf '\033[1;31mERRO:\033[0m %s\n' "$*" >&2; exit 1; }

on_error() {
  local line=$1
  printf '\n\033[1;31mA instalacao falhou na linha %s.\033[0m\n' "$line" >&2
  if command -v docker >/dev/null 2>&1 && [[ -f $COMPOSE_FILE && -f $ENV_FILE ]]; then
    docker compose --project-directory "$COMPOSE_DIR" --env-file "$ENV_FILE" -f "$COMPOSE_FILE" ps >&2 || true
  fi
}
trap 'on_error $LINENO' ERR

prompt() {
  local label=$1 value
  [[ -r /dev/tty ]] || die "terminal interativo indisponivel; defina BOTUAPI_DOMAIN e ACME_EMAIL"
  read -r -p "$label" value </dev/tty
  printf '%s' "$value"
}

confirm() {
  local label=$1 answer
  [[ -r /dev/tty ]] || return 1
  read -r -p "$label [s/N] " answer </dev/tty
  [[ $answer =~ ^[sS]([iI][mM])?$ ]]
}

valid_domain() {
  [[ $1 =~ ^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$ ]]
}

valid_email() {
  [[ $1 =~ ^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,63}$ ]]
}

random_hex() {
  openssl rand -hex "$1"
}

compose() {
  docker compose --project-directory "$COMPOSE_DIR" --env-file "$ENV_FILE" -f "$COMPOSE_FILE" "$@"
}

set_env_value() {
  local key=$1 value=$2
  if grep -q "^${key}=" "$ENV_FILE"; then
    sed -i "s|^${key}=.*$|${key}=${value}|" "$ENV_FILE"
  else
    printf '%s=%s\n' "$key" "$value" >>"$ENV_FILE"
  fi
}

[[ $EUID -eq 0 ]] || die "execute como root: curl ... | sudo bash"
[[ -r /etc/os-release ]] || die "nao foi possivel identificar o sistema operacional"
# shellcheck disable=SC1091
source /etc/os-release
[[ ${ID:-} == ubuntu && ${VERSION_ID:-} == 24.04 ]] || die "este instalador requer Ubuntu 24.04 LTS"
[[ $(uname -m) == x86_64 || $(uname -m) == aarch64 ]] || die "arquitetura suportada: amd64 ou arm64"

info "Configuracao do dominio"
while [[ -z $DOMAIN ]]; do DOMAIN=$(prompt "Dominio da BotuAPI (ex.: api.empresa.com): "); done
DOMAIN=${DOMAIN#http://}
DOMAIN=${DOMAIN#https://}
DOMAIN=${DOMAIN%%/*}
DOMAIN=${DOMAIN,,}
valid_domain "$DOMAIN" || die "dominio invalido: $DOMAIN"

while [[ -z $ACME_CONTACT ]]; do ACME_CONTACT=$(prompt "E-mail para avisos do certificado SSL: "); done
valid_email "$ACME_CONTACT" || die "e-mail invalido: $ACME_CONTACT"

info "Validando DNS"
if ! getent ahosts "$DOMAIN" >/dev/null 2>&1; then
  if [[ ${BOTUAPI_SKIP_DNS_CHECK:-0} != 1 ]] && ! confirm "O dominio ainda nao resolve. Continuar mesmo assim?"; then
    die "crie o registro DNS A/AAAA apontando $DOMAIN para este servidor e execute novamente"
  fi
  warn "o SSL sera emitido somente depois que o DNS apontar para este servidor"
else
  ok "$DOMAIN possui resolucao DNS"
fi

info "Instalando dependencias basicas"
export DEBIAN_FRONTEND=noninteractive
apt-get update -y
apt-get install -y ca-certificates curl gnupg git iproute2 openssl

if ! command -v docker >/dev/null 2>&1 || ! docker compose version >/dev/null 2>&1; then
  info "Instalando Docker Engine e Docker Compose"
  install -m 0755 -d /etc/apt/keyrings
  curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
  chmod a+r /etc/apt/keyrings/docker.asc
  cat >/etc/apt/sources.list.d/docker.sources <<EOF
Types: deb
URIs: https://download.docker.com/linux/ubuntu
Suites: ${UBUNTU_CODENAME:-noble}
Components: stable
Architectures: $(dpkg --print-architecture)
Signed-By: /etc/apt/keyrings/docker.asc
EOF
  apt-get update -y
  apt-get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
fi
systemctl enable --now docker
docker info >/dev/null
ok "Docker $(docker version --format '{{.Server.Version}}') e Compose $(docker compose version --short) ativos"

info "Preparando a aplicacao em $APP_DIR"
if [[ ! -e $APP_DIR ]]; then
  git clone --depth 1 --branch "$REPO_BRANCH" "$REPO_URL" "$APP_DIR"
elif [[ -d $APP_DIR/.git ]]; then
  git -C "$APP_DIR" pull --ff-only
else
  die "$APP_DIR ja existe e nao e um checkout Git da BotuAPI"
fi
[[ -f $COMPOSE_FILE ]] || die "compose de producao nao encontrado em $COMPOSE_FILE"

if [[ ! -f $ENV_FILE ]]; then
  cat >"$ENV_FILE" <<EOF
BOTUAPI_DOMAIN=$DOMAIN
ACME_EMAIL=$ACME_CONTACT
BOTUAPI_API_TOKEN=$(random_hex 32)
BOTUAPI_WEBHOOK_SECRET=$(random_hex 32)
BOTUAPI_LOG_LEVEL=info
MYSQL_DATABASE=botuapi
MYSQL_USER=botuapi
MYSQL_PASSWORD=$(random_hex 24)
MYSQL_ROOT_PASSWORD=$(random_hex 32)
EOF
  chmod 600 "$ENV_FILE"
else
  warn "credenciais existentes foram preservadas em $ENV_FILE"
  set_env_value BOTUAPI_DOMAIN "$DOMAIN"
  set_env_value ACME_EMAIL "$ACME_CONTACT"
fi

managed_caddy=$(compose ps -q caddy 2>/dev/null || true)
if [[ -z $managed_caddy ]]; then
  for port in 80 443; do
    if ss -H -ltn "sport = :$port" 2>/dev/null | grep -q .; then
      die "a porta $port ja esta em uso; libere-a antes de instalar"
    fi
  done
fi

if command -v ufw >/dev/null 2>&1 && ufw status | grep -q '^Status: active'; then
  info "Liberando HTTP e HTTPS no UFW ativo"
  ufw allow 80/tcp
  ufw allow 443/tcp
fi

info "Construindo e iniciando MySQL, BotuAPI e Caddy"
compose config --quiet
compose build --pull botuapi
compose up -d --remove-orphans

info "Aguardando a API"
healthy=0
for _ in $(seq 1 60); do
  if compose exec -T caddy wget -q -O /dev/null http://botuapi:8899/readyz 2>/dev/null; then
    healthy=1
    break
  fi
  sleep 2
done
[[ $healthy -eq 1 ]] || { compose logs --tail 100; die "a API nao ficou pronta no tempo esperado"; }
ok "API pronta na rede interna"

ln -sfn "$APP_DIR/scripts/botuapi-ctl.sh" /usr/local/bin/botuapi-ctl
chmod 755 "$APP_DIR/scripts/botuapi-ctl.sh" "$APP_DIR/scripts/install-ubuntu.sh"

set -a
# shellcheck disable=SC1090
source "$ENV_FILE"
set +a

cat >"$APP_DIR/ACESSO.txt" <<EOF
BotuAPI instalada em $(date -u +%Y-%m-%dT%H:%M:%SZ)

Site:              https://${BOTUAPI_DOMAIN}
Cadastro:          https://${BOTUAPI_DOMAIN}/cadastro/
Portal do cliente: https://${BOTUAPI_DOMAIN}/entrar/
Painel admin:      https://${BOTUAPI_DOMAIN}/admin/
Token admin:       ${BOTUAPI_API_TOKEN}

Consulte todas as credenciais: sudo botuapi-ctl credentials
Status: sudo botuapi-ctl status
Logs:   sudo botuapi-ctl logs
EOF
chmod 600 "$APP_DIR/ACESSO.txt"

printf '\n\033[1;32mBotuAPI instalada com sucesso.\033[0m\n\n'
cat "$APP_DIR/ACESSO.txt"
printf '\nO Caddy emitira e renovara o SSL automaticamente. Se o DNS acabou de ser alterado, aguarde a propagacao e acompanhe com: sudo botuapi-ctl logs\n'
