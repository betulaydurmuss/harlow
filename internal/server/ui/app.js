// harlow panel: hash-routed pages over the JSON API.
import { waterfall, mini, meter, lifetime, twin, swatch, steps, phasesOf, ms, PHASES, LIFE, ROW } from './charts.js';

const $ = (sel) => document.querySelector(sel);
const page = $('#page');

const state = {
  token: '',
  meta: null,
  recs: [],
  cid: sessionStorage.getItem('harlow.recording') || '',
  views: new Map(),
  checks: null,
  page: '',
  loadUI: { kind: '', q: '', shown: 300 },
  findUI: { level: '', open: new Set() },
  cacheUI: { show: '' },
  versus: null,
  checkText: '',
  checkResult: null,
};

// --- DOM helper; text is always set as text ----------------------------------
function h(tag, attrs, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v == null || v === false) continue;
    if (k === 'class') el.className = v;
    else if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else el.setAttribute(k, v === true ? '' : v);
  }
  for (const k of kids.flat(Infinity)) {
    if (k == null || k === false) continue;
    el.append(k instanceof Node ? k : String(k));
  }
  return el;
}

// --- API -----------------------------------------------------------------------
function withToken(path) {
  if (!state.token) return path;
  return path + (path.includes('?') ? '&' : '?') + 'token=' + encodeURIComponent(state.token);
}

class Unauthorized extends Error {}

async function api(path, opts) {
  const res = await fetch(withToken(path), { cache: 'no-store', ...(opts || {}) });
  if (res.status === 401) throw new Unauthorized();
  const body = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(body.error || res.statusText);
  return body;
}

const current = () => state.recs.find((c) => c.id === state.cid) || null;

// recording fetches one recording. It never changes, so once is enough.
async function recording(id) {
  if (!state.views.has(id)) {
    const v = await api(`/api/recordings/${id}`);
    v.of = Object.groupBy ? Object.groupBy(v.requests, (r) => r.page) : v.requests.reduce((m, r) => { (m[r.page] ||= []).push(r); return m; }, {});
    state.views.set(id, v);
  }
  return state.views.get(id);
}

function setCount(id, text, cls) {
  const el = $(`#n-${id}`);
  el.textContent = text;
  el.className = cls || '';
}

async function view() {
  if (!current()) return null;
  const v = await recording(state.cid);
  setCount('findings', num(v.findings.length), v.summary.bad ? 'bad' : '');
  setCount('hosts', num(v.hosts.length));
  return v;
}

async function checks() {
  if (!state.checks) state.checks = await api('/api/checks');
  return state.checks;
}

const checkFor = (code) => (state.checks || []).find((c) => c.code === code) || { code, level: 'warn', title: code, why: '', fix: '' };

// --- formatting ----------------------------------------------------------------
const num = (n) => Number(n || 0).toLocaleString('en');
const plural = (n, noun) => `${num(n)} ${noun}${n === 1 ? '' : 's'}`;
function size(n) {
  if (n < 0) return '–';
  if (n < 1000) return `${n} B`;
  if (n < 1e5) return `${Math.floor(n / 100) / 10} KB`;
  if (n < 1e6) return `${Math.floor(n / 1000)} KB`;
  return `${Math.floor(n / 1e5) / 10} MB`;
}
const saves = (f) => [f.millis >= 1 ? ms(f.millis) : '', f.bytes > 0 ? size(f.bytes) : ''].filter(Boolean).join(', ');

function show(...kids) {
  page.replaceChildren(...kids.flat(Infinity).filter((k) => k != null && k !== false));
}

// --- pieces ----------------------------------------------------------------------
function head(title, sub, ...right) {
  return h('header', { class: 'head' },
    h('div', {}, h('h1', {}, title), sub ? h('p', { class: 'sub' }, sub) : null),
    right.length ? h('div', {}, right) : null);
}

function noRecording() {
  setNav('');
  show(head('No recording yet', 'In the browser, open the developer tools, load the page with the Network panel open and save it as a HAR file.'),
    h('p', {}, h('a', { class: 'btn', href: '#/recordings' }, 'Open a recording')));
}

const LEVEL = { bad: 'serious', warn: 'warning', info: 'note' };
const level = (lv) => h('span', { class: `lv ${lv || 'none'}` }, LEVEL[lv] || 'fine');
const td = (content, cls) => h('td', { class: cls || '' }, content);
const requestHref = (r) => `#/load/${r.page}/${r.id}`;

function table(cols, rows) {
  return h('div', { class: 'scroll' }, h('table', {}, h('thead', {}, h('tr', {}, cols.map((c) => h('th', { class: c.num ? 'num' : '' }, c.label)))),
    h('tbody', {}, rows.length ? rows : h('tr', {}, h('td', { colspan: cols.length, class: 'muted' }, 'Nothing here.')))));
}

function kv(list) {
  return h('dl', { class: 'kv' }, list.filter(Boolean).map(([k, v]) => [h('dt', {}, k), h('dd', {}, v)]));
}

function seg(options, on, set) {
  return h('div', { class: 'seg', role: 'group' }, options.map(([k, label]) => h('button', { 'aria-pressed': String(on === k), onclick: () => set(k) }, label)));
}

// thing names what a finding is about, linked to where it can be seen.
function thing(f) {
  switch (f.kind) {
    case 'request': return h('a', { href: `#/load/${f.page}/${f.ref}`, class: 'mono' }, f.subject);
    case 'page': return h('a', { href: `#/load/${f.ref}` }, f.subject);
    default: return h('a', { href: '#/hosts', class: 'mono' }, f.subject);
  }
}

function legend() {
  return h('p', { class: 'legend' }, PHASES.map(([k, label]) => h('span', {}, swatch(k), label)), h('span', {}, swatch('cached'), 'from the browser\'s cache'),
    h('span', {}, h('span', { class: 'crit' }, 'marked'), ' the chain that held the first paint'));
}

// --- Load ------------------------------------------------------------------------
async function loadPage(arg, keep) {
  const v = await view();
  if (!v) return noRecording();
  setNav('load');
  if (!v.pages.length) return show(head(v.info.name, 'This recording holds no requests.'));
  const [pid, rid] = arg.split('/');
  const p = v.pages.find((x) => x.id === (pid || state.page)) || v.pages[0];
  state.page = p.id;
  const all = v.of[p.id];
  const open = rid && all.some((r) => r.id === rid) ? await api(`/api/recordings/${state.cid}/request?id=${encodeURIComponent(rid)}`) : null;
  const longest = Math.max(...v.pages.map((x) => x.finish), 1);
  const over = new Map(v.findings.filter((f) => f.code === 'over-budget' && f.ref === p.id).map((f) => [f.subject.slice(f.subject.lastIndexOf(': ') + 2), f]));
  const stat = (label, value, name) => {
    const f = over.get(name);
    return h('div', {}, h('dt', {}, label), h('dd', {}, value), f ? h('dd', { class: 'over' }, f.detail.replace(/^.*, the budget is/, 'budget')) : null);
  };
  const strip = h('div', { class: 'strip' }, v.pages.map((x) => h('a', { href: `#/load/${x.id}`, 'aria-current': x === p ? 'true' : null },
    h('div', { class: 'row' }, h('strong', { title: x.url }, x.title), h('span', { class: 'num' }, ms(x.load >= 0 ? x.load : x.finish))),
    h('div', { class: 'row small muted' }, h('span', {}, plural(x.requests, 'request')), h('span', {}, size(x.weight))), mini(v.of[x.id].slice(0, 80), longest))));
  const y = keep ? page.querySelector('.strip')?.scrollLeft : 0;
  const body = h('div', { class: `fall ${open ? 'open' : ''}` }, h('div', {}, fallOf(p, all, open)), open ? detailOf(open) : null);
  show(strip,
    h('section', {}, h('dl', { class: 'stats' },
      stat('First byte', ms(p.first_byte), 'first byte'), stat('Nothing blocks painting after', ms(p.unblocked)), stat('DOM ready', ms(p.dom_ready)), stat('Load', ms(p.load), 'load'),
      stat('Requests', num(p.requests), 'requests'), stat('Weight', size(p.weight), 'weight'), stat('Scripts', size((p.kinds.find((k) => k.kind === 'script') || { weight: 0 }).weight), 'scripts'),
      stat('Requests a day later', num(p.again + p.asked)))),
    h('section', {}, body));
  strip.scrollLeft = y || 0;
}

// fallOf is the waterfall with its filters.
function fallOf(p, all, open) {
  const ui = state.loadUI;
  const box = h('div', {});
  const filter = h('div', {});
  const input = h('input', { type: 'search', value: ui.q, placeholder: 'Host, path, status or finding', 'aria-label': 'Search requests' });
  const drawFilter = () => filter.replaceChildren(seg([['', ['All ', h('i', {}, num(all.length))]], ...p.kinds.map((k) => [k.kind, [`${k.kind} `, h('i', {}, `${num(k.requests)} · ${size(k.weight)}`)]])], p.kinds.some((k) => k.kind === ui.kind) ? ui.kind : '',
    (k) => { ui.kind = k; drawFilter(); draw(); }));
  const draw = () => {
    const q = ui.q.trim().toLowerCase();
    const kind = p.kinds.some((k) => k.kind === ui.kind) ? ui.kind : '';
    const hits = all.filter((r) => (!kind || r.kind === kind) && (!q || [r.id, r.url, String(r.status), r.proto, ...r.flags].some((t) => t.toLowerCase().includes(q))));
    box.replaceChildren(hits.length ? chart(p, hits.slice(0, ui.shown), open) : h('p', { class: 'muted' }, 'No request matches.'),
      hits.length > ui.shown ? h('p', {}, h('button', { onclick: () => { ui.shown += 300; draw(); } }, `Show more of ${num(hits.length)}`)) : '');
  };
  input.addEventListener('input', () => { ui.q = input.value; draw(); });
  drawFilter();
  draw();
  return [h('div', { class: 'bar' }, input, filter), box, legend()];
}

function chart(p, reqs, open) {
  const end = Math.max(p.finish, p.load, 1) * 1.02;
  const events = [['paint', p.unblocked], ['DOM', p.dom_ready], ['load', p.load]].filter(([, t]) => t > 0);
  const at = (el, t) => { el.style.left = `${(100 * t) / end}%`; return el; };
  // Labels of events close together are joined.
  const labels = [];
  for (const [name, t] of events) {
    const last = labels[labels.length - 1];
    if (last && (t - last.t) / end < 0.06) last.name += `, ${name}`;
    else labels.push({ name, t });
  }
  const names = reqs.map((r) => h('a', { href: requestHref(r), 'aria-current': open && open.id === r.id ? 'true' : null },
    h('span', { class: 'name', title: r.url }, h('span', { class: r.critical ? 'crit' : '' }, r.name), ' ', h('span', { class: 'muted small host' }, r.host)),
    h('span', { class: `num ${r.status >= 400 || !r.status ? 'bad-text' : 'muted'}` }, r.status || 'none'), h('span', { class: 'num muted' }, r.cached ? 'cached' : size(r.weight)), h('span', { class: 'num' }, ms(r.time))));
  const plot = h('div', { class: 'plot' }, waterfall(reqs, end, events));
  const box = h('div', { class: 'wf' },
    h('div', { class: 'colhead' }, h('span', {}, 'File'), h('span', { class: 'num' }, 'Status'), h('span', { class: 'num' }, 'Weight'), h('span', { class: 'num' }, 'Took')),
    h('div', { class: 'axis' }, steps(end).map((t, i) => at(h('span', { class: `tick ${i ? '' : 'first'} ${i % 2 ? 'even' : ''}` }, i ? ms(t) : '0'), t)),
      labels.map((l) => at(h('span', { class: `event ${l.t / end > 0.9 ? 'right' : ''}` }, l.name), l.t))),
    h('div', { class: 'names' }, names), plot);
  let tip = null;
  let row = -1;
  const leave = () => { tip?.remove(); tip = null; names[row]?.classList.remove('hover'); row = -1; };
  plot.addEventListener('pointermove', (e) => {
    const rect = plot.getBoundingClientRect();
    const i = Math.floor((e.clientY - rect.top) / ROW);
    if (!reqs[i]) return leave();
    if (i !== row) {
      leave();
      row = i;
      names[i].classList.add('hover');
      tip = tipOf(reqs[i]);
      plot.append(tip);
      tip.style.top = `${i > reqs.length / 2 ? i * ROW - tip.offsetHeight - 4 : (i + 1) * ROW + 4}px`;
    }
    tip.style.left = `${Math.min(Math.max(0, e.clientX - rect.left - 115), Math.max(0, rect.width - 232))}px`;
  });
  plot.addEventListener('pointerleave', leave);
  plot.addEventListener('click', () => { if (reqs[row]) location.hash = requestHref(reqs[row]); });
  return box;
}

function phaseList(r) {
  const parts = phasesOf(r);
  return h('div', { class: 'phases' }, PHASES.filter(([k]) => parts[k] >= 0.5).map(([k, label]) => [swatch(k), h('span', {}, label), h('span', { class: 'num' }, ms(parts[k]))]));
}

function tipOf(r) {
  return h('div', { class: 'tip' }, h('strong', {}, r.name), h('div', { class: 'muted' }, r.cached ? `from the ${r.cached} cache at ${ms(r.start)}` : `${ms(r.start)} to ${ms(r.start + r.time)}`), r.cached ? null : phaseList(r));
}

function headersOf(title, list) {
  return h('details', {}, h('summary', {}, `${title} (${list.length})`), h('dl', { class: 'headers mono' }, list.map((x) => h('div', {}, h('strong', {}, x.name), ': ', x.value))));
}

function detailOf(d) {
  return h('aside', { class: 'detail', 'aria-label': 'Request' },
    h('div', { class: 'row' }, h('h1', {}, d.name), h('a', { href: `#/load/${d.page}`, class: 'small' }, 'Close')),
    h('p', { class: 'small muted mono' }, `${d.method} ${d.url}`),
    h('section', {}, kv([
      ['Answer', `${d.status || 'none'} ${d.status_text || d.error || ''}`], ['Kind', [d.kind, d.blocking ? h('span', { class: 'tag' }, 'blocks painting') : null, d.third ? h('span', { class: 'tag' }, 'outside host') : null]],
      ['Weight', d.cached ? `nothing, from the ${d.cached} cache` : `${size(d.weight)}, ${size(d.size)} unpacked`], ['Protocol', [d.proto || '–', d.priority ? `, priority ${d.priority}` : '']], ['Server', h('span', { class: 'mono' }, d.ip || '–')], ['Cache', d.keep], ['Number', d.id],
    ])),
    h('section', {}, h('h2', {}, `${ms(d.time)} from ${ms(d.start)}`), phaseList(d)),
    d.findings.length ? h('section', {}, h('h2', {}, 'Findings'), h('ul', { class: 'flist' }, d.findings.map((f) => h('li', {}, level(f.level), h('div', {}, h('strong', {}, f.title), h('div', { class: 'muted small' }, f.detail)))))) : null,
    d.path.length > 1 ? h('section', {}, h('h2', {}, 'How the browser got here'), h('ol', { class: 'path' }, d.path.map((r) => h('li', {}, h('a', { href: requestHref(r) }, r.name), h('span', { class: 'muted small' }, ` ${r.host}, done at ${ms(r.start + r.time)}`))))) : null,
    h('section', {}, headersOf('Answer headers', d.headers), headersOf('Request headers', d.sent)));
}

// --- Findings ----------------------------------------------------------------------
async function findingsPage() {
  const v = await view();
  if (!v) return noRecording();
  setNav('findings');
  await checks();
  const ui = state.findUI;
  const sm = v.summary;
  const byID = new Map(v.requests.map((r) => [r.id, r]));
  const list = v.findings.filter((f) => !ui.level || f.level === ui.level);
  show(head(sm.bad ? 'Something is broken, unsafe or over budget' : sm.warn ? 'This could be faster' : 'Nothing to fix', 'Worst first. The last column is roughly what fixing it would save, on one page load or for one visitor.'),
    h('div', { class: 'bar' }, seg([['', ['All ', h('i', {}, num(v.findings.length))]], ...[['bad', 'Serious', sm.bad], ['warn', 'Warnings', sm.warn], ['info', 'Notes', sm.info]].map(([k, l, n]) => [k, [`${l} `, h('i', {}, num(n))]])], ui.level, (k) => { ui.level = k; route(true); })),
    list.length ? list.slice(0, 500).map((f) => {
      const c = checkFor(f.code);
      const key = `${state.cid} ${f.code} ${f.subject}`;
      const box = h('details', { class: 'find', open: ui.open.has(key) },
        h('summary', {}, level(f.level), h('div', {}, h('strong', {}, f.title), h('div', { class: 'muted small' }, f.detail)), h('div', {}, thing(f)), h('div', { class: 'num' }, saves(f))),
        h('div', { class: 'body' }, h('p', {}, c.why), h('p', {}, h('strong', {}, 'What to do: '), c.fix),
          f.requests.length ? h('div', { class: 'chips' }, f.requests.map((id) => h('a', { href: requestHref(byID.get(id)) }, `${id} ${byID.get(id).name}`)), f.count > f.requests.length ? h('span', { class: 'muted small' }, `and ${num(f.count - f.requests.length)} more`) : null) : null));
      box.addEventListener('toggle', () => (box.open ? ui.open.add(key) : ui.open.delete(key)));
      return box;
    }) : h('p', { class: 'muted' }, 'No findings here.'));
}

// --- Hosts -------------------------------------------------------------------------
async function hostsPage() {
  const v = await view();
  if (!v) return noRecording();
  setNav('hosts');
  const top = Math.max(...v.hosts.map((x) => x.weight), 1);
  const sm = v.summary;
  show(head('Where the page loads from', `${plural(sm.hosts, 'host')}. ${plural(sm.third, 'request')} and ${size(sm.third_weight)} of ${size(sm.weight)} come from outside hosts.`),
    table([{ label: 'Host' }, { label: 'Weight' }, { label: '', num: true }, { label: 'Requests', num: true }, { label: 'Protocol' }, { label: 'Connections', num: true }, { label: 'Spent connecting', num: true }, { label: 'Half waited at most', num: true }, { label: 'Longest wait', num: true }, { label: 'Longest in line', num: true }, { label: 'Worst' }],
      v.hosts.map((x) => h('tr', {}, td([h('span', { class: 'mono' }, x.host), x.third ? h('span', { class: 'tag' }, 'outside') : null, h('div', { class: 'muted small mono' }, x.ips.join(', '))]), td(meter(x.weight, top)), td(size(x.weight), 'num'),
        td(num(x.requests), 'num'), td(x.protos.join(', ') || '–'), td(num(x.connections), 'num'), td(ms(x.connecting), 'num'), td(ms(x.wait), 'num'), td(ms(x.max_wait), 'num'), td(ms(x.queue), 'num'), td(level(x.level))))));
}

// --- Cache -------------------------------------------------------------------------
async function cachePage() {
  const v = await view();
  if (!v) return noRecording();
  setNav('cache');
  const ui = state.cacheUI;
  const later = (f) => (!f.again ? 'none' : f.checked ? 'ask' : 'load');
  const has = { load: 0, ask: 0, none: 0 };
  for (const f of v.files) has[later(f)] += 1;
  const list = v.files.filter((f) => !ui.show || later(f) === ui.show);
  show(head('What browsers may keep', 'Every static file by how long it may be used without asking the server. A hollow dot means that no header says so and browsers guess.'),
    h('div', { class: 'bar' }, h('span', { class: 'muted' }, 'A day later:'), seg([['', 'All'], ['load', ['downloaded again ', h('i', {}, num(has.load))]], ['ask', ['asked for again ', h('i', {}, num(has.ask))]], ['none', ['kept ', h('i', {}, num(has.none))]]], ui.show, (k) => { ui.show = k; route(true); })),
    table([{ label: 'File' }, { label: 'Weight', num: true }, { label: h('span', { class: 'lifehead' }, LIFE.map(([l]) => h('span', {}, l))) }, { label: 'Headers say' }, { label: 'Downloads', num: true }, { label: 'From cache', num: true }, { label: 'Worst' }],
      list.slice(0, 500).map((f) => h('tr', {}, td([h('a', { href: `#/request/${f.request}`, class: 'mono' }, f.path), h('div', { class: 'muted small' }, f.host, f.third ? h('span', { class: 'tag' }, 'outside') : null)], 'wide'),
        td(size(f.weight), 'num'), td(lifetime(f)), td(f.keep), td(num(f.loads), 'num'), td(num(f.cached), 'num'), td(level(f.level))))));
}

// --- Compare -----------------------------------------------------------------------
async function comparePage() {
  if (!current()) return noRecording();
  setNav('compare');
  let q = state.versus;
  if (!q || !state.recs.some((r) => r.id === q.before) || !state.recs.some((r) => r.id === q.after)) {
    q = { before: state.recs[0].id, a: 'p1', after: state.recs[state.recs.length - 1].id, b: state.recs.length > 1 ? '' : 'p2' };
  }
  state.versus = q;
  const [va, vb] = [await recording(q.before), await recording(q.after)];
  if (!va.pages.length || !vb.pages.length) return show(head('Nothing to compare', 'One of these recordings holds no requests.'));
  if (!va.pages.some((p) => p.id === q.a)) q.a = 'p1';
  if (q.b && !vb.pages.some((p) => p.id === q.b)) q.b = '';
  const c = await api(`/api/compare?${new URLSearchParams(q)}`);
  q.b = c.after.id;
  const longest = Math.max(c.before.finish, c.after.finish, 1);
  const unit = (m, v) => (v < 0 ? '–' : m.unit === 'ms' ? ms(v) : m.unit === 'bytes' ? size(v) : num(v));
  const side = (title, v, rec, pg, p) => h('div', { class: 'pair' }, h('div', { class: 'bar' },
    h('select', { 'aria-label': `${title} recording`, onchange: (e) => { q[rec] = e.target.value; if (rec === 'before') q.b = ''; q[pg] = ''; if (pg === 'a') q.a = 'p1'; route(true); } }, state.recs.map((r) => h('option', { value: r.id, selected: r.id === q[rec] }, r.name))),
    h('select', { 'aria-label': `${title} page`, onchange: (e) => { q[pg] = e.target.value; if (pg === 'a') q.b = ''; route(true); } }, v.pages.map((x) => h('option', { value: x.id, selected: x.id === p.id }, x.title)))),
    h('div', { class: 'row small muted' }, h('span', {}, title), h('span', {}, `load ${ms(p.load)}`)), mini(v.of[p.id].slice(0, 80), longest));
  const list = c.changes.filter((x) => x.what !== 'same');
  show(h('div', { class: 'versus' }, side('Before', va, 'before', 'a', c.before), side('After', vb, 'after', 'b', c.after)), h('p', { class: 'legend' }, 'Both drawn on the same scale of time.', PHASES.map(([k, l]) => h('span', {}, swatch(k), l))),
    h('section', {}, table([{ label: 'Measure' }, { label: 'Before, after' }, { label: 'Before', num: true }, { label: 'After', num: true }, { label: 'Change', num: true }], c.measures.map((m) => {
      const change = m.before > 0 && m.after >= 0 ? Math.round(((m.after - m.before) / m.before) * 100) : null;
      return h('tr', {}, td(m.name[0].toUpperCase() + m.name.slice(1)), td(twin(m.before, m.after)), td(unit(m, m.before), 'num'), td(unit(m, m.after), 'num'), td(change == null ? '–' : h('strong', {}, `${change > 0 ? '+' : change < 0 ? '−' : ''}${Math.abs(change)}%`), 'num'));
    }))),
    h('section', {}, h('h2', {}, 'Files'), h('p', { class: 'sub small' }, `Largest change first. ${plural(c.changes.length - list.length, 'file')} stayed about the same. A hash in a name is written as *, so that a new build of a file is not taken for another file.`),
      table([{ label: 'What' }, { label: 'File' }, { label: 'Kind' }, { label: 'Weight before', num: true }, { label: 'After', num: true }, { label: 'Time before', num: true }, { label: 'After', num: true }], list.slice(0, 300).map((x) => h('tr', {},
        td(x.what), td(h('span', { class: 'mono' }, x.file), 'wide'), td(x.kind), td(size(x.before_weight), 'num'), td(size(x.after_weight), 'num'), td(ms(x.before_time), 'num'), td(ms(x.after_time), 'num'))))));
}

// --- Budget ------------------------------------------------------------------------
async function budgetPage() {
  setNav('budget');
  const b = await api('/api/budget');
  const text = h('textarea', { rows: 18, spellcheck: 'false', 'aria-label': 'Budget text' });
  text.value = state.checkText || b.text;
  const result = h('div', {});
  const tell = () => {
    const r = state.checkResult;
    result.replaceChildren(...(!r ? [] : [r.ok ? h('p', {}, 'Reads well. Save it to a file and start harlow with ', h('code', {}, '-budget'), '.') : h('p', { class: 'bad-text' }, r.error)]));
  };
  tell();
  const check = async () => {
    state.checkText = text.value;
    state.checkResult = await api('/api/budget/check', { method: 'POST', body: text.value }).catch((e) => ({ ok: false, error: e.message }));
    tell();
  };
  const draft = async () => {
    text.value = (await api(`/api/recordings/${state.cid}/draft`)).text;
    await check();
  };
  show(head(b.budget ? `In force: ${b.budget.source}` : 'No budget in force', b.budget ? 'Pages above a limit are serious findings. With harlow audit -fail-on bad they stop a build.' : 'A budget names the site\'s own hosts and says how long pages may take and how much they may weigh.'),
    h('div', { class: 'cols' },
      h('div', {}, h('h2', {}, 'Try a budget'), text, h('div', { class: 'bar' }, h('button', { class: 'primary', onclick: check }, 'Check it'), current() ? h('button', { onclick: draft }, 'Draft one from this recording') : null), result),
      h('div', {}, h('h2', {}, 'Statements'), table([{ label: 'Statement' }, { label: 'Meaning' }], [
        ['first-party HOST...', 'the site\'s own hosts; *.example.com covers all below'], ['third-party HOST...', 'outside hosts that may be used; any other is reported'],
        ['max-load 3s', 'the longest a page may take to load'], ['max-first-byte 900ms', 'the longest until the page starts to arrive'], ['max-requests 45', 'the most requests on a page'],
        ['max-weight 1.5MB', 'the most a page may weigh on the network'], ['max-script 400KB', 'the same for scripts; max-image for images'], ['max-hosts 8', 'the most hosts a page may use'],
        ['max-wait 600ms', 'the longest a server may think'], ['max-queue 300ms', 'the longest a request may wait in line'], ['max-blocking 1s', 'the longest files may hold the first paint'], ['max-depth 4', 'the most files in a row'],
        ['heavy-image 300KB', 'images above this are reported'], ['min-cache 7d', 'the shortest lifetime of static files'],
      ].map(([a, m]) => h('tr', {}, td(h('code', {}, a)), td(m)))))));
}

// --- Recordings --------------------------------------------------------------------
async function recordingsPage() {
  setNav('recordings');
  state.recs = await api('/api/recordings');
  renderPicker();
  const statusLine = h('p', { class: 'muted' });
  const input = h('input', { type: 'file', 'aria-label': 'HAR file' });
  const drop = h('label', { class: 'drop' }, 'Drop a .har file here, or click to choose one.', input);
  const upload = async (file) => {
    if (!file) return;
    statusLine.textContent = `Reading ${file.name}…`;
    try {
      const c = await api(`/api/recordings?name=${encodeURIComponent(file.name)}`, { method: 'POST', body: file });
      state.recs = await api('/api/recordings');
      pick(c.id);
      location.hash = '#/load';
    } catch (e) {
      statusLine.textContent = e.message;
    }
  };
  input.addEventListener('change', () => upload(input.files[0]));
  drop.addEventListener('dragover', (e) => { e.preventDefault(); drop.classList.add('over'); });
  drop.addEventListener('dragleave', () => drop.classList.remove('over'));
  drop.addEventListener('drop', (e) => { e.preventDefault(); drop.classList.remove('over'); upload(e.dataTransfer.files[0]); });
  show(state.meta.uploads ? [drop, statusLine] : h('p', { class: 'muted' }, 'Uploads are turned off for this panel (-max-upload 0). Start it with the files instead.'),
    h('section', {}, table([{ label: 'Recording' }, { label: 'Made with' }, { label: 'Pages', num: true }, { label: 'Requests', num: true }, { label: 'Report' }], state.recs.map((c) => h('tr', {},
      td([h('a', { href: '#/load', onclick: () => pick(c.id) }, c.name), h('div', { class: 'muted small' }, c.source)]), td(c.browser || c.creator || '–'), td(num(c.pages), 'num'), td(num(c.requests), 'num'),
      td(h('div', { class: 'actions' }, [['markdown', 'Markdown'], ['json', 'JSON'], ['table', 'Text']].map(([f, label]) => h('a', { href: withToken(`/api/recordings/${c.id}/report?format=${f}`) }, label)))))))),
    h('section', { class: 'prose' }, h('h2', {}, 'Make a recording'), h('p', {}, 'Open the developer tools, choose Network, load the page and save everything as HAR. Leave the cache on to see what returning visitors get. A HAR file holds cookies and answers in full: before you give one to somebody else, run ', h('code', {}, 'harlow scrub'), '.')));
}

// --- About -------------------------------------------------------------------------
async function aboutPage() {
  setNav('about');
  const m = state.meta || {};
  const all = await checks();
  show(h('div', { class: 'prose' },
    h('p', {}, `harlow ${m.version || ''} reads HAR files, the recordings browsers make of page loads, and works out what the page waited for.`),
    h('h2', {}, 'The marked chain'),
    h('p', {}, 'A browser paints nothing until the page, its style sheets and its plain scripts have arrived. harlow takes the last of these to finish and follows it back to the page, through every file that had to load first. Only a change on this chain makes the first paint come sooner.'),
    h('h2', {}, 'What is a guess'),
    h('p', {}, 'HAR files do not say which files block painting. harlow goes by the priority Chrome writes down; without it, only style sheets count. What a fix saves is an estimate: text shrinks by about 70% when compressed, and time won in one place may be spent waiting in another.'),
    h('h2', {}, 'Privacy'),
    h('p', {}, 'Bodies are skipped while reading, and cookies, credentials and secrets in URLs are masked. Nothing is written to disk or sent anywhere. The panel listens on loopback unless started with ', h('code', {}, '-listen-any'), ', which needs a token.')),
  h('section', {}, h('h2', {}, 'What it checks'), table([{ label: 'Level' }, { label: 'Finding' }, { label: 'Why it matters' }], all.map((c) => h('tr', {}, td(level(c.level)), td([h('strong', {}, c.title), c.budget ? h('span', { class: 'tag' }, 'needs a budget') : null, h('div', { class: 'mono small muted' }, c.code)]), td(c.why))))));
}

// --- token prompt -----------------------------------------------------------------------
function askToken() {
  const input = h('input', { type: 'password', placeholder: 'token', 'aria-label': 'API token' });
  const form = h('form', { class: 'token-form', onsubmit: (e) => { e.preventDefault(); state.token = input.value; sessionStorage.setItem('harlow.token', state.token); boot(); } },
    input, h('button', { class: 'btn primary', type: 'submit' }, 'Open'));
  show(head('Token needed', 'This panel was started with a token. Paste it to continue.'), form);
  input.focus();
}

// --- picker and navigation ---------------------------------------------------------
function pick(id) {
  if (state.cid !== id) state.page = '';
  state.cid = id;
  sessionStorage.setItem('harlow.recording', id);
  renderPicker();
}

function renderPicker() {
  if (!current() && state.recs.length) state.cid = state.recs[0].id;
  $('#rec-pick').replaceChildren(...(state.recs.length ? state.recs.map((c) => h('option', { value: c.id, selected: c.id === state.cid }, c.name)) : [h('option', { value: '' }, 'no recording')]));
}

$('#rec-pick').addEventListener('change', (e) => {
  pick(e.target.value);
  if (location.hash.startsWith('#/load/')) location.hash = '#/load';
  else route();
});

function setNav(name) {
  for (const a of document.querySelectorAll('.words a')) {
    if (a.dataset.page === name) a.setAttribute('aria-current', 'page');
    else a.removeAttribute('aria-current');
  }
}

let busy = false;
let again = false;

async function route(keep) {
  if (busy) { again = true; return; }
  busy = true;
  const [, name, ...rest] = (location.hash || '#/load').split('/');
  const arg = decodeURIComponent(rest.join('/'));
  const y = keep ? window.scrollY : 0;
  try {
    switch (name) {
      case 'findings': await findingsPage(); break;
      case 'hosts': await hostsPage(); break;
      case 'cache': await cachePage(); break;
      case 'compare': await comparePage(); break;
      case 'budget': await budgetPage(); break;
      case 'recordings': await recordingsPage(); break;
      case 'about': await aboutPage(); break;
      default: await loadPage(name === 'request' ? await pageOf(arg) : arg, keep);
    }
    if (keep) window.scrollTo(0, y);
  } catch (e) {
    if (e instanceof Unauthorized) askToken();
    else show(head('Something went wrong', e.message));
  } finally {
    busy = false;
    if (again) { again = false; route(true); }
  }
}

// pageOf turns a request's id into the page and request to open.
async function pageOf(id) {
  const v = await view();
  const r = v && v.requests.find((x) => x.id === id);
  return r ? `${r.page}/${r.id}` : '';
}

const place = () => (location.hash || '#/load').split('/').slice(1, 3).join('/');
let lastPlace = place();
window.addEventListener('hashchange', () => {
  // Opening a request leaves the waterfall where it is.
  const now = place();
  const same = now === lastPlace || (now.startsWith('load') && lastPlace.startsWith('load'));
  route(same);
  if (!same) { page.focus({ preventScroll: true }); window.scrollTo(0, 0); }
  lastPlace = now;
});

function onRecordings(list) {
  const had = state.recs.length;
  state.recs = list;
  renderPicker();
  // The first recording fills an empty panel; later ones wait to be picked.
  if (!had && list.length) route();
}

function stream() {
  const conn = $('#conn');
  const es = new EventSource(withToken('/api/stream'));
  es.addEventListener('hello', (e) => { conn.className = 'conn on'; conn.title = 'connected'; onRecordings(JSON.parse(e.data)); });
  es.addEventListener('recordings', (e) => onRecordings(JSON.parse(e.data)));
  es.onerror = () => { conn.className = 'conn off'; conn.title = 'reconnecting'; };
}

async function boot() {
  const params = new URLSearchParams(location.search);
  state.token = params.get('token') || sessionStorage.getItem('harlow.token') || state.token;
  if (params.get('token')) {
    sessionStorage.setItem('harlow.token', state.token);
    history.replaceState(null, '', location.pathname + location.hash);
  }
  try {
    state.meta = await api('/api/meta');
  } catch (e) {
    if (e instanceof Unauthorized) return askToken();
    show(head('Cannot reach harlow', e.message));
    return;
  }
  state.recs = state.meta.recordings;
  renderPicker();
  stream();
  route();
}

boot();
