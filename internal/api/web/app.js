'use strict';

// ---------- утилиты ----------
const $ = (id) => document.getElementById(id);
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const splitLines = (s) => String(s || '').split(/\r?\n/).map(x => x.trim()).filter(Boolean);
const linesToText = (a) => (a || []).join('\n');

async function api(path, opts = {}) {
  const init = { method: opts.method || 'GET', headers: {} };
  if (opts.body !== undefined) {
    init.headers['Content-Type'] = 'application/json';
    init.body = JSON.stringify(opts.body);
  }
  const res = await fetch(path, init);
  let data = null;
  try { data = await res.json(); } catch (_) { data = { error: 'некорректный ответ сервера' }; }
  if (!res.ok) {
    throw new Error((data && data.error) || ('HTTP ' + res.status));
  }
  return data;
}

function toast(msg, type = '') {
  const box = $('toasts');
  const el = document.createElement('div');
  el.className = 'toast ' + type;
  el.textContent = msg;
  box.appendChild(el);
  setTimeout(() => el.remove(), 6500);
}

async function guard(fn) {
  try { return await fn(); } catch (e) { toast(e.message || String(e), 'err'); throw e; }
}

// ---------- состояние ----------
let state = {
  config: null, catalog: null, sets: null, strategies: null, status: null,
  editingSetId: null, editingStratId: null, editingCatalogId: null,
};

// ---------- вкладки ----------
function activateTab(tab, updateHash) {
  const btn = document.querySelector('#tabs button[data-tab="' + tab + '"]');
  if (!btn || !$('tab-' + tab)) return;
  document.querySelectorAll('#tabs button').forEach(x => x.classList.remove('active'));
  document.querySelectorAll('.tab').forEach(x => x.classList.remove('active'));
  btn.classList.add('active');
  $('tab-' + tab).classList.add('active');
  if (updateHash !== false) { try { history.replaceState(null, '', '#' + tab); } catch (_) { /* ok */ } }
  onTab(tab);
}

document.querySelectorAll('#tabs button').forEach((b) => {
  b.addEventListener('click', () => activateTab(b.dataset.tab));
});

function onTab(tab) {
  if (tab === 'logs') loadLogs();
  if (tab === 'autopick') loadAutoPickHistory();
  if (tab === 'settings') loadBackups();
  if (tab === 'dashboard') loadStatus();
}

// ---------- статус ----------
async function loadStatus() {
  try {
    const st = await api('/api/status');
    state.status = st;
    renderStatus(st);
  } catch (e) { /* тихо */ }
  try {
    const cfg = await api('/api/config');
    state.config = cfg;
    if (!$('settings-form').innerHTML) renderSettings(cfg);
    if (!$('auth-user').value) {
      $('auth-user').value = cfg.auth.username || '';
      $('auth-enabled').checked = !!cfg.auth.enabled;
    }
  } catch (e) { /* тихо */ }
}

function renderStatus(st) {
  const badge = $('status-badge');
  if (st.rework_running) {
    badge.className = 'badge green';
    badge.textContent = 'rework работает';
  } else if (st.original_running) {
    badge.className = 'badge amber';
    badge.textContent = 'работает оригинал';
  } else {
    badge.className = 'badge gray';
    badge.textContent = 'сервис остановлен';
  }
  $('status-extra').textContent = 'queue ' + st.queue_num + ' · автозапуск ' + (st.service_enabled ? 'вкл' : 'выкл');

  const kv = [];
  kv.push(['Активный профиль', st.active_profile]);
  kv.push(['rework PID', st.rework_pid || '—']);
  kv.push(['оригинал PID', st.original_pid || '—']);
  kv.push(['очередь NFQUEUE', st.queue_num]);
  kv.push(['бинарник', st.binary_path]);
  if (st.last_apply) kv.push(['последнее применение', st.last_apply]);
  if (st.last_watchdog) kv.push(['watchdog', st.last_watchdog]);
  if (st.last_auto_pick) kv.push(['автоподбор', st.last_auto_pick]);
  if (st.last_error) kv.push(['ошибка', st.last_error]);

  let html = '<dl class="kv">';
  for (const [k, v] of kv) {
    html += '<dt>' + esc(k) + '</dt><dd>' + (k === 'ошибка' ? '<span class="badge red">' + esc(v) + '</span>' : esc(v)) + '</dd>';
  }
  html += '</dl>';
  $('status-box').innerHTML = html;
  document.querySelectorAll('#tab-dashboard button').forEach((b) => {
    const txt = b.textContent;
    if (txt === 'Старт') b.disabled = !!st.rework_running;
    if (txt === 'Стоп') b.disabled = !st.rework_running;
    if (txt === 'Перезапустить' || txt === 'Применить и перезапустить') b.disabled = !st.rework_running;
    if (txt === 'Переключить на оригинал (S51)') b.disabled = !st.rework_running;
    if (txt === 'Захватить (rework)') b.disabled = !!st.rework_running;
  });
}

// ---------- применение / действия ----------
async function applyConfig(dry) {
  try {
    const res = await api('/api/apply', { method: 'POST', body: { dry_run: !!dry } });
    renderBuild(res.build, res.message);
    toast(dry ? 'Проверка пройдена (dry-run)' : (res.message || 'Применено'), 'ok');
    if (!dry) { await loadStatus(); await refreshBuild(); }
  } catch (e) {
    $('apply-result').innerHTML = '<div class="notice err">' + esc(e.message) + '</div>';
    toast('Ошибка применения: ' + e.message, 'err');
  }
}

async function refreshBuild() {
  try {
    const res = await api('/api/build', { method: 'POST' });
    renderBuild(res);
  } catch (e) { /* покажем при явном нажатии */ }
}

function renderBuild(res, message) {
  if (!res) return;
  if (message) $('apply-result').innerHTML = '<div class="notice ok">' + esc(message) + '</div>';
  $('build-cmd').textContent = res.command || '';
  const warn = (res.warnings || []).map(w => '<div class="notice">' + esc(w) + '</div>').join('');
  $('build-warnings').innerHTML = warn;
  const profiles = res.profiles || [];
  if (!profiles.length) {
    $('profiles').innerHTML = '<div class="notice">Активных профилей нет.</div>';
    return;
  }
  let html = '<table><thead><tr><th>Карточка</th><th>Протокол</th><th>Стратегия</th><th>Режим</th><th>Порты</th><th>L7</th><th>Домены</th><th>Подсети</th><th>Исключ.</th></tr></thead><tbody>';
  for (const p of profiles) {
    html += '<tr>' +
      '<td>' + esc(p.set_name) + ' <span class="muted">(' + esc(p.set_id) + ')</span></td>' +
      '<td><span class="badge blue">' + esc(p.protocol) + '</span></td>' +
      '<td>' + esc(p.strategy_name) + '</td>' +
      '<td>' + (p.mode === 'all' ? '<span class="badge amber">весь класс</span>' : 'список целей') + '</td>' +
      '<td><code>' + esc(p.ports) + '</code></td>' +
      '<td><code>' + esc(p.l7) + '</code></td>' +
      '<td>' + p.domains + '</td><td>' + p.subnets + '</td><td>' + p.excludes + '</td>' +
      '</tr>';
  }
  html += '</tbody></table>';
  $('profiles').innerHTML = html;
}

async function doAction(action) {
  try {
    await api('/api/' + action, { method: 'POST' });
    toast('Готово: ' + action, 'ok');
    await loadStatus();
  } catch (e) { toast('Ошибка: ' + e.message, 'err'); }
}

async function switchTo(target) {
  const msg = target === 'original'
    ? 'Переключить на оригинальный S51nfqws2? rework будет остановлен, автозапуск rework выключен.'
    : 'Захватить управление rework? Оригинал будет остановлен, rework запущен.';
  if (!confirm(msg)) return;
  try {
    await api('/api/switch', { method: 'POST', body: { target } });
    toast('Переключено: ' + target, 'ok');
    await loadStatus();
  } catch (e) { toast('Ошибка переключения: ' + e.message, 'err'); }
}

// ---------- каталог (витрина) ----------
const CAT_GROUPS = {
  all: 'Все', social: 'Соцсети', media: 'Медиа', ai: 'AI',
  developer: 'Разработка', cloud: 'Облако', gaming: 'Игры', other: 'Другое',
};
const CAT_ALIAS = { video: 'media', messenger: 'social' };
const CAT_HUES = { social: 212, media: 358, ai: 262, developer: 148, cloud: 32, gaming: 328, other: 215 };

let catalogFilter = 'all';
let catalogSearch = '';
let catalogSelected = null;
let setCatalogIds = [];

function plural(n, one, few, many) {
  const n10 = n % 10, n100 = n % 100;
  if (n10 === 1 && n100 !== 11) return one;
  if (n10 >= 2 && n10 <= 4 && (n100 < 10 || n100 >= 20)) return few;
  return many;
}

function catGroup(it) {
  const raw = String((it && it.group) || '').toLowerCase();
  const g = CAT_ALIAS[raw] || raw;
  return Object.prototype.hasOwnProperty.call(CAT_GROUPS, g) && g !== 'all' ? g : 'other';
}

function catColor(it) {
  let h = 0;
  for (const ch of String(it.id || '')) h = (h * 31 + ch.codePointAt(0)) % 10;
  return 'hsl(' + (CAT_HUES[catGroup(it)] ?? CAT_HUES.other) + ', 58%, ' + (42 + h) + '%)';
}

function catInitials(name) {
  const parts = String(name || '?').replace(/[^\p{L}\p{N}]+/gu, ' ').trim().split(/\s+/).filter(Boolean);
  if (parts.length >= 2) return (parts[0][0] + parts[1][0]).toUpperCase();
  return (parts[0] || '?').slice(0, 2).toUpperCase();
}

function catalogUsedIds() {
  const used = new Set();
  for (const s of (state.sets && state.sets.sets) || []) {
    for (const id of s.catalog_ids || []) used.add(id);
  }
  return used;
}

function selectedCatalogItem() {
  return ((state.catalog && state.catalog.items) || []).find(x => x.id === catalogSelected) || null;
}

function renderCatalogFilters() {
  const items = (state.catalog && state.catalog.items) || [];
  const counts = { all: items.length };
  for (const it of items) { const g = catGroup(it); counts[g] = (counts[g] || 0) + 1; }
  const box = $('catalog-filters');
  if (!box) return;
  let html = '';
  for (const [g, label] of Object.entries(CAT_GROUPS)) {
    const n = counts[g] || 0;
    if (g !== 'all' && n === 0) continue;
    html += '<button type="button" class="chip' + (catalogFilter === g ? ' active' : '') + '" data-group="' + esc(g) + '">' + esc(label) + ' ' + n + '</button>';
  }
  box.innerHTML = html;
  box.querySelectorAll('.chip').forEach((btn) => btn.addEventListener('click', () => {
    catalogFilter = btn.dataset.group;
    renderCatalogFilters();
    renderCatalogGrid();
  }));
}

function renderCatalogGrid() {
  const items = (state.catalog && state.catalog.items) || [];
  const grid = $('catalog-grid');
  const empty = $('catalog-empty');
  if (!grid) return;
  const used = catalogUsedIds();
  const q = catalogSearch.trim().toLowerCase();
  const shown = items.filter((it) => {
    if (catalogFilter !== 'all' && catGroup(it) !== catalogFilter) return false;
    if (!q) return true;
    const hay = [it.id, it.name, it.group, it.description || '', ...(it.domains || []), ...(it.subnets || [])].join(' ').toLowerCase();
    return hay.includes(q);
  });
  if (!shown.length) {
    grid.innerHTML = '';
    if (empty) empty.style.display = '';
    updateCatalogAction();
    return;
  }
  if (empty) empty.style.display = 'none';
  let html = '';
  for (const it of shown) {
    const n = (it.domains || []).length + (it.subnets || []).length;
    const sel = catalogSelected === it.id;
    const tip = (it.description ? it.description + '\n' : '') + ((it.domains || []).join(', ') + ((it.subnets || []).length ? ', ' + (it.subnets || []).join(', ') : ''));
    html += '<div class="cattile' + (sel ? ' selected' : '') + '" data-id="' + esc(it.id) + '" title="' + esc(tip) + '">' +
      '<span class="cat-ico" style="background:' + catColor(it) + '">' + esc(catInitials(it.name)) + '</span>' +
      '<span class="cat-name">' + esc(it.name) + '</span>' +
      '<span class="cat-sub">' + n + ' ' + plural(n, 'цель', 'цели', 'целей') + '</span>' +
      (used.has(it.id) ? '<span class="cat-used" title="уже используется в карточке"></span>' : '') +
      '<span class="cat-ops">' +
        '<button type="button" class="small" data-op="edit" data-id="' + esc(it.id) + '" title="Изменить">✎</button>' +
        '<button type="button" class="small danger" data-op="del" data-id="' + esc(it.id) + '" title="Удалить">✕</button>' +
      '</span>' +
      '</div>';
  }
  grid.innerHTML = html;
  updateCatalogAction();
}

function updateCatalogAction() {
  const it = selectedCatalogItem();
  const btn = $('cat-create-btn');
  const label = $('cat-selected');
  if (!btn || !label) return;
  if (!it) {
    label.textContent = 'сервис не выбран';
    btn.disabled = true;
    return;
  }
  const n = (it.domains || []).length + (it.subnets || []).length;
  label.textContent = it.name + ' · ' + n + ' ' + plural(n, 'цель', 'цели', 'целей');
  btn.disabled = false;
}

function initCatalogUI() {
  const search = $('cat-search');
  if (search) search.addEventListener('input', () => { catalogSearch = search.value; renderCatalogGrid(); });
  const grid = $('catalog-grid');
  if (!grid) return;
  grid.addEventListener('click', (e) => {
    const op = e.target.closest('[data-op]');
    if (op) {
      e.stopPropagation();
      if (op.dataset.op === 'edit') editCatalog(op.dataset.id);
      else deleteCatalog(op.dataset.id);
      return;
    }
    const tile = e.target.closest('.cattile');
    if (!tile) return;
    catalogSelected = (catalogSelected === tile.dataset.id) ? null : tile.dataset.id;
    renderCatalogGrid();
  });
}

async function loadCatalog() {
  const cat = await api('/api/catalog');
  state.catalog = cat;
  const items = cat.items || [];
  if (catalogSelected && !items.some(x => x.id === catalogSelected)) catalogSelected = null;
  renderCatalogFilters();
  renderCatalogGrid();
  renderSetCatalogSources();
}

function catalogFieldsReset() {
  state.editingCatalogId = null;
  $('catalog-form-title').textContent = 'Добавить в каталог';
  ['cat-name', 'cat-id', 'cat-domains', 'cat-subnets', 'cat-desc'].forEach(id => $(id).value = '');
  $('cat-group').value = 'social';
  $('cat-id').disabled = false;
}

function openCatalogForm() {
  catalogFieldsReset();
  $('catalog-form-card').style.display = '';
  $('catalog-form-card').scrollIntoView({ behavior: 'smooth', block: 'start' });
}

function editCatalog(id) {
  const it = ((state.catalog && state.catalog.items) || []).find(x => x.id === id);
  if (!it) return;
  state.editingCatalogId = id;
  $('catalog-form-card').style.display = '';
  $('catalog-form-title').textContent = 'Изменить: ' + it.name;
  $('cat-name').value = it.name || '';
  $('cat-id').value = it.id || '';
  $('cat-id').disabled = true;
  $('cat-group').value = catGroup(it);
  $('cat-domains').value = linesToText(it.domains);
  $('cat-subnets').value = linesToText(it.subnets);
  $('cat-desc').value = it.description || '';
  $('catalog-form-card').scrollIntoView({ behavior: 'smooth', block: 'start' });
}

function resetCatalogForm() {
  catalogFieldsReset();
  $('catalog-form-card').style.display = 'none';
}

async function saveCatalog() {
  const body = {
    id: $('cat-id').value.trim(),
    name: $('cat-name').value.trim(),
    group: $('cat-group').value,
    domains: splitLines($('cat-domains').value),
    subnets: splitLines($('cat-subnets').value),
    description: $('cat-desc').value.trim(),
  };
  try {
    if (state.editingCatalogId) {
      await api('/api/catalog/' + encodeURIComponent(state.editingCatalogId), { method: 'PUT', body });
      toast('Элемент каталога обновлён', 'ok');
    } else {
      await api('/api/catalog', { method: 'POST', body });
      toast('Элемент каталога добавлен', 'ok');
      catalogSelected = body.id || null;
    }
    resetCatalogForm();
    await loadCatalog();
    await loadSets();
    await refreshBuild();
  } catch (e) { toast('Ошибка: ' + e.message, 'err'); }
}

async function deleteCatalog(id) {
  if (!confirm('Удалить элемент каталога ' + id + '?')) return;
  try {
    await api('/api/catalog/' + encodeURIComponent(id), { method: 'DELETE' });
    toast('Удалено', 'ok');
    if (catalogSelected === id) catalogSelected = null;
    await loadCatalog();
    await loadSets();
  } catch (e) { toast('Ошибка: ' + e.message, 'err'); }
}

async function createCardFromCatalog() {
  const it = selectedCatalogItem();
  if (!it) return;
  const stratId = $('cat-strategy').value;
  const strat = ((state.strategies && state.strategies.strategies) || []).find(s => s.id === stratId);
  if (!strat) { toast('Выберите стратегию', 'err'); return; }
  const proto = strat.type;
  const usedIds = new Set(((state.sets && state.sets.sets) || []).map(s => s.id));
  let id = it.id;
  if (usedIds.has(id)) id = it.id + '-' + proto;
  let k = 2;
  while (usedIds.has(id)) { id = it.id + '-' + proto + '-' + k; k++; }
  const body = {
    id,
    name: it.name + ' (' + proto.toUpperCase() + ')',
    enabled: true,
    catalog_ids: [it.id],
    domains: [],
    subnets: [],
    excludes: [],
    protocols: [proto],
    strategy_id: stratId,
    notes: 'Из каталога',
  };
  try {
    await api('/api/sets', { method: 'POST', body });
    toast('Карточка «' + body.name + '» создана. Нажмите «Применить», чтобы включить.', 'ok');
    await loadSets();
    await refreshBuild();
    renderCatalogGrid();
  } catch (e) { toast('Ошибка: ' + e.message, 'err'); }
}

// ---------- карточки ----------
async function loadSets() {
  const [sets, strat] = await Promise.all([api('/api/sets'), api('/api/strategies')]);
  state.sets = sets;
  state.strategies = strat;
  const stratById = {};
  for (const s of strat.strategies || []) stratById[s.id] = s;

  const setsList = sets.sets || [];
  if (!setsList.length) {
    $('sets-list').innerHTML = '<div class="muted">Карточек нет.</div>';
  } else {
    let html = '';
    for (const s of setsList) {
      const st = stratById[s.strategy_id];
      const statusBadge = s.enabled ? '<span class="badge green">вкл</span>' : '<span class="badge gray">выкл</span>';
      html += '<div class="item">' +
        '<div class="item-head"><div><div class="item-title">' + statusBadge + ' ' + esc(s.name) + ' <span class="muted">' + esc(s.id) + '</span></div>' +
        '<div class="item-meta">протоколы: ' + esc((s.protocols || []).join(', ') || (st ? st.type : '—')) +
        ' · стратегия: ' + esc(st ? st.name : (s.strategy_override ? 'override' : s.strategy_id)) + '</div></div>' +
        '<div class="actions"><button class="small" onclick="editSet(\'' + esc(s.id) + '\')">Изменить</button>' +
        '<button class="small" onclick="toggleSet(\'' + esc(s.id) + '\')">' + (s.enabled ? 'Выключить' : 'Включить') + '</button>' +
        '<button class="small danger" onclick="deleteSet(\'' + esc(s.id) + '\')">Удалить</button></div></div>' +
        '<div class="item-meta">каталог: ' + esc((s.catalog_ids || []).join(', ') || '—') + '</div>' +
        '<div class="item-meta">свои домены: ' + esc((s.domains || []).join(', ') || '—') + '</div>' +
        '<div class="item-meta">подсети: ' + esc((s.subnets || []).join(', ') || '—') + '</div>' +
        '<div class="item-meta">исключения: ' + esc((s.excludes || []).join(', ') || '—') + '</div>' +
        (s.notes ? '<div class="item-meta">' + esc(s.notes) + '</div>' : '') +
        '</div>';
    }
    $('sets-list').innerHTML = html;
  }

  // select стратегий
  const sel = $('set-strategy');
  sel.innerHTML = '';
  for (const s of strat.strategies || []) {
    const o = document.createElement('option');
    o.value = s.id;
    o.textContent = s.name + ' [' + s.type + ']';
    sel.appendChild(o);
  }
  // источники из каталога в форме карточки
  renderSetCatalogSources();
  // стратегия для создания карточки из каталога
  const catSel = $('cat-strategy');
  if (catSel) {
    const prev = catSel.value;
    catSel.innerHTML = '';
    for (const s of strat.strategies || []) {
      const o = document.createElement('option');
      o.value = s.id; o.textContent = s.name + ' [' + s.type + ']';
      catSel.appendChild(o);
    }
    const list = strat.strategies || [];
    if (prev && list.some(s => s.id === prev)) catSel.value = prev;
    else {
      const best = list.find(s => s.id === 'tcp-fake-multisplit-seqovl') || list.find(s => s.type === 'tcp');
      if (best) catSel.value = best.id;
    }
  }
  // select карточек для автоподбора
  const apSel = $('ap-set');
  if (apSel) {
    const excluded = new Set(((state.config && state.config.auto_pick && state.config.auto_pick.exclude_sets) || []));
    apSel.innerHTML = '';
    for (const s of setsList) {
      const o = document.createElement('option');
      o.value = s.id;
      o.textContent = s.name + ' (' + s.id + ')' + (excluded.has(s.id) ? ' — подбор запрещён' : '');
      o.disabled = excluded.has(s.id);
      apSel.appendChild(o);
    }
    const firstOk = Array.from(apSel.options).find(o => !o.disabled);
    if (firstOk) apSel.value = firstOk.value;
  }
  renderCatalogGrid();
}

function renderSetCatalogSources() {
  const items = (state.catalog && state.catalog.items) || [];
  const byId = {};
  items.forEach(it => { byId[it.id] = it; });
  const chips = $('set-catalog-chips');
  const sel = $('set-catalog-add');
  if (!chips || !sel) return;
  if (!setCatalogIds.length) {
    chips.innerHTML = '<span class="muted">не выбрано</span>';
  } else {
    chips.innerHTML = setCatalogIds.map((id) => {
      const it = byId[id];
      return '<span class="chip static">' + esc(it ? it.name : id) +
        ' <button type="button" class="chip-x" onclick="removeSetCatalogSource(\'' + esc(id) + '\')" title="Убрать">×</button></span>';
    }).join('');
  }
  const avail = items.filter(it => !setCatalogIds.includes(it.id));
  sel.innerHTML = '<option value="">— выбрать из каталога —</option>' +
    avail.map(it => '<option value="' + esc(it.id) + '">' + esc(it.name) + '</option>').join('');
}

function addSetCatalogSource() {
  const sel = $('set-catalog-add');
  const v = sel ? sel.value : '';
  if (!v || setCatalogIds.includes(v)) return;
  setCatalogIds.push(v);
  renderSetCatalogSources();
}

function removeSetCatalogSource(id) {
  setCatalogIds = setCatalogIds.filter(x => x !== id);
  renderSetCatalogSources();
}

function editSet(id) {
  const s = (state.sets.sets || []).find(x => x.id === id);
  if (!s) return;
  state.editingSetId = id;
  $('set-form-title').textContent = 'Изменить: ' + s.name;
  $('set-name').value = s.name || '';
  $('set-id').value = s.id || '';
  $('set-id').disabled = true;
  $('set-enabled').checked = !!s.enabled;
  $('set-notes').value = s.notes || '';
  $('set-tcp-ports').value = s.tcp_ports || '';
  $('set-udp-ports').value = s.udp_ports || '';
  $('set-strategy').value = s.strategy_id || '';
  $('set-domains').value = linesToText(s.domains);
  $('set-subnets').value = linesToText(s.subnets);
  $('set-excludes').value = linesToText(s.excludes);
  const protos = s.protocols || [];
  $('set-proto-tcp').checked = protos.includes('tcp');
  $('set-proto-quic').checked = protos.includes('quic');
  $('set-proto-udp').checked = protos.includes('udp');
  setCatalogIds = (s.catalog_ids || []).slice();
  renderSetCatalogSources();
  window.scrollTo({ top: 0, behavior: 'smooth' });
}

function resetSetForm() {
  state.editingSetId = null;
  $('set-form-title').textContent = 'Новая карточка';
  ['set-name', 'set-id', 'set-notes', 'set-tcp-ports', 'set-udp-ports', 'set-domains', 'set-subnets', 'set-excludes'].forEach(id => $(id).value = '');
  $('set-id').disabled = false;
  $('set-enabled').checked = true;
  ['set-proto-tcp', 'set-proto-quic', 'set-proto-udp'].forEach(id => $(id).checked = false);
  setCatalogIds = [];
  renderSetCatalogSources();
  if ($('set-strategy').options.length) $('set-strategy').selectedIndex = 0;
}

async function saveSet() {
  const protos = [];
  if ($('set-proto-tcp').checked) protos.push('tcp');
  if ($('set-proto-quic').checked) protos.push('quic');
  if ($('set-proto-udp').checked) protos.push('udp');
  const catalogIds = setCatalogIds.slice();
  const body = {
    id: $('set-id').value.trim(),
    name: $('set-name').value.trim(),
    enabled: $('set-enabled').checked,
    catalog_ids: catalogIds,
    domains: splitLines($('set-domains').value),
    subnets: splitLines($('set-subnets').value),
    excludes: splitLines($('set-excludes').value),
    protocols: protos,
    tcp_ports: $('set-tcp-ports').value.trim(),
    udp_ports: $('set-udp-ports').value.trim(),
    strategy_id: $('set-strategy').value,
    notes: $('set-notes').value.trim(),
  };
  try {
    if (state.editingSetId) {
      await api('/api/sets/' + encodeURIComponent(state.editingSetId), { method: 'PUT', body });
      toast('Карточка обновлена', 'ok');
    } else {
      await api('/api/sets', { method: 'POST', body });
      toast('Карточка создана', 'ok');
    }
    resetSetForm();
    await loadSets();
    await refreshBuild();
  } catch (e) { toast('Ошибка: ' + e.message, 'err'); }
}

async function toggleSet(id) {
  const s = (state.sets.sets || []).find(x => x.id === id);
  if (!s) return;
  const body = JSON.parse(JSON.stringify(s));
  body.enabled = !s.enabled;
  try {
    await api('/api/sets/' + encodeURIComponent(id), { method: 'PUT', body });
    await loadSets();
    await refreshBuild();
  } catch (e) { toast('Ошибка: ' + e.message, 'err'); }
}

async function deleteSet(id) {
  if (!confirm('Удалить карточку ' + id + '?')) return;
  try {
    await api('/api/sets/' + encodeURIComponent(id), { method: 'DELETE' });
    toast('Карточка удалена', 'ok');
    await loadSets();
    await refreshBuild();
  } catch (e) { toast('Ошибка: ' + e.message, 'err'); }
}

// ---------- стратегии ----------
async function loadStrategies() {
  const file = await api('/api/strategies');
  state.strategies = file;
  const list = file.strategies || [];
  if (!list.length) { $('strategies-list').innerHTML = '<div class="muted">Стратегий нет.</div>'; return; }
  let html = '<table><thead><tr><th>Название</th><th>Тип</th><th>Аргументы</th><th></th></tr></thead><tbody>';
  for (const s of list) {
    html += '<tr><td><div class="item-title">' + esc(s.name) + '</div><div class="muted">' + esc(s.id) +
      (s.builtin ? ' · встроенная' : '') + '</div>' +
      (s.description ? '<div class="item-meta">' + esc(s.description) + '</div>' : '') + '</td>' +
      '<td><span class="badge blue">' + esc(s.type) + '</span></td>' +
      '<td><code style="white-space:pre-wrap">' + esc(s.args) + '</code></td>' +
      '<td class="actions"><button class="small" onclick="editStrategy(\'' + esc(s.id) + '\')">Изменить</button>' +
      (s.builtin ? '' : '<button class="small danger" onclick="deleteStrategy(\'' + esc(s.id) + '\')">Удалить</button>') +
      '</td></tr>';
  }
  html += '</tbody></table>';
  $('strategies-list').innerHTML = html;
}

function editStrategy(id) {
  const s = (state.strategies.strategies || []).find(x => x.id === id);
  if (!s) return;
  state.editingStratId = id;
  $('strat-form-title').textContent = 'Изменить: ' + s.name;
  $('strat-name').value = s.name || '';
  $('strat-id').value = s.id || '';
  $('strat-id').disabled = true;
  $('strat-type').value = s.type || 'tcp';
  $('strat-tags').value = (s.tags || []).join(', ');
  $('strat-desc').value = s.description || '';
  $('strat-args').value = s.args || '';
  window.scrollTo({ top: 0, behavior: 'smooth' });
}

function resetStrategyForm() {
  state.editingStratId = null;
  $('strat-form-title').textContent = 'Новая стратегия';
  ['strat-name', 'strat-id', 'strat-tags', 'strat-desc', 'strat-args'].forEach(id => $(id).value = '');
  $('strat-id').disabled = false;
  $('strat-type').value = 'tcp';
}

async function saveStrategy() {
  const body = {
    id: $('strat-id').value.trim(),
    name: $('strat-name').value.trim(),
    type: $('strat-type').value,
    tags: $('strat-tags').value.split(',').map(x => x.trim()).filter(Boolean),
    description: $('strat-desc').value.trim(),
    args: $('strat-args').value.trim(),
  };
  try {
    if (state.editingStratId) {
      await api('/api/strategies/' + encodeURIComponent(state.editingStratId), { method: 'PUT', body });
      toast('Стратегия обновлена', 'ok');
    } else {
      await api('/api/strategies', { method: 'POST', body });
      toast('Стратегия создана', 'ok');
    }
    resetStrategyForm();
    await loadStrategies();
    await loadSets();
    await refreshBuild();
  } catch (e) { toast('Ошибка: ' + e.message, 'err'); }
}

async function deleteStrategy(id) {
  if (!confirm('Удалить стратегию ' + id + '?')) return;
  try {
    await api('/api/strategies/' + encodeURIComponent(id), { method: 'DELETE' });
    toast('Удалена', 'ok');
    await loadStrategies();
    await loadSets();
  } catch (e) { toast('Ошибка: ' + e.message, 'err'); }
}

// ---------- автоподбор ----------
async function loadAutoPickHistory() {
  try {
    const v = await api('/api/autopick');
    renderAutoPickHistory(v);
  } catch (e) { /* тихо */ }
}

function renderAutoPickHistory(v) {
  const runs = (v && v.history) || [];
  if (!runs.length) { $('ap-history').innerHTML = '<div class="muted">Нет прогонов.</div>'; return; }
  let html = '';
  for (const r of runs.slice().reverse()) {
    html += '<div class="item"><div class="item-head"><div><div class="item-title">' + esc(r.set_id) + ' → ' + esc(r.best_strategy || '—') +
      '</div><div class="item-meta">' + esc(r.started_at || '') + ' · ' + esc(r.status || '') + (r.message ? ' · ' + esc(r.message) : '') + '</div></div></div>';
    for (const c of r.candidates || []) {
      html += '<div class="item-meta">' + (c.ok ? '✔' : '✘') + ' ' + esc(c.strategy_id) + ' — ' + esc(c.detail || '') +
        ' (' + esc(c.latency_ms) + ' мс)</div>';
    }
    html += '</div>';
  }
  $('ap-history').innerHTML = html;
}

async function runAutoPick() {
  const setId = $('ap-set').value;
  if (!setId) { toast('Нет карточек', 'err'); return; }
  if (!confirm('Запустить автоподбор для карточки ' + setId + '? Сервис будет перезапускаться на каждом кандидате.')) return;
  $('ap-result').innerHTML = '<div class="notice">Идёт подбор…</div>';
  try {
    const r = await api('/api/autopick', { method: 'POST', body: { set_id: setId } });
    $('ap-result').innerHTML = '<div class="notice ok">Лучшая стратегия: ' + esc(r.best_strategy || 'не найдена') +
      (r.message ? ' — ' + esc(r.message) : '') + '</div>';
    toast('Автоподбор завершён', 'ok');
    await loadAutoPickHistory();
    await loadSets();
    await loadStatus();
  } catch (e) {
    $('ap-result').innerHTML = '<div class="notice err">' + esc(e.message) + '</div>';
    toast('Ошибка автоподбора: ' + e.message, 'err');
    await loadAutoPickHistory();
  }
}

// ---------- логи ----------
async function loadLogs() {
  const src = $('log-src').value;
  const lines = parseInt($('log-lines').value, 10) || 200;
  try {
    const r = await api('/api/logs?src=' + encodeURIComponent(src) + '&lines=' + lines);
    $('log-box').textContent = (r.lines || []).join('\n') || '— пусто —';
    $('log-box').scrollTop = $('log-box').scrollHeight;
  } catch (e) { $('log-box').textContent = 'ошибка: ' + e.message; }
}

// ---------- обновления ----------
async function checkUpdates() {
  $('updates-result').innerHTML = '<div class="notice">Проверка…</div>';
  try {
    const r = await api('/api/updates/check', { method: 'POST' });
    state.updates = r;
    $('updates-result').innerHTML = '<div class="notice ok">Текущая версия: ' + esc(r.current_version || '—') +
      ' · доступно: ' + esc(r.latest_version || '—') + (r.notes ? '<br>' + esc(r.notes) : '') + '</div>';
    toast('Проверка выполнена', 'ok');
  } catch (e) {
    $('updates-result').innerHTML = '<div class="notice err">' + esc(e.message) + '</div>';
    toast('Ошибка проверки: ' + e.message, 'err');
  }
}

async function applyUpdate() {
  if (!confirm('Скачать и установить обновление в /opt/etc/nfqws-rework (оригинал не трогается)?')) return;
  $('updates-result').innerHTML = '<div class="notice">Установка…</div>';
  try {
    const r = await api('/api/updates/apply', { method: 'POST', body: {} });
    $('updates-result').innerHTML = '<div class="notice ok">' + esc(r.message || 'установлено') + '</div>';
    toast('Обновление установлено', 'ok');
  } catch (e) {
    $('updates-result').innerHTML = '<div class="notice err">' + esc(e.message) + '</div>';
    toast('Ошибка установки: ' + e.message, 'err');
  }
}

// ---------- настройки ----------
const settingsMeta = {
  'service.enabled': { label: 'Автозапуск rework', type: 'bool' },
  'service.queue_num': { label: 'Номер NFQUEUE' },
  'service.mark': { label: 'Fwmark processed (value/mask)' },
  'service.exclude_mark': { label: 'Fwmark exclude (value/mask)' },
  'service.chain_prefix': { label: 'Префикс iptables-цепочек' },
  'service.policy_name': { label: 'Имя политики Keenetic' },
  'service.policy_exclude': { label: 'Исключать политику (а не только её)', type: 'bool' },
  'service.pid_file': { label: 'PID-файл' },
  'service.binary_path': { label: 'Бинарник nfqws2' },
  'network.interfaces': { label: 'Интерфейсы WAN (через запятую)' },
  'network.tcp_ports': { label: 'TCP-порты' },
  'network.udp_ports': { label: 'UDP-порты' },
  'network.ipv6': { label: 'IPv6 (ip6tables)', type: 'bool' },
  'network.max_pkt_in': { label: 'Лимит входящих пакетов' },
  'network.max_pkt_out_tcp': { label: 'Лимит исходящих TCP' },
  'network.max_pkt_out_udp': { label: 'Лимит исходящих UDP' },
  'logging.level': { label: 'Уровень логов nfqws2 (0/1)' },
  'logging.debug_file': { label: 'Файл debug' },
  'logging.app_log': { label: 'Файл app.log' },
  'logging.max_size_kb': { label: 'Ротация: размер, КБ' },
  'logging.max_files': { label: 'Ротация: число файлов' },
  'watchdog.enabled': { label: 'Watchdog включён', type: 'bool' },
  'watchdog.interval_sec': { label: 'Интервал watchdog, с' },
  'watchdog.restart_on_fail': { label: 'Перезапуск при сбое', type: 'bool' },
  'watchdog.check_rules': { label: 'Проверять iptables-правила', type: 'bool' },
  'watchdog.check_connectivity': { label: 'Проверять связность', type: 'bool' },
  'watchdog.connectivity_url': { label: 'URL проверки связности' },
  'watchdog.cooldown_sec': { label: 'Пауза между рестартами, с' },
  'auto_pick.enabled': { label: 'Автоподбор включён', type: 'bool' },
  'auto_pick.probe_timeout_sec': { label: 'Таймаут пробы, с' },
  'auto_pick.exclude_sets': { label: 'Карточки, исключённые из автоподбора (через запятую)' },
  'updates.auto_check': { label: 'Автопроверка обновлений', type: 'bool' },
  'updates.repo': { label: 'GitHub repo' },
  'updates.interval_hours': { label: 'Интервал проверки, ч' },
  'paths.data_dir': { label: 'Каталог данных' },
  'paths.lists_dir': { label: 'Каталог списков' },
  'paths.blobs_dir': { label: 'Каталог блобов (read-only)' },
  'paths.lua_dir': { label: 'Каталог lua (read-only)' },
  'paths.log_dir': { label: 'Каталог логов' },
  'paths.binary_path': { label: 'Путь к nfqws2' },
  'paths.init_script': { label: 'Init-скрипт rework' },
  'paths.original_init': { label: 'Init-скрипт оригинала' },
};

function getPath(obj, path) {
  return path.split('.').reduce((o, k) => (o == null ? o : o[k]), obj);
}
function setPath(obj, path, val) {
  const keys = path.split('.');
  let o = obj;
  for (let i = 0; i < keys.length - 1; i++) {
    if (o[keys[i]] == null || typeof o[keys[i]] !== 'object') o[keys[i]] = {};
    o = o[keys[i]];
  }
  o[keys[keys.length - 1]] = val;
}

function renderSettings(cfg) {
  const box = $('settings-form');
  let html = '';
  for (const [path, meta] of Object.entries(settingsMeta)) {
    const val = getPath(cfg, path);
    const id = 'cfg-' + path.replace(/\./g, '-');
    if (meta.type === 'bool') {
      html += '<label class="inline" style="align-self:end"><input type="checkbox" data-cfg="' + esc(path) + '" id="' + id + '"' + (val ? ' checked' : '') + '> ' + esc(meta.label) + '</label>';
    } else if (Array.isArray(val)) {
      html += '<label>' + esc(meta.label) + '<input data-cfg="' + esc(path) + '" id="' + id + '" value="' + esc(val.join(', ')) + '"></label>';
    } else if (typeof val === 'number') {
      html += '<label>' + esc(meta.label) + '<input type="number" data-cfg="' + esc(path) + '" id="' + id + '" value="' + esc(val) + '"></label>';
    } else {
      html += '<label>' + esc(meta.label) + '<input data-cfg="' + esc(path) + '" id="' + id + '" value="' + esc(val ?? '') + '"></label>';
    }
  }
  box.innerHTML = html;
}

function collectSettings() {
  const out = JSON.parse(JSON.stringify(state.config || {}));
  document.querySelectorAll('#settings-form [data-cfg]').forEach((el) => {
    const path = el.dataset.cfg;
    const cur = getPath(state.config, path);
    let val;
    if (el.type === 'checkbox') val = el.checked;
    else if (typeof cur === 'number') val = parseInt(el.value, 10) || 0;
    else if (Array.isArray(cur)) val = el.value.split(',').map(x => x.trim()).filter(Boolean);
    else val = el.value;
    setPath(out, path, val);
  });
  return out;
}

async function loadConfigIntoForm() {
  try {
    const cfg = await api('/api/config');
    state.config = cfg;
    renderSettings(cfg);
    $('auth-user').value = cfg.auth.username || '';
    $('auth-enabled').checked = !!cfg.auth.enabled;
    toast('Загружено из конфига', 'ok');
  } catch (e) { toast('Ошибка: ' + e.message, 'err'); }
}

async function saveConfig() {
  const cfg = collectSettings();
  try {
    const r = await api('/api/config', { method: 'PUT', body: cfg });
    state.config = r.config || cfg;
    toast('Конфиг сохранён', 'ok');
    await loadStatus();
  } catch (e) { toast('Ошибка конфига: ' + e.message, 'err'); }
}

async function saveAuth() {
  const body = {
    enabled: $('auth-enabled').checked,
    username: $('auth-user').value.trim(),
    password: $('auth-pass').value,
  };
  const wasEnabled = !!(state.config && state.config.auth && state.config.auth.enabled);
  if (wasEnabled && !body.enabled && !confirm('Выключить Basic Auth? Веб-интерфейс и API будут доступны без пароля всем в локальной сети.')) return;
  try {
    await api('/api/config/password', { method: 'POST', body });
    $('auth-pass').value = '';
    toast('Авторизация обновлена', 'ok');
    await loadStatus();
  } catch (e) { toast('Ошибка: ' + e.message, 'err'); }
}

// ---------- бэкапы ----------
async function loadBackups() {
  const file = $('backup-file').value;
  try {
    const r = await api('/api/backups?file=' + encodeURIComponent(file));
    const list = r.backups || [];
    if (!list.length) { $('backups-list').innerHTML = '<div class="muted">Бэкапов нет.</div>'; return; }
    let html = '<table><thead><tr><th>Файл</th><th></th></tr></thead><tbody>';
    for (const b of list) {
      html += '<tr><td><code>' + esc(b) + '</code></td><td><button class="small" onclick="restoreBackup(\'' + esc(file) + '\',\'' + esc(b) + '\')">Восстановить</button></td></tr>';
    }
    html += '</tbody></table>';
    $('backups-list').innerHTML = html;
  } catch (e) { $('backups-list').innerHTML = '<div class="notice err">' + esc(e.message) + '</div>'; }
}

async function restoreBackup(file, backup) {
  if (!confirm('Восстановить ' + file + ' из ' + backup + '? Текущий файл будет сохранён в бэкап.')) return;
  try {
    await api('/api/backups/restore', { method: 'POST', body: { file, backup } });
    toast('Восстановлено', 'ok');
    await loadBackups();
    await loadCatalog();
    await loadSets();
    await loadStrategies();
  } catch (e) { toast('Ошибка: ' + e.message, 'err'); }
}

// ---------- старт ----------
async function boot() {
  await loadStatus();
  await Promise.all([loadCatalog(), loadSets(), loadStrategies()]);
  renderSettings(state.config);
  $('auth-user').value = (state.config && state.config.auth.username) || '';
  $('auth-enabled').checked = !!(state.config && state.config.auth.enabled);
  try { await refreshBuild(); } catch (e) { /* покажем при нажатии */ }
  const h = (location.hash || '').replace(/^#/, '');
  if (h && document.getElementById('tab-' + h)) activateTab(h, false);
}

window.addEventListener('DOMContentLoaded', () => { initCatalogUI(); boot(); });
