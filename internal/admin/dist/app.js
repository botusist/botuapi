const $ = selector => document.querySelector(selector);
const GIB = 1073741824;
let plans = [];

const esc = value => String(value ?? '').replace(/[&<>"']/g, char => ({'&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'})[char]);
const date = value => new Date(value).toLocaleDateString('pt-BR');
const fmt = value => new Intl.NumberFormat('pt-BR').format(value);

async function api(path, options = {}) {
  const token = sessionStorage.getItem('botuapi_admin_token');
  const headers = {...(options.headers || {}), Authorization: `Bearer ${token}`};
  if (options.body && !headers['Content-Type']) headers['Content-Type'] = 'application/json';
  const response = await fetch(path, {...options, headers});
  if (response.status === 401 || response.status === 403) {
    sessionStorage.removeItem('botuapi_admin_token');
    showLogin();
    throw Error('Token administrativo inválido.');
  }
  if (!response.ok) {
    let data = {};
    try { data = await response.json(); } catch {}
    throw Error(data.error?.detail || `HTTP ${response.status}`);
  }
  return response.status === 204 ? null : response.json();
}

function showLogin() { $('#login').classList.remove('hidden'); }
function notice(message, bad = false) {
  const node = $('#notice');
  node.textContent = message;
  node.className = `rounded-xl border px-4 py-3 text-sm ${bad ? 'border-rose-800 bg-rose-950 text-rose-300' : 'border-lime-700 bg-lime-950 text-lime-300'}`;
  setTimeout(() => node.classList.add('hidden'), 5000);
}

function installPlanForm() {
  const section = $('#planos');
  const heading = section.firstElementChild;
  heading.querySelector('p').textContent = 'Crie e ajuste os limites aplicados atomicamente durante a operação.';
  heading.insertAdjacentHTML('afterend', `
    <form id="plan-form" class="card mb-5 grid gap-3 md:grid-cols-2 xl:grid-cols-6">
      <label class="text-sm font-semibold text-slate-300">ID<input class="input mt-2" name="id" required minlength="2" maxlength="40" pattern="[a-z][a-z0-9_-]{1,39}" placeholder="growth"></label>
      <label class="text-sm font-semibold text-slate-300">Nome<input class="input mt-2" name="name" required maxlength="120" placeholder="Growth"></label>
      <label class="text-sm font-semibold text-slate-300">Sessões<input class="input mt-2" name="max_sessions" type="number" required min="1" value="1"></label>
      <label class="text-sm font-semibold text-slate-300">Mensagens/mês<input class="input mt-2" name="messages_per_month" type="number" required min="1" value="1000"></label>
      <label class="text-sm font-semibold text-slate-300">Mídia (GiB)<input class="input mt-2" name="media_gib" type="number" required min="0.01" step="0.01" value="1"></label>
      <button class="btn-primary self-end" type="submit">Criar plano</button>
    </form>`);
  $('#plans').className = 'grid gap-4 lg:grid-cols-2 xl:grid-cols-3';
}

function planPayload(form) {
  const data = new FormData(form);
  return {
    name: String(data.get('name')).trim(),
    max_sessions: Number(data.get('max_sessions')),
    messages_per_month: Number(data.get('messages_per_month')),
    media_bytes_per_month: Math.round(Number(data.get('media_gib')) * GIB)
  };
}

function renderPlans() {
  $('#plans').innerHTML = plans.map(plan => `
    <form class="card space-y-4" data-plan-form="${esc(plan.id)}">
      <div class="flex items-start justify-between gap-3"><div><h3 class="text-xl font-bold">${esc(plan.name)}</h3><code class="text-xs text-slate-500">${esc(plan.id)}</code></div><span class="badge">Editar</span></div>
      <label class="block text-sm text-slate-400">Nome<input class="input mt-2" name="name" required maxlength="120" value="${esc(plan.name)}"></label>
      <div class="grid grid-cols-2 gap-3"><label class="text-sm text-slate-400">Sessões<input class="input mt-2" name="max_sessions" type="number" required min="1" value="${plan.max_sessions}"></label><label class="text-sm text-slate-400">Mensagens/mês<input class="input mt-2" name="messages_per_month" type="number" required min="1" value="${plan.messages_per_month}"></label></div>
      <label class="block text-sm text-slate-400">Mídia (GiB)<input class="input mt-2" name="media_gib" type="number" required min="0.01" step="0.01" value="${plan.media_bytes_per_month / GIB}"></label>
      <div class="flex gap-2"><button class="btn-primary flex-1" type="submit">Salvar</button><button class="btn-secondary text-rose-300" type="button" data-delete-plan="${esc(plan.id)}">Excluir</button></div>
    </form>`).join('');
}

async function load() {
  try {
    const [companiesResult, plansResult] = await Promise.all([api('/api/v1/companies'), api('/api/v1/plans')]);
    const companies = companiesResult.data;
    plans = plansResult.data;
    $('#total-companies').textContent = companies.length;
    $('#active-companies').textContent = companies.filter(item => item.status === 'active').length;
    $('#suspended-companies').textContent = companies.filter(item => item.status === 'suspended').length;
    $('#plans-count').textContent = plans.length;
    $('#companies').innerHTML = companies.map(company => `<tr class="border-b border-white/6"><td class="p-3"><input class="input py-2" data-company-name="${esc(company.id)}" maxlength="160" value="${esc(company.name)}"><div class="mt-1 text-xs text-slate-600">${esc(company.id)}</div></td><td class="p-3"><span class="badge">${esc(company.status)}</span></td><td class="p-3 text-slate-400">${date(company.created_at)}</td><td class="p-3"><select class="input py-2" data-plan="${esc(company.id)}">${plans.map(plan => `<option value="${esc(plan.id)}" ${plan.id === company.plan_id ? 'selected' : ''}>${esc(plan.name)}</option>`).join('')}</select></td><td class="p-3"><div class="flex flex-wrap gap-2"><button class="btn-primary" data-edit-company="${esc(company.id)}">Salvar</button><button class="btn-secondary" data-status="${company.status === 'active' ? 'suspended' : 'active'}" data-id="${esc(company.id)}" ${company.id === 'cmp_default' ? 'disabled' : ''}>${company.status === 'active' ? 'Suspender' : 'Reativar'}</button><button class="btn-secondary text-rose-300" data-delete-company="${esc(company.id)}" ${company.id === 'cmp_default' ? 'disabled' : ''}>Excluir</button></div></td></tr>`).join('');
    renderPlans();
  } catch (err) { notice(err.message, true); }
}

installPlanForm();
$('#login-form').addEventListener('submit', async event => {
  event.preventDefault();
  sessionStorage.setItem('botuapi_admin_token', $('#token').value.trim());
  try { await api('/api/v1/companies'); $('#login').classList.add('hidden'); $('#login-error').textContent = ''; load(); }
  catch (err) { $('#login-error').textContent = err.message; }
});
const logout = () => { sessionStorage.removeItem('botuapi_admin_token'); location.reload(); };
$('#logout').addEventListener('click', logout);
$('#mobile-logout').addEventListener('click', logout);
$('#refresh').addEventListener('click', load);
$('#company-form').addEventListener('submit', async event => {
  event.preventDefault();
  try { await api('/api/v1/companies', {method: 'POST', body: JSON.stringify({name: new FormData(event.target).get('name')})}); event.target.reset(); notice('Empresa adicionada.'); load(); }
  catch (err) { notice(err.message, true); }
});
$('#companies').addEventListener('click', async event => {
  const editButton = event.target.closest('[data-edit-company]');
  if (editButton) {
    const input = document.querySelector(`[data-company-name="${CSS.escape(editButton.dataset.editCompany)}"]`);
    try { await api(`/api/v1/companies/${editButton.dataset.editCompany}`, {method: 'PATCH', body: JSON.stringify({name: input.value})}); notice('Empresa atualizada.'); load(); }
    catch (err) { notice(err.message, true); }
    return;
  }
  const deleteButton = event.target.closest('[data-delete-company]');
  if (deleteButton) {
    if (!confirm('Excluir esta empresa e todos os usuários, tokens, sessões, mensagens e históricos vinculados? Esta ação não pode ser desfeita.')) return;
    try { await api(`/api/v1/companies/${deleteButton.dataset.deleteCompany}?confirm=true`, {method: 'DELETE'}); notice('Empresa excluída.'); load(); }
    catch (err) { notice(err.message, true); }
    return;
  }
  const button = event.target.closest('[data-status]');
  if (!button) return;
  try { await api(`/api/v1/companies/${button.dataset.id}`, {method: 'PATCH', body: JSON.stringify({status: button.dataset.status})}); notice('Status atualizado.'); load(); }
  catch (err) { notice(err.message, true); }
});
$('#companies').addEventListener('change', async event => {
  const select = event.target.closest('[data-plan]');
  if (!select) return;
  try { await api(`/api/v1/companies/${select.dataset.plan}/subscription`, {method: 'PUT', body: JSON.stringify({plan_id: select.value})}); notice('Plano atualizado.'); }
  catch (err) { notice(err.message, true); load(); }
});
$('#plan-form').addEventListener('submit', async event => {
  event.preventDefault();
  const data = new FormData(event.target);
  try { await api('/api/v1/plans', {method: 'POST', body: JSON.stringify({id: String(data.get('id')).trim(), ...planPayload(event.target)})}); event.target.reset(); notice('Plano criado.'); load(); }
  catch (err) { notice(err.message, true); }
});
$('#plans').addEventListener('submit', async event => {
  const form = event.target.closest('[data-plan-form]');
  if (!form) return;
  event.preventDefault();
  try { await api(`/api/v1/plans/${form.dataset.planForm}`, {method: 'PUT', body: JSON.stringify(planPayload(form))}); notice('Plano atualizado.'); load(); }
  catch (err) { notice(err.message, true); }
});
$('#plans').addEventListener('click', async event => {
  const button = event.target.closest('[data-delete-plan]');
  if (!button || !confirm(`Excluir o plano ${button.dataset.deletePlan}?`)) return;
  try { await api(`/api/v1/plans/${button.dataset.deletePlan}`, {method: 'DELETE'}); notice('Plano excluído.'); load(); }
  catch (err) { notice(err.message, true); }
});

if (sessionStorage.getItem('botuapi_admin_token')) { $('#login').classList.add('hidden'); load(); } else showLogin();
