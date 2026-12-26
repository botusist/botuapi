const $ = selector => document.querySelector(selector);
let company = null;

const docsLink = $('a[href="/openapi.yaml"]');
docsLink.href='/docs/';
docsLink.removeAttribute('target');
docsLink.removeAttribute('rel');
docsLink.textContent = 'Documentação API';

const sessionForm = $('#session-form');
sessionForm.className = 'grid w-full gap-2 sm:w-auto sm:grid-cols-[15rem_22rem_auto]';
const webhookInput = document.createElement('input');
webhookInput.name = 'webhook_url';
webhookInput.type = 'url';
webhookInput.className = 'input min-w-0';
webhookInput.placeholder = 'URL do webhook (opcional)';
webhookInput.setAttribute('aria-label', 'URL do webhook');
sessionForm.insertBefore(webhookInput, sessionForm.querySelector('button'));

const esc = value => String(value ?? '').replace(/[&<>"']/g, character => ({
  '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
}[character]));

async function api(path, options = {}) {
  const headers = {...(options.headers || {})};
  if (options.body && !headers['Content-Type']) headers['Content-Type'] = 'application/json';
  const response = await fetch(path, {...options, headers});
  if (response.status === 401) {
    location.href = '/entrar/?next=/app/';
    throw Error('Sua sessão expirou.');
  }
  if (!response.ok) {
    let data = {};
    try { data = await response.json(); } catch {}
    throw Error(data.error?.detail || `HTTP ${response.status}`);
  }
  return response.status === 204 ? null : response.json();
}

function notice(message, bad = false) {
  const node = $('#notice');
  node.textContent = message;
  node.className = `rounded-xl border px-4 py-3 text-sm ${bad ? 'border-rose-800 bg-rose-950 text-rose-300' : 'border-lime-700 bg-lime-950 text-lime-300'}`;
  setTimeout(() => node.classList.add('hidden'), 5000);
}

const fmt = number => new Intl.NumberFormat('pt-BR').format(number || 0);
const date = value => value ? new Date(value).toLocaleString('pt-BR') : '—';
const pct = (value, total) => `${Math.min(100, total ? 100 * value / total : 0)}%`;

async function load() {
  try {
    const [identity, usage, sessions, messages, webhooks, audit] = await Promise.all([
      api('/api/v1/auth/me'), api('/api/v1/usage'), api('/api/v1/sessions'),
      api('/api/v1/messages?limit=20'), api('/api/v1/webhooks/deliveries?limit=20'), api('/api/v1/audit?limit=20'),
    ]);
    company = identity.company;
    $('#company-name').textContent = company.name;
    $('#user-name').textContent = identity.user.name;
    $('#user-email').textContent = identity.user.email;
    $('#plan').textContent = usage.plan.name;
    $('#messages-usage').textContent = `${fmt(usage.message_count)} / ${fmt(usage.plan.messages_per_month)}`;
    $('#messages-bar').style.width = pct(usage.message_count, usage.plan.messages_per_month);
    $('#media-usage').textContent = `${(usage.media_bytes / 1048576).toFixed(1)} / ${(usage.plan.media_bytes_per_month / 1048576).toFixed(0)} MiB`;
    $('#media-bar').style.width = pct(usage.media_bytes, usage.plan.media_bytes_per_month);
    $('#sessions-count').textContent = `${sessions.data.length} / ${usage.plan.max_sessions}`;
    renderSessions(sessions.data);
    renderList('#messages', messages.data, item => `<div class="rounded-xl bg-ink-950 p-3"><span class="badge">${esc(item.status)}</span> <b>${esc(item.message_type)}</b> <span class="text-slate-500">para ${esc(item.to)}</span><div class="mt-1 text-xs text-slate-600">${date(item.created_at)}</div></div>`);
    renderList('#webhooks', webhooks.data, item => `<div class="flex items-center justify-between gap-3 rounded-xl bg-ink-950 p-3"><div class="min-w-0"><span class="badge">${esc(item.status)}</span> <b>${esc(item.event_type)}</b><div class="mt-1 truncate text-xs text-slate-600">${esc(item.endpoint)} · ${item.attempt_count} tentativa(s)</div></div>${['failed', 'delivered'].includes(item.status) ? `<button class="btn-secondary shrink-0" data-retry="${esc(item.event_id)}">Reenviar</button>` : ''}</div>`);
    renderList('#audit', audit.data, item => `<div class="rounded-xl bg-ink-950 p-3"><b>${esc(item.action)}</b> <span class="text-slate-400">${esc(item.resource)}</span> <span class="badge">${item.status_code}</span><div class="mt-1 text-xs text-slate-600">${date(item.created_at)}</div></div>`);
  } catch (error) { notice(error.message, true); }
}

function renderList(selector, items, render) {
  $(selector).innerHTML = items.length ? items.map(render).join('') : '<p class="py-6 text-center text-sm text-slate-600">Nenhum registro ainda.</p>';
}

function renderSessions(items) {
  $('#sessions').innerHTML = items.length ? items.map(item => `
    <tr class="border-b border-white/6">
      <td class="p-3 align-top">
        <b>${esc(item.name)}</b><div class="mt-1 text-xs text-slate-600">${esc(item.id)}</div>
        <label class="mt-3 block text-xs font-medium text-slate-500" for="webhook-${esc(item.id)}">Webhook</label>
        <input id="webhook-${esc(item.id)}" class="input mt-1 min-w-80 py-2" type="url" data-webhook-url value="${esc(item.webhook_url || '')}" placeholder="https://seu-sistema.com/webhook">
      </td>
      <td class="p-3 align-top"><span class="badge">${esc(item.state)}</span></td>
      <td class="p-3 align-top text-slate-400">${date(item.updated_at)}</td>
      <td class="p-3 align-top"><div class="flex flex-wrap gap-1">
        <button class="btn-primary" data-action="save-webhook" data-id="${esc(item.id)}">Salvar webhook</button>
        <button class="btn-secondary" data-action="connect" data-id="${esc(item.id)}">Conectar</button>
        <button class="btn-secondary" data-action="qr" data-id="${esc(item.id)}">QR</button>
        <button class="btn-secondary" data-action="disconnect" data-id="${esc(item.id)}">Desconectar</button>
      </div></td>
    </tr>`).join('') : '<tr><td colspan="4" class="p-8 text-center text-slate-600">Crie sua primeira sessão para começar.</td></tr>';
}

$('#refresh').addEventListener('click', load);
const logout = async () => {
  try { await api('/api/v1/auth/logout', {method: 'POST'}); }
  finally { location.href = '/entrar/'; }
};
$('#logout').addEventListener('click', logout);
$('#mobile-logout').addEventListener('click', logout);

sessionForm.addEventListener('submit', async event => {
  event.preventDefault();
  try {
    const form = new FormData(event.target);
    await api('/api/v1/sessions', {method: 'POST', body: JSON.stringify({
      name: form.get('name'), webhook_url: String(form.get('webhook_url') || '').trim(),
    })});
    event.target.reset();
    notice('Sessão criada com sucesso.');
    load();
  } catch (error) { notice(error.message, true); }
});

$('#sessions').addEventListener('click', async event => {
  const button = event.target.closest('button');
  if (!button) return;
  try {
    if (button.dataset.action === 'save-webhook') {
      const input = button.closest('tr').querySelector('[data-webhook-url]');
      await api(`/api/v1/sessions/${button.dataset.id}`, {method: 'PATCH', body: JSON.stringify({webhook_url: input.value.trim()})});
      notice(input.value.trim() ? 'Webhook salvo.' : 'Webhook desativado.');
      load();
    } else if (button.dataset.action === 'qr') {
      const qr = await api(`/api/v1/sessions/${button.dataset.id}/qr`);
      $('#qr-image').src = `data:image/png;base64,${qr.png_base64}`;
      $('#qr-dialog').showModal();
    } else {
      await api(`/api/v1/sessions/${button.dataset.id}/${button.dataset.action}`, {method: 'POST'});
      notice('Ação executada.');
      load();
    }
  } catch (error) { notice(error.message, true); }
});

$('#qr-close').addEventListener('click', () => $('#qr-dialog').close());
$('#webhooks').addEventListener('click', async event => {
  const button = event.target.closest('[data-retry]');
  if (!button) return;
  try {
    await api(`/api/v1/webhooks/deliveries/${button.dataset.retry}/retry`, {method: 'POST'});
    notice('Webhook reenfileirado.');
    load();
  } catch (error) { notice(error.message, true); }
});

$('#token-form').addEventListener('submit', async event => {
  event.preventDefault();
  try {
    const form = new FormData(event.target);
    const result = await api(`/api/v1/companies/${company.id}/tokens`, {method: 'POST', body: JSON.stringify({
      name: form.get('name'), scopes: String(form.get('scopes')).split(',').map(scope => scope.trim()), rate_limit_per_minute: Number(form.get('rate')),
    })});
    $('#new-token').textContent = result.token;
    $('#new-token').classList.remove('hidden');
    notice('Token criado. Copie-o agora.');
  } catch (error) { notice(error.message, true); }
});

load();
