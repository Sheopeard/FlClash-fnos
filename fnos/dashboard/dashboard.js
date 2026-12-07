import { connectCore } from './core.js';

const el = (id) => document.getElementById(id);
const statistics = { 'only-proxy': false };
const series = { up: [], down: [] };
let connection;
let generation = 0;
let pollTimer;
let startedAt = 0;
let running = false;
let selecting = false;
let groupSignature = null;
let lastGroups = null;
let groupRevision = 0;
let sampleCount = 0;
let retryDelay = 1000;

function bytes(value) {
  if (!Number.isFinite(value) || value < 0) return ['—', ''];
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return [unit && value < 10 ? value.toFixed(1) : String(Math.round(value)), units[unit]];
}

function byteLabel(value) {
  return bytes(value).filter(Boolean).join(' ');
}

function showUptime() {
  if (!running || !startedAt) {
    el('uptime').textContent = '—';
    return;
  }
  const seconds = Math.max(0, Math.floor((Date.now() - startedAt) / 1000));
  el('uptime').textContent = [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60]
    .map(value => String(value).padStart(2, '0')).join(':');
}

function renderStatus(status) {
  running = status.running === true;
  startedAt = Number(status['started-at']) || 0;
  el('header-state').textContent = '已连接内核';
  el('runtime-badge').textContent = running ? '运行中' : '已停止';
  el('runtime-badge').classList.toggle('running', running);
  el('runtime-description').textContent = running ? '代理内核正在运行' : '可在原版界面加载配置并启动代理';
  el('runtime-link').hidden = running;
  for (const option of el('modes').children) {
    option.classList.toggle('current', running && option.dataset.mode === String(status.mode).toLowerCase());
  }
  showUptime();
}

function plot(id, values) {
  const svg = el(id);
  const ceiling = Math.max(1, ...values);
  const trace = values.length < 2 ? '' : values.map((value, index) => {
    const x = (index * 320 / (values.length - 1)).toFixed(1);
    const y = (50 - 44 * value / ceiling).toFixed(1);
    return (index ? 'L' : 'M') + x + ',' + y;
  }).join(' ');
  svg.querySelector('.line').setAttribute('d', trace);
  svg.querySelector('.area').setAttribute('d', trace ? trace + ' L320,52 L0,52 Z' : '');
}

function renderTraffic(live, total) {
  for (const [direction, id] of [['up', 'upload'], ['down', 'download']]) {
    const rate = live?.[direction];
    const [number, unit] = bytes(rate);
    const suffix = document.createElement('small');
    suffix.textContent = unit && unit + '/s';
    el(id + '-rate').replaceChildren(number, suffix);
    el(id + '-total').textContent = '累计 ' + byteLabel(total?.[direction]);
    if (Number.isFinite(rate)) {
      series[direction].push(rate);
      if (series[direction].length > 24) series[direction].shift();
    } else {
      series[direction].length = 0;
    }
    const values = series[direction];
    el(id + '-peak').textContent = values.length ? '峰值 ' + byteLabel(Math.max(...values)) + '/s' : '';
    plot(id + '-chart', values);
  }
}

function showSelection(message, isError = false) {
  el('selection-status').textContent = message;
  el('selection-status').hidden = !message;
  el('selection-status').classList.toggle('error', isError);
}

function renderGroups(payload) {
  lastGroups = payload;
  const proxies = payload?.proxies ?? {};
  const names = Array.isArray(payload?.all) ? payload.all : [];
  const groups = names.map(name => [name, proxies[name]])
    .filter(([, group]) => group && !group.hidden && Array.isArray(group.all) && group.all.length);
  const cards = el('group-cards');
  const signature = JSON.stringify([running, groups.map(([name, group]) => [name, group.type, group.now, group.all])]);
  if (signature === groupSignature) return;
  groupSignature = signature;

  const focusedName = cards.contains(document.activeElement) ? document.activeElement.dataset.group : null;
  const fragment = document.createDocumentFragment();
  let nextFocus;
  for (const [name, group] of groups) {
    const card = el('group-template').content.cloneNode(true);
    card.querySelector('.group-icon').textContent = Array.from(name)[0] || '·';
    card.querySelector('.group-name').textContent = name;
    card.querySelector('.group-current').textContent = group.now || '自动';
    const select = card.querySelector('select');
    select.dataset.group = name;
    select.setAttribute('aria-label', name + ' · 选择节点');
    const options = group.all.filter(node => typeof node === 'string');
    const active = options.includes(group.now) ? group.now : '';
    if (!active) select.add(new Option('选择节点', '', true, true));
    for (const node of options) select.add(new Option(node, node, false, node === active));
    if (running && group.type === 'Selector' && options.length > 1) {
      select.addEventListener('change', () => {
        if (!options.includes(select.value) || select.value === active || selecting) {
          select.value = active;
          return;
        }
        void applySelection(name, select.value, active, select);
      });
      if (focusedName === name) nextFocus = select;
    } else {
      card.querySelector('.group-chevron').remove();
      select.remove();
    }
    fragment.append(card);
  }
  cards.replaceChildren(fragment);
  nextFocus?.focus({ preventScroll: true });
  el('group-count').textContent = payload ? String(groups.length) : '—';
  el('hero-group-count').textContent = el('group-count').textContent;
  el('group-empty').hidden = groups.length > 0;
  el('group-empty').textContent = payload ? '当前没有可显示的策略组' : '策略组暂不可用';
  if (cards.querySelector('select') && !performance.getEntriesByName('dashboard-controls-ready').length) {
    performance.mark('dashboard-controls-ready');
  }
}

async function applySelection(group, node, previous, select) {
  const client = connection;
  if (!client) return;
  selecting = true;
  groupRevision++;
  select.disabled = true;
  showSelection('正在切换节点…');
  let replyReceived = false;
  try {
    const response = await client.call('proxy.select', { 'group-name': group, 'proxy-name': node });
    if (response?.message) throw new Error(response.message);
    replyReceived = true;
    const updated = await client.call('proxy.list');
    if (updated?.proxies?.[group]?.now !== node) throw new Error('内核未确认所选节点');
    if (client === connection) {
      renderGroups(updated);
      showSelection('已切换到 ' + node + '，重新应用配置时以配置中的选择为准。');
    }
  } catch (error) {
    if (client === connection) {
      select.value = previous;
      showSelection((replyReceived ? '暂时无法确认切换：' : '节点切换未确认：') + error.message, true);
    }
  } finally {
    selecting = false;
    select.disabled = false;
    if (!select.isConnected && client === connection) {
      const replacement = Array.from(el('group-cards').querySelectorAll('select')).find(item => item.dataset.group === group);
      replacement?.focus({ preventScroll: true });
    }
  }
}

function renderConnections(snapshot, count) {
  const rows = snapshot?.connections ?? [];
  const total = Number.isInteger(count) ? String(count) : '—';
  el('connection-count').textContent = total;
  el('connection-total').textContent = total;
  const fragment = document.createDocumentFragment();
  for (const item of rows.slice(0, 8)) {
    const row = document.createElement('tr');
    const peer = item.metadata ?? {};
    const target = peer.host || peer.destinationIP;
    const columns = [
      target ? [target, peer.destinationPort].filter(Boolean).join(':') : '—',
      peer.network?.toUpperCase() || '—',
      item.chains?.[0] || '—',
      byteLabel(item.download),
    ];
    for (const text of columns) {
      const cell = row.insertCell();
      cell.textContent = text;
      cell.title = text;
    }
    fragment.append(row);
  }
  el('connection-rows').replaceChildren(fragment);
  el('connection-empty').hidden = rows.length > 0;
  el('connection-empty').textContent = count === 0 ? '暂无活跃连接' : '连接详情暂不可用';
}

async function poll(client, token) {
  if (token !== generation) return;
  if (!document.hidden) {
    const revision = groupRevision;
    const loadGroups = sampleCount++ % 3 === 0;
    try {
      const [status, groups, live, total, memory, count] = await Promise.allSettled([
        client.call('dashboard.status'),
        loadGroups ? client.call('proxy.list') : null,
        client.call('traffic.current', statistics),
        client.call('traffic.total', statistics),
        client.call('core.memory'),
        client.call('connection.count'),
      ]);
      if (token !== generation || client !== connection) return;
      if (status.status === 'rejected') throw status.reason;
      renderStatus(status.value);
      if (!selecting) {
        renderGroups(loadGroups && revision === groupRevision ? groups.value : lastGroups);
      }
      renderTraffic(running ? live.value : null, total.value);
      el('memory').textContent = byteLabel(memory.value?.rss);
      const snapshot = count.value > 0 ? await client.call('connection.list').catch(() => null) : null;
      if (token !== generation || client !== connection) return;
      renderConnections(snapshot, count.value);
    } catch (error) {
      if (token === generation && client === connection) renderDisconnected(error);
    }
  }
  if (token === generation && client === connection) {
    pollTimer = setTimeout(() => void poll(client, token), 2000);
  }
}

function renderDisconnected(error) {
  running = false;
  startedAt = 0;
  showUptime();
  el('header-state').textContent = '内核连接不可用';
  el('runtime-badge').textContent = '连接失败';
  el('runtime-badge').classList.remove('running');
  el('runtime-description').textContent = error.message;
  el('runtime-link').hidden = false;
  for (const option of el('modes').children) option.classList.remove('current');
  renderGroups(null);
  renderConnections(null, null);
  el('connection-empty').textContent = '连接状态暂不可用';
  el('memory').textContent = '—';
  renderTraffic(null, null);
}

async function refresh() {
  const token = ++generation;
  clearTimeout(pollTimer);
  connection?.close();
  connection = null;
  sampleCount = 0;
  running = false;
  renderGroups(null);

  const reconnectLater = (error) => {
    if (token !== generation) return;
    connection = null;
    renderDisconnected(error);
    clearTimeout(pollTimer);
    pollTimer = setTimeout(() => void refresh(), retryDelay);
    retryDelay = Math.min(retryDelay * 2, 15000);
  };

  if (document.hidden) {
    pollTimer = setTimeout(() => void refresh(), 2000);
    return;
  }
  el('header-state').textContent = '正在连接内核';
  try {
    const client = await connectCore({ onDisconnect: reconnectLater });
    if (token !== generation) {
      client.close();
      return;
    }
    connection = client;
    retryDelay = 1000;
    await poll(client, token);
  } catch (error) {
    reconnectLater(error);
  }
}

el('rail-toggle').addEventListener('click', () => {
  const collapsed = el('layout').classList.toggle('collapsed');
  el('rail-toggle').setAttribute('aria-expanded', String(!collapsed));
  el('rail-toggle').setAttribute('aria-label', collapsed ? '展开侧栏' : '折叠侧栏');
});
el('refresh').addEventListener('click', () => void refresh());
window.addEventListener('pagehide', () => {
  generation++;
  clearTimeout(pollTimer);
  connection?.close();
  connection = null;
});
window.addEventListener('pageshow', (event) => {
  if (event.persisted) void refresh();
});
void refresh();
