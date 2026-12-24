# BotuAPI Server — prova funcional da etapa 1

Servidor independente em Go que incorpora `whatsmeow` e implementa a primeira etapa: sessões, QR Code renovável, persistência de credenciais, reconexão após reinício, texto, quick replies, botões de URL, listas e recebimento da seleção por webhook.

## Estado real da implementação

O código compila e os testes automatizados locais passam. Em 23/12/2026 foram homologados em aparelho real: pareamento e recuperação da sessão, texto UTF-8, entrega, leitura, botões `quick_reply` e o evento `message.button_clicked`. Botões de URL e listas continuam experimentais até homologação própria. Uma resposta bem-sucedida de envio significa somente que o servidor do WhatsApp aceitou a mensagem; entrega e leitura são eventos separados.

O `sqlstore` da revisão fixada do whatsmeow declara suporte completo apenas a SQLite e PostgreSQL. Como o produto exige MySQL e proíbe PostgreSQL, esta etapa usa SQLite exclusivamente para as credenciais geridas pelo próprio whatsmeow. Não foi criado um adaptador MySQL incompleto. MySQL 8 para empresas, filas, consumo e auditoria pertence à próxima etapa; um adaptador de credenciais só deve ser feito depois de validar todas as interfaces públicas e a suíte completa de persistência criptográfica.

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

O endereço padrão é `:8899`. `GET /healthz` e `GET /readyz` não exigem autenticação; as demais rotas exigem `Authorization: Bearer TOKEN`.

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

## Enviar texto e botões

```sh
curl -sS -X POST http://127.0.0.1:8899/api/v1/messages/text \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"session_id":"SESSAO","to":"5514999999999","text":"Teste autorizado"}'

curl -sS -X POST http://127.0.0.1:8899/api/v1/messages/buttons \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"session_id":"SESSAO","to":"5514999999999","text":"Como podemos ajudar?","buttons":[{"id":"vendas","text":"Vendas"},{"id":"suporte","text":"Suporte"}]}'
```

Botões de URL usam `/api/v1/messages/url-buttons` e listas usam `/api/v1/messages/list`; eles são separados para permitir homologação e relatório de compatibilidade independentes.

## Webhooks

Informe `webhook_url` ao criar a sessão. URLs privadas, loopback, credenciais embutidas e redirecionamentos são rejeitados. O corpo contém `event_id`, `type`, `timestamp`, `session_id` e `data`, sem credenciais de sessão. A assinatura está em:

```text
X-BotuAPI-Signature-256: sha256=HEX(HMAC-SHA256(BOTUAPI_WEBHOOK_SECRET, corpo_bruto))
```

Os eventos e as entregas são persistidos atomicamente no SQLite. O entregador faz até oito tentativas, inclusive após reinício, com intervalos de 5 segundos, 30 segundos, 2 minutos, 10 minutos, 30 minutos, 2 horas e 6 horas. A consulta do histórico e o reenvio manual por API ainda não foram implementados.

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

## Homologação necessária

Para concluir a etapa 1 ainda são necessários um número autorizado e aparelhos destinatários. Registre para cada teste: data, modelo, sistema/versão, versão do WhatsApp, tipo (`quick_reply`, `cta_url` ou lista), exibição, clique, ID recebido e recibos. Não use números ou destinatários sem autorização e não trate envio aceito como prova de renderização.

## Limites desta entrega

Ainda não foram implementados mídia, fila MySQL, multiempresa, tokens por empresa/escopos, rate limit, idempotência, consulta/reenvio manual de webhooks, painel, planos, OpenAPI completo ou adaptador Automa. Esses itens pertencem às etapas seguintes, depois da prova real dos recursos interativos.
