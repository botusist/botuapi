# BotuAPI Server — API SaaS multiempresa

Servidor independente em Go que incorpora `whatsmeow` e oferece sessões isoladas por empresa, tokens com hash e escopos, rate limit, QR Code renovável, reconexão após reinício, texto, quick replies, botões de URL, listas e webhooks persistentes.

## Estado real da implementação

O código compila e os testes automatizados locais passam. Em 23/12/2026 foram homologados em aparelho real: pareamento e recuperação da sessão, texto UTF-8, entrega, leitura, botões `quick_reply` e o evento `message.button_clicked`. Botões de URL e listas continuam experimentais até homologação própria. Uma resposta bem-sucedida de envio significa somente que o servidor do WhatsApp aceitou a mensagem; entrega e leitura são eventos separados.

O SQLite fica restrito às credenciais criptográficas geridas pelo `sqlstore` oficial do whatsmeow. Empresas, tokens, sessões, eventos e entregas de webhook podem usar MySQL 8 com `utf8mb4` por meio de `BOTUAPI_APP_DRIVER=mysql`. O modo SQLite permanece disponível para desenvolvimento e migra automaticamente a instalação local anterior.

## Dependências de runtime

- Linux amd64;
- acesso de saída HTTPS/WebSocket para os serviços do WhatsApp;
- diretório gravável para o banco SQLite da etapa 1;
- nenhum Node.js, CGO ou `libsqlite3` é necessário.

## Executar localmente

Requer Go 1.27.5. Copie `.env.example`, exporte as variáveis e execute:

```sh
go test ./...
go run ./cmd/botuapi
```

O endereço padrão é `:8899`. O site e `GET /healthz`, `GET /readyz` e `GET /openapi.yaml` são públicos. A API aceita `Authorization: Bearer TOKEN`; o portal usa uma sessão própria em cookie `HttpOnly`.

## Site, contas e painéis

O binário entrega toda a experiência web, sem CDN ou dependência externa em runtime:

- `/`: site público responsivo;
- `/cadastro/`: cria atomicamente empresa, assinatura Starter e proprietário;
- `/entrar/`: autenticação do cliente com senha bcrypt;
- `/app/`: portal da empresa para sessões, consumo, mensagens, webhooks, auditoria e tokens;
- `/admin/`: console da plataforma para criar, editar, suspender, reativar ou excluir empresas, além de gerenciar assinaturas e o CRUD do catálogo de planos.

A sessão do cliente dura até sete dias e usa cookie `HttpOnly`, `SameSite=Strict` e `Secure` sob HTTPS. O console administrativo exige o token de `BOTUAPI_API_TOKEN`, mantido somente em `sessionStorage` do navegador. Os arquivos HTML, JavaScript e CSS são incluídos no binário com `go:embed`.

Uma documentação interativa estilo Swagger está disponível em `GET /docs/`, com exemplos, autorização Bearer e execução de requisições no ambiente atual. O contrato OpenAPI 3.1 bruto permanece disponível sem autenticação em `GET /openapi.yaml`. Para recompilar os assets locais do Swagger UI e do Tailwind e validar o contrato durante o desenvolvimento, use Node.js 22:

```sh
npm ci
npm run build:docs
npm run build:css
npm run lint:openapi
```

## Executar a pilha SaaS com MySQL

Copie `.env.example` para `.env`, troque todas as senhas e segredos e execute:

```sh
docker compose up --build -d
docker compose ps
curl http://127.0.0.1:8899/readyz
```

O token de `BOTUAPI_API_TOKEN` é cadastrado apenas pelo SHA-256 como token bootstrap da empresa principal. Tokens adicionais são exibidos uma única vez na criação e podem receber os escopos `sessions:read`, `sessions:write`, `messages:send`, `messages:read`, `webhooks:read`, `webhooks:write`, `billing:read`, `audit:read` e `tokens:write`.

No Laragon com MySQL 8.4 e usuário root local sem senha, o DSN de desenvolvimento é `root:@tcp(127.0.0.1:3306)/botuapi?parseTime=true&charset=utf8mb4&collation=utf8mb4_unicode_ci`. Use credenciais exclusivas e senha forte fora do ambiente local.

## Instalação automática no Ubuntu 24.04

Em um servidor Ubuntu 24.04 LTS novo, aponte previamente um registro DNS `A` ou `AAAA` para o servidor e execute como usuário com `sudo`:

```sh
curl -fsSL https://raw.githubusercontent.com/botusist/botuapi/main/scripts/install-ubuntu.sh | sudo bash
```

O instalador solicita o domínio e um e-mail para o certificado, instala o Docker pelo repositório oficial, gera segredos aleatórios e inicia MySQL 8.4, BotuAPI e Caddy. Somente as portas `80` e `443` são publicadas; o Caddy obtém e renova o SSL automaticamente. As credenciais ficam em `/opt/botuapi/.env` com permissão `600`.

Depois da instalação, use:

```sh
sudo botuapi-ctl status
sudo botuapi-ctl health
sudo botuapi-ctl credentials
sudo botuapi-ctl logs
sudo botuapi-ctl backup
sudo botuapi-ctl update
```

Para automação sem perguntas, passe as variáveis ao `sudo`:

```sh
curl -fsSL https://raw.githubusercontent.com/botusist/botuapi/main/scripts/install-ubuntu.sh | \
  sudo BOTUAPI_DOMAIN=api.empresa.com ACME_EMAIL=admin@empresa.com bash
```

O certificado público exige que o domínio resolva para o servidor e que as portas `80/443` estejam liberadas no provedor da VPS.

## Empresas e tokens

O token bootstrap pode criar uma empresa:

```sh
curl -X POST http://127.0.0.1:8899/api/v1/companies \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"Cliente A"}'
```

Depois, emita um token limitado para o ID retornado:

```sh
curl -X POST http://127.0.0.1:8899/api/v1/companies/EMPRESA/tokens \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"Integração","scopes":["sessions:read","sessions:write","messages:send"],"rate_limit_per_minute":120}'
```

Sessões são gravadas com `company_id`; listagem, consulta, QR, ações e envios verificam a empresa autenticada sem revelar a existência de recursos de outra empresa. A revogação de token é imediata pelo endpoint `DELETE /api/v1/companies/{empresa}/tokens/{token}`.

## Planos, cotas e auditoria

Novas empresas iniciam no plano `starter`; a empresa bootstrap usa `business`. O catálogo pode ser listado, criado, consultado, atualizado e excluído em `/api/v1/plans`; as mutações exigem `platform:admin` e um plano com assinaturas vinculadas não pode ser excluído. O consumo mensal da empresa autenticada está em `GET /api/v1/usage`. O token de plataforma altera uma assinatura com `PUT /api/v1/companies/{id}/subscription` e corpo `{"plan_id":"professional"}`.

As cotas são reservadas atomicamente antes do envio e cobrem quantidade de mensagens, bytes de mídia e sessões simultâneas. Um envio que falha antes de ser aceito devolve a reserva. Excesso de cota retorna HTTP 402 com `quota_exceeded`.

Toda mutação autenticada gera uma entrada de auditoria com empresa, token, método, rota, status, origem e user-agent, sem corpo da requisição ou segredo. Consulte `GET /api/v1/audit?limit=50`.

## Idempotência e histórico

Todos os endpoints de envio aceitam `Idempotency-Key`. A chave é única por empresa e vinculada ao hash do payload. Uma repetição idêntica retorna a resposta persistida com `X-Idempotent-Replay: true`; a mesma chave com outro conteúdo retorna HTTP 409. Quando o cabeçalho não é enviado, a API gera uma chave e a devolve na resposta.

```sh
curl -X POST http://127.0.0.1:8899/api/v1/messages/text \
  -H "Authorization: Bearer $TOKEN" \
  -H "Idempotency-Key: pedido-12345678" \
  -H 'Content-Type: application/json' \
  -d '{"session_id":"SESSAO","to":"5514999999999","text":"Olá"}'
```

Use `GET /api/v1/messages` para consultar o histórico, com filtros opcionais `session_id`, `status`, `before` e `limit`. `GET /api/v1/messages/{id}` retorna um item. Os recibos do WhatsApp atualizam os estados persistidos para `delivered` e `read`.

## Fluxo de pareamento

```sh
TOKEN='o-mesmo-valor-de-BOTUAPI_API_TOKEN'

curl -sS -X POST http://127.0.0.1:8899/api/v1/sessions \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"name":"numero-principal"}'

curl -sS -X POST http://127.0.0.1:8899/api/v1/sessions/SESSAO/connect \
  -H "Authorization: Bearer $TOKEN"

curl -sS http://127.0.0.1:8899/api/v1/sessions/SESSAO/qr \
  -H "Authorization: Bearer $TOKEN"
```

O campo `png_base64` é um PNG. Se o QR expirar, o consumidor deve consultar novamente; o canal troca o código automaticamente. Se todos os códigos expirarem, chame `connect` outra vez.

## Enviar texto, botões e reações

```sh
curl -sS -X POST http://127.0.0.1:8899/api/v1/messages/text \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"session_id":"SESSAO","to":"5514999999999","text":"Teste autorizado"}'

curl -sS -X POST http://127.0.0.1:8899/api/v1/messages/buttons \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"session_id":"SESSAO","to":"5514999999999","text":"Como podemos ajudar?","buttons":[{"id":"vendas","text":"Vendas"},{"id":"suporte","text":"Suporte"}]}'

curl -sS -X POST http://127.0.0.1:8899/api/v1/messages/reaction \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"session_id":"SESSAO","to":"5514999999999","message_id":"3EB012345678","emoji":"👍","from_me":false}'
```

Reações recebidas são publicadas no webhook como `message.reaction`, com `target_message_id`, `emoji` e `removed`.

Botões de URL usam `/api/v1/messages/url-buttons` e listas usam `/api/v1/messages/list`; eles são separados para permitir homologação e relatório de compatibilidade independentes.

## Enviar mídia

Imagem, áudio, vídeo, documento e figurinha usam, respectivamente, `/api/v1/messages/image`, `/audio`, `/video`, `/document` e `/sticker`. Envie `multipart/form-data` com `session_id`, `to`, `file` e, quando aplicável, `caption` e `ptt`. O limite atual é 32 MiB. Figurinha exige WebP; documentos preservam o nome do arquivo.

```sh
curl -X POST http://127.0.0.1:8899/api/v1/messages/document \
  -H "Authorization: Bearer $TOKEN" \
  -H "Idempotency-Key: documento-12345678" \
  -F session_id=SESSAO -F to=5514999999999 \
  -F caption='Contrato' -F file=@contrato.pdf
```

Os uploads usam a criptografia e o armazenamento de mídia do whatsmeow. Os formatos estão implementados, mas permanecem `experimental` até homologação separada em aparelho real.

## Webhooks

Informe `webhook_url` ao criar a sessão. URLs privadas, loopback, credenciais embutidas e redirecionamentos são rejeitados. O corpo contém `event_id`, `type`, `timestamp`, `session_id` e `data`, sem credenciais de sessão. A assinatura está em:

Imagens recebidas são publicadas como `message.received`, com `data.media_type` igual a `image`, `data.media_id`, `data.media_mime_type` e a legenda em `data.text`. Baixe a imagem com `GET /api/v1/sessions/{session_id}/media/{media_id}` usando um token da empresa com escopo `messages:read`. O arquivo fica em armazenamento privado junto aos dados da API; uma limpeza iniciada no recebimento de imagens remove arquivos com mais de 30 dias. Se o download ou armazenamento falhar, o evento contém `data.media_error` em vez de `data.media_id`. O suporte de recebimento de áudio, vídeo e documentos ainda não está implementado.

```text
X-BotuAPI-Signature-256: sha256=HEX(HMAC-SHA256(BOTUAPI_WEBHOOK_SECRET, corpo_bruto))
```

Os eventos e as entregas são persistidos atomicamente no banco da aplicação. O entregador faz até oito tentativas, inclusive após reinício, com intervalos de 5 segundos, 30 segundos, 2 minutos, 10 minutos, 30 minutos, 2 horas e 6 horas.

O histórico de entrega está disponível em `GET /api/v1/webhooks/deliveries`. Entregas `failed` ou `delivered` podem ser novamente enfileiradas por `POST /api/v1/webhooks/deliveries/{event_id}/retry`. O endpoint expõe apenas esquema e host do destino, sem caminho ou parâmetros sensíveis.

## Build Linux e systemd

```sh
chmod +x scripts/build.sh
./scripts/build.sh
sudo useradd --system --home /var/lib/botuapi --shell /usr/sbin/nologin botuapi
sudo install -d -o botuapi -g botuapi -m 0750 /opt/botuapi /var/lib/botuapi /etc/botuapi
sudo install -m 0755 bin/botuapi-linux-amd64 /opt/botuapi/
sudo install -m 0644 deploy/botuapi.service /etc/systemd/system/
```

No arquivo `/etc/botuapi/botuapi.env`, use `BOTUAPI_STORE_DSN=file:/var/lib/botuapi/whatsmeow.db?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)`. Depois execute `systemctl daemon-reload && systemctl enable --now botuapi`.

## Backup e restauração

Na implantação com Docker Compose, o backup inclui um dump transacional do MySQL e uma cópia consistente do volume que guarda as credenciais SQLite do WhatsApp. A API é interrompida apenas durante o snapshot das credenciais e reiniciada mesmo se o processo falhar.

```sh
chmod +x scripts/backup.sh scripts/restore.sh
./scripts/backup.sh
```

Cada diretório em `backups/` contém `mysql.sql.gz`, `credentials.tar.gz` e `SHA256SUMS`. Copie esse diretório para armazenamento externo criptografado e aplique sua política de retenção. Para restaurar, mantenha o MySQL saudável e execute deliberadamente:

```sh
./scripts/restore.sh backups/botuapi-AAAAMMDDTHHMMSSZ --confirm
curl http://127.0.0.1:8899/readyz
```

A restauração valida todos os checksums antes de parar a API e substituir os dados. Ela é destrutiva para o banco e o volume atuais; faça primeiro um novo backup quando eles ainda forem necessários.

## Homologação necessária

Para concluir a etapa 1 ainda são necessários um número autorizado e aparelhos destinatários. Registre para cada teste: data, modelo, sistema/versão, versão do WhatsApp, tipo (`quick_reply`, `cta_url` ou lista), exibição, clique, ID recebido e recibos. Não use números ou destinatários sem autorização e não trate envio aceito como prova de renderização.

## Limites desta entrega

Ainda não foram implementados adaptador Automa nem fila assíncrona de saída. A mídia ainda requer homologação em aparelho real. O rate limit atual é por instância; uma implantação horizontal deverá movê-lo para armazenamento compartilhado. Os scripts de backup e restauração estão disponíveis, mas o agendamento e a retenção externa dependem do ambiente de implantação.

Se este script te ajudou? Faça uma Doação para chave pix: botusist@gmail.com
