'use strict';

const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => Array.from(root.querySelectorAll(sel));

const els = {
  form:    $('#search-form'),
  port:    $('#port'),
  filter:  $('#filter'),
  status:  $('#status'),
  pulse:   $('#pulse'),
  lastUpd: $('#last-update'),
  empty:   $('#empty'),
  flat:    $('#results-flat'),
  flatBody:$('#results tbody'),
  grouped: $('#results-grouped'),
  rowTpl:  $('#row-template'),
  groupTpl:$('#group-template'),
  auto:    $('#auto-refresh'),
  segBtns: $$('.seg-btn'),
  chips:   $$('.chip'),
  activity:$('#activity-list'),
  clearAct:$('#clear-activity'),
  stats: {
    sockets: $('#stat-sockets'),
    socketsMeta: $('#stat-sockets-meta'),
    listen: $('#stat-listen'),
    established: $('#stat-established'),
    yours: $('#stat-yours'),
  },
};

const state = {
  view: 'flat',     // 'flat' | 'grouped'
  rows: [],         // last lookup result
  autoTimer: null,
  activity: [],
};

// ---------- tech badge mapping ----------
// Maps a process command to a 2-letter badge + color class.
const TECH_RULES = [
  [/^(node|nodejs|npm|npx|yarn|pnpm|bun|deno|next-server|next|vite|webpack|esbuild|tsserver|vitest|jest|ts-node|nx)$/i, 'JS', 't-js'],
  [/^(python\d?|gunicorn|uvicorn|hypercorn|django|flask|celery|jupyter|ipython|pipenv|poetry|pytest|streamlit)$/i,    'PY', 't-py'],
  [/^(go|gopls|delve|dlv|air|gin|fiber|caddy)$/i,                                                                     'GO', 't-go'],
  [/^(rust|cargo|rustc|rust-analyzer|tokio|actix)$/i,                                                                 'RS', 't-rs'],
  [/^(ruby|rails|puma|unicorn|sidekiq|rake|bundle)$/i,                                                                'RB', 't-rb'],
  [/^(java|javac|gradle|gradlew|mvn|maven|tomcat|spring|jboss|kotlin|kotlinc|sbt|scala)$/i,                          'JV', 't-jv'],
  [/^(postgres|postmaster|pg_.+|psql)$/i,                                                                              'PG', 't-pg'],
  [/^(mysqld|mariadbd|mysql)$/i,                                                                                       'SQ', 't-sq'],
  [/^(redis-server|redis-cli|redis-sentinel)$/i,                                                                       'RD', 't-rd'],
  [/^(mongod|mongo|mongos)$/i,                                                                                         'MG', 't-mg'],
  [/^(elasticsearch|kibana|logstash)$/i,                                                                                'ES', 't-es'],
  [/^(docker|dockerd|containerd|containerd-shim.*|crio|podman)$/i,                                                     'DK', 't-dk'],
  [/^nginx$/i,                                                                                                         'NX', 't-nx'],
  [/^(caddy)$/i,                                                                                                       'CD', 't-cd'],
  [/^(httpd|apache2)$/i,                                                                                               'AP', 't-ap'],
  [/^(php-fpm.*|php\d*)$/i,                                                                                            'PH', 't-php'],
  [/^(dotnet|mono)$/i,                                                                                                 'C#', 't-cs'],
  [/^(sshd|ssh)$/i,                                                                                                    'SH', 't-sh'],
  [/^(code|code-insiders|cursor|electron)$/i,                                                                          'VS', 't-vs'],
  [/^(chrome|chromium|firefox|brave|safari|opera)$/i,                                                                  'WB', 't-wb'],
];

function badgeFor(cmd) {
  if (!cmd) return { label: '?', cls: '' };
  for (const [re, label, cls] of TECH_RULES) {
    if (re.test(cmd)) return { label, cls };
  }
  return { label: cmd.slice(0, 2).toUpperCase(), cls: '' };
}

// ---------- formatting ----------
function fmtAge(s) {
  if (!s || s < 0) return '—';
  if (s < 60) return s + 's';
  const m = Math.floor(s / 60);
  if (m < 60) return m + 'm ' + (s % 60) + 's';
  const h = Math.floor(m / 60);
  if (h < 24) return h + 'h ' + (m % 60) + 'm';
  const d = Math.floor(h / 24);
  return d + 'd ' + (h % 24) + 'h';
}

function fmtAddr(addr, port) {
  if (!addr) return ':' + port;
  if (addr.includes(':')) return '[' + addr + ']:' + port;
  return addr + ':' + port;
}

function fmtClock() {
  const d = new Date();
  return d.toTimeString().slice(0, 8);
}

// ---------- networking ----------
async function lookup() {
  const port = els.port.value.trim();
  setStatus('Looking up…');
  try {
    const url = '/api/lookup' + (port ? '?port=' + encodeURIComponent(port) : '');
    const r = await fetch(url);
    if (!r.ok) {
      const j = await r.json().catch(() => ({}));
      throw new Error(j.error || ('HTTP ' + r.status));
    }
    state.rows = await r.json();
    els.pulse.classList.remove('error');
    render();
    els.lastUpd.textContent = 'updated ' + fmtClock();
    setStatus(
      state.rows.length + ' result' + (state.rows.length === 1 ? '' : 's') +
      (port ? ' for port ' + port : ''),
      'ok'
    );
  } catch (e) {
    els.pulse.classList.add('error');
    setStatus(e.message, 'error');
    pushActivity('lookup failed: ' + e.message, 'err');
  }
}

async function kill(pid, force) {
  const verb = force ? 'SIGKILL' : 'SIGTERM';
  if (!confirm('Send ' + verb + ' to PID ' + pid + '?')) return;
  setStatus('Sending ' + verb + ' to ' + pid + '…');
  try {
    const r = await fetch('/api/kill', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ pid, force }),
    });
    const j = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(j.error || ('HTTP ' + r.status));
    setStatus('Sent ' + verb + ' to PID ' + pid, 'ok');
    pushActivity(verb + ' → pid ' + pid, 'ok');
    document.querySelectorAll('[data-pid="' + pid + '"]').forEach(n => n.classList.add('dead'));
    setTimeout(lookup, 380);
  } catch (e) {
    setStatus('Kill failed: ' + e.message, 'error');
    pushActivity('kill ' + pid + ' failed: ' + e.message, 'err');
  }
}

// ---------- render ----------
function setStatus(msg, kind = '') {
  els.status.textContent = msg;
  els.status.className = 'status' + (kind ? ' ' + kind : '');
}

function applyFilter(rows) {
  const q = els.filter.value.trim().toLowerCase();
  if (!q) return rows;
  return rows.filter(p =>
    String(p.pid).includes(q) ||
    (p.command || '').toLowerCase().includes(q) ||
    (p.cmdline || '').toLowerCase().includes(q) ||
    (p.cwd || '').toLowerCase().includes(q) ||
    (p.user || '').toLowerCase().includes(q) ||
    String(p.port).includes(q)
  );
}

function render() {
  updateStats(state.rows);
  const visible = applyFilter(state.rows);
  if (state.view === 'flat') {
    els.flat.classList.remove('hidden');
    els.grouped.classList.add('hidden');
    renderFlat(visible);
  } else {
    els.flat.classList.add('hidden');
    els.grouped.classList.remove('hidden');
    renderGrouped(visible);
  }
}

function renderFlat(rows) {
  els.flatBody.innerHTML = '';
  if (!rows.length) {
    els.empty.classList.remove('hidden');
    return;
  }
  els.empty.classList.add('hidden');
  for (const p of rows) {
    const node = els.rowTpl.content.firstElementChild.cloneNode(true);
    node.dataset.pid = p.pid;
    node.classList.add('entering');

    const b = badgeFor(p.command);
    const badge = node.querySelector('.techbadge');
    badge.textContent = b.label;
    if (b.cls) badge.classList.add(b.cls);

    node.querySelector('.pid').textContent     = p.pid || '—';
    node.querySelector('.cmd').textContent     = p.command || '—';
    node.querySelector('.port').textContent    = p.port;
    node.querySelector('.proto').textContent   = p.protocol;

    const sp = node.querySelector('.state-pill');
    sp.textContent = p.state || '—';
    if (p.state) sp.classList.add('state-' + p.state);

    node.querySelector('.addr').textContent    = fmtAddr(p.address, p.port);
    node.querySelector('.user').textContent    = p.user || '—';
    const ageCell = node.querySelector('.age');
    ageCell.textContent = fmtAge(p.ageSeconds);
    if (p.startedAt) ageCell.title = 'Started ' + new Date(p.startedAt * 1000).toLocaleString();
    const cwd = node.querySelector('.cwd');
    cwd.textContent = p.cwd || '—';
    cwd.title = p.cwd || '';

    const killBtns = node.querySelectorAll('.kill');
    if (!p.pid) {
      killBtns.forEach(b => { b.disabled = true; b.title = 'pid not visible (try sudo)'; });
    } else {
      killBtns[0].addEventListener('click', () => kill(p.pid, false));
      killBtns[1].addEventListener('click', () => kill(p.pid, true));
    }
    els.flatBody.appendChild(node);
  }
}

function renderGrouped(rows) {
  els.grouped.innerHTML = '';
  if (!rows.length) {
    const empty = document.createElement('div');
    empty.className = 'empty';
    empty.textContent = 'No matching processes.';
    els.grouped.appendChild(empty);
    return;
  }
  // Group by pid (rows with pid=0 each get their own card).
  const groups = new Map();
  for (const p of rows) {
    const key = p.pid || ('anon-' + p.protocol + ':' + p.port);
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(p);
  }
  for (const [key, items] of groups) {
    const first = items[0];
    const node = els.groupTpl.content.firstElementChild.cloneNode(true);
    node.dataset.pid = first.pid;

    const b = badgeFor(first.command);
    const badge = node.querySelector('.techbadge');
    badge.textContent = b.label;
    if (b.cls) badge.classList.add(b.cls);

    node.querySelector('.g-cmd').textContent  = first.command || '—';
    node.querySelector('.g-pid').textContent  = 'pid ' + (first.pid || '—');
    node.querySelector('.g-user').textContent = first.user || '';
    node.querySelector('.g-age').textContent  = first.ageSeconds ? fmtAge(first.ageSeconds) : '';
    node.querySelector('.g-cwd').textContent  = first.cwd || '';

    const ports = node.querySelector('.g-ports');
    for (const it of items) {
      const li = document.createElement('li');
      const portStr = document.createElement('strong');
      portStr.textContent = it.port;
      const proto = document.createElement('span');
      proto.className = 'gp-state muted';
      proto.textContent = it.protocol + (it.state ? ' · ' + it.state : '');
      li.appendChild(portStr);
      li.appendChild(proto);
      ports.appendChild(li);
    }

    const killBtns = node.querySelectorAll('.kill');
    if (!first.pid) {
      killBtns.forEach(b => { b.disabled = true; b.title = 'pid not visible (try sudo)'; });
    } else {
      killBtns[0].addEventListener('click', () => kill(first.pid, false));
      killBtns[1].addEventListener('click', () => kill(first.pid, true));
    }
    els.grouped.appendChild(node);
  }
}

function updateStats(rows) {
  const total = rows.length;
  const listen = rows.filter(r => r.state === 'LISTEN').length;
  const established = rows.filter(r => r.state === 'ESTABLISHED').length;
  const yours = rows.filter(r => r.pid > 0).length;

  // protocol mix
  const tcp = rows.filter(r => r.protocol.startsWith('tcp')).length;
  const udp = rows.filter(r => r.protocol.startsWith('udp')).length;

  setStat(els.stats.sockets, total);
  els.stats.socketsMeta.textContent = `${tcp} tcp · ${udp} udp`;
  setStat(els.stats.listen, listen);
  setStat(els.stats.established, established);
  setStat(els.stats.yours, yours);
}

function setStat(node, val) {
  if (node.textContent !== String(val)) {
    node.textContent = val;
    node.classList.remove('bump');
    void node.offsetWidth; // restart animation
    node.classList.add('bump');
  }
}

// ---------- activity feed ----------
function pushActivity(msg, kind) {
  state.activity.unshift({ msg, kind, at: fmtClock() });
  if (state.activity.length > 50) state.activity.length = 50;
  renderActivity();
}

function renderActivity() {
  els.activity.innerHTML = '';
  if (!state.activity.length) {
    const li = document.createElement('li');
    li.className = 'muted';
    li.textContent = 'no activity yet';
    els.activity.appendChild(li);
    return;
  }
  for (const a of state.activity) {
    const li = document.createElement('li');
    const t = document.createElement('span');
    t.className = 'a-time';
    t.textContent = a.at;
    const m = document.createElement('span');
    m.className = 'a-msg a-' + (a.kind || '');
    m.textContent = a.msg;
    li.appendChild(t);
    li.appendChild(m);
    els.activity.appendChild(li);
  }
}

// ---------- events ----------
els.form.addEventListener('submit', (e) => {
  e.preventDefault();
  syncChips();
  lookup();
});

els.filter.addEventListener('input', () => render());

els.auto.addEventListener('change', () => {
  if (state.autoTimer) { clearInterval(state.autoTimer); state.autoTimer = null; }
  if (els.auto.checked) state.autoTimer = setInterval(lookup, 3000);
});

els.segBtns.forEach(b => {
  b.addEventListener('click', () => {
    els.segBtns.forEach(x => x.classList.remove('active'));
    b.classList.add('active');
    state.view = b.dataset.view;
    render();
  });
});

els.chips.forEach(c => {
  c.addEventListener('click', () => {
    els.port.value = c.dataset.port || '';
    syncChips();
    lookup();
  });
});

els.clearAct.addEventListener('click', () => {
  state.activity = [];
  renderActivity();
});

function syncChips() {
  const v = els.port.value.trim();
  els.chips.forEach(c => {
    c.classList.toggle('active', (c.dataset.port || '') === v && (v !== '' || c.classList.contains('clear')));
  });
}

// keyboard shortcuts
document.addEventListener('keydown', (e) => {
  if (e.target.tagName === 'INPUT') return;
  if (e.key === '/') { e.preventDefault(); els.filter.focus(); }
  if (e.key === 'r' && !e.ctrlKey && !e.metaKey) lookup();
});

// initial load
lookup();
