# Memória para continuação

Atualizado em 24/12/2026 (America/Sao_Paulo).

## Estado validado

- Servidor Go/whatsmeow inicia localmente em `127.0.0.1:8899`.
- Uma sessão de homologação está pareada e suas credenciais estão persistidas apenas no banco local ignorado pelo Git.
- Reinício e recuperação automática da conexão foram validados.
- Os endpoints `/healthz` e `/readyz` responderam corretamente.
- Envio de texto, entrega e leitura foram confirmados em aparelho real.
- A API agora exige JSON UTF-8 e não aceita silenciosamente texto em codificação inválida.
- Botões `quick_reply` reais foram exibidos no aparelho destinatário.
- O clique no botão **Sim** retornou `button_id: sim_2` e foi salvo como `message.button_clicked`.
- O servidor foi encerrado normalmente ao final dos testes.
- Em 24/12/2026 foi implementada a fila persistente de webhooks no SQLite, com até oito tentativas e recuperação após reinício.
- A assinatura HMAC sobre os bytes exatos do corpo, respostas HTTP de sucesso/falha e o ciclo de persistência/retentativa possuem testes automatizados.
- O endpoint de capacidades agora declara texto e `quick_reply` como homologados em 23/12/2026; URL e listas continuam experimentais.
- Em 24/12/2026 foi iniciada a etapa SaaS: MySQL 8 separado das credenciais SQLite, empresas, tokens com hash/escopos/revogação, rate limit e isolamento de sessões por empresa.
- Foram adicionados Dockerfile, Compose com MySQL 8.4 e migração `utf8mb4`.
- Testes automatizados cobrem criação de empresa/token, autenticação, revogação, rate limit e não vazamento de sessões entre empresas.
- Em 24/12/2026 foram adicionados idempotência de envio por empresa, histórico de mensagens/recibos e consulta/reenvio manual de webhooks.
- Em 24/12/2026 foram implementados endpoints multipart idempotentes para imagem, áudio, vídeo, documento e figurinha; falta homologação em aparelho real.
- Em 24/12/2026 foram implementados planos, assinatura por empresa, cotas mensais atômicas, limite de sessões, consulta de consumo e auditoria persistente.
- Em 24/12/2026 foram adicionados painel administrativo incorporado, Tailwind compilado localmente e contrato OpenAPI 3.1 validado no CI.
- Em 24/12/2026 foram adicionados backup e restauração consistentes do MySQL e do volume de credenciais, com checksum e confirmação explícita.
- Em 24/12/2026 foram adicionados site público, cadastro/login com bcrypt e cookie `HttpOnly`, portal do cliente e console administrativo da plataforma.
- A suíte completa passou no MySQL 8.4.3 do Laragon com `utf8mb4_unicode_ci`; cadastro, suspensão, reativação, login e troca de plano foram validados por HTTP.

## Correção necessária para os botões

Em `internal/session/manager.go`, o formato funcional usa:

- `InteractiveMessage` com `NativeFlowMessage`;
- botão com nome `quick_reply`;
- `MessageVersion: 3`;
- nó adicional `biz/interactive/native_flow`, com `native_flow` versão 9 e nome `mixed`;
- sem wrapper `ViewOnceMessage`.

Sem o nó `biz`, o servidor do WhatsApp aceitava a mensagem, mas o cliente destinatário não exibia a bolha nem os botões.

## Evidências do último teste

- Remetente e destinatário autorizados foram registrados somente na evidência local de homologação.
- Texto UTF-8, mensagem de botões e resposta ao botão foram confirmados; os IDs reais permanecem apenas no registro local.
- Evento persistido: `message.button_clicked`, com `button_id: sim_2`.

Não foram anotados o modelo do aparelho, a versão do sistema operacional nem a versão do WhatsApp. Registrar esses dados na próxima homologação.

## Segurança local

Os valores reais de `BOTUAPI_API_TOKEN` e `BOTUAPI_WEBHOOK_SECRET` não estão neste documento. Configurá-los novamente no PowerShell antes de iniciar o servidor. Ambos exigem no mínimo 32 caracteres.

Exemplo de inicialização:

```powershell
cd D:\Tela2\botuapi
$env:BOTUAPI_STORE_DSN = "file:data/local.db?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
$env:BOTUAPI_WEBHOOK_SECRET = "COLOQUE-UM-SEGREDO-COM-32-CARACTERES"
$env:BOTUAPI_API_TOKEN = "COLOQUE-UM-TOKEN-COM-32-CARACTERES"
$env:BOTUAPI_LISTEN_ADDR = "127.0.0.1:8899"
.\bin\botuapi-windows-amd64.exe
```

Ao chamar a API pelo Windows PowerShell 5.1, converter o JSON explicitamente para UTF-8:

```powershell
$json = $payload | ConvertTo-Json -Depth 6 -Compress
$bytes = [Text.Encoding]::UTF8.GetBytes($json)
Invoke-RestMethod -Method Post -Uri $url -Headers $headers `
  -ContentType "application/json; charset=utf-8" -Body $bytes
```

## Próximos testes da primeira etapa

1. Configurar um receptor HTTP público de teste e confirmar ponta a ponta assinatura HMAC, entrega e retentativa do evento `message.button_clicked` (a implementação e os testes automatizados já estão prontos).
2. Homologar separadamente os botões de URL (`cta_url`) em aparelho real.
3. Homologar listas; se o formato moderno não renderizar, testar e documentar o `ListMessage` legado já implementado.
4. Validar recebimento de texto e publicação do respectivo webhook.
5. Registrar aparelho, sistema operacional e versão do WhatsApp em `docs/HOMOLOGACAO.md`.
6. Atualizar `/api/v1/sessions/{id}/capabilities` apenas depois de cada homologação real.

## Trabalho posterior solicitado

Depois da prova funcional inicial, ainda faltam principalmente:

- fila persistente de mensagens para processamento assíncrono (idempotência e histórico de estados já existem);
- homologação em aparelho real dos tipos de mídia e consultas de consumo;
- exemplos de integração e documentação operacional de VPS;
- testes de isolamento, concorrência e recuperação.

O pedido original contém uma seção posterior que menciona PostgreSQL, mas o requisito anterior é explícito: **não utilizar PostgreSQL** e usar MySQL em toda a solução. Continuar com MySQL, salvo nova orientação do usuário.
