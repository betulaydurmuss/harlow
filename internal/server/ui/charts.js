// Charts drawn as SVG. Shapes stretch with the page; text is HTML beside
// them, so that it stays sharp.
const NS = 'http://www.w3.org/2000/svg';

export function s(tag, attrs, ...kids) {
  const el = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs || {})) if (v != null) el.setAttribute(k, v);
  el.append(...kids.flat(Infinity).filter(Boolean));
  return el;
}

// The four phases people can act on: waiting in line, opening a
// connection, waiting for the server, and the download.
export const PHASES = [['queue', 'waiting to be sent'], ['connect', 'connecting'], ['wait', 'waiting for the server'], ['receive', 'downloading']];

export function phasesOf(r) {
  const p = r.phases;
  return { queue: p.queue, connect: p.dns + p.connect + p.tls, wait: p.send + p.wait, receive: p.receive };
}

export function ms(v) {
  if (v < 0) return '–';
  if (v < 999.5) return `${Math.round(v)} ms`;
  if (v < 9950) return `${(v / 1000).toFixed(1)} s`;
  return `${Math.round(v / 1000)} s`;
}

// bars draws one request's phases from its start; the parts are at least
// as long as the whole says.
function bars(r, x, y, height) {
  if (r.cached) return [s('rect', { class: 'cached', 'vector-effect': 'non-scaling-stroke', x: x(r.start), y: y + 1, width: Math.max(3, x(r.start + r.time) - x(r.start)), height: height - 2 })];
  const parts = phasesOf(r);
  const out = [];
  let at = r.start;
  for (const [k] of PHASES) {
    if (parts[k] > 0) out.push(s('rect', { class: k, x: x(at), y, width: Math.max(0.4, x(at + parts[k]) - x(at)), height }));
    at += parts[k];
  }
  if (!out.length) out.push(s('rect', { class: 'queue', x: x(r.start), y, width: Math.max(3, x(r.start + r.time) - x(r.start)), height }));
  return out;
}

// steps picks round times for an axis up to end.
export function steps(end) {
  const raw = Math.max(end, 1) / 6;
  const ten = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 5, 10].map((n) => n * ten).find((n) => n >= raw);
  const out = [];
  for (let t = 0; t < end; t += step) out.push(t);
  return out;
}

export const ROW = 24;

// waterfall draws the bars of reqs, one row each, with lines from each
// request on the critical chain to the one it brought about.
export function waterfall(reqs, end, events) {
  const W = 1000;
  const H = reqs.length * ROW;
  const x = (t) => (t / end) * W;
  const at = new Map(reqs.map((r, i) => [r.id, i]));
  const line = (cls, t) => s('line', { class: cls, 'vector-effect': 'non-scaling-stroke', x1: x(t), x2: x(t), y1: 0, y2: H });
  const links = [];
  for (const [i, r] of reqs.entries()) {
    const p = at.get(r.parent);
    if (!r.critical || p == null) continue;
    const from = reqs[p];
    const px = x(Math.min(from.start + from.time, r.start));
    links.push(s('path', { class: 'link', 'vector-effect': 'non-scaling-stroke', d: `M${px} ${p * ROW + 18} V${i * ROW + ROW / 2} H${Math.max(px, x(r.start))}` }));
  }
  return s('svg', { viewBox: `0 0 ${W} ${H}`, preserveAspectRatio: 'none', role: 'img', 'aria-label': `Waterfall of ${reqs.length} requests over ${ms(end)}` },
    steps(end).map((t) => line('grid', t)), events.map(([, t]) => line('event-line', t)),
    reqs.map((r, i) => bars(r, x, i * ROW + 6, 12)), links);
}

// mini draws a page load small, on a scale shared with its neighbours.
export function mini(reqs, end) {
  const rows = Math.max(reqs.length, 16);
  const x = (t) => (t / end) * 300;
  return s('svg', { viewBox: `0 0 300 ${rows * 3}`, preserveAspectRatio: 'none', 'aria-hidden': 'true' }, reqs.map((r, i) => bars(r, x, i * 3, 2.2)));
}

export function swatch(kind) {
  return s('svg', { viewBox: '0 0 14 10', 'aria-hidden': 'true' }, s('rect', { class: kind, x: 1, y: 1, width: 12, height: 8 }));
}

export function meter(v, top) {
  return s('svg', { class: 'meter', viewBox: '0 0 150 9', 'aria-hidden': 'true' }, s('rect', { width: Math.max(v > 0 ? 1.5 : 0, (150 * v) / Math.max(top, 1)), height: 9, rx: 1 }));
}

// Lifetimes from a minute to a year lie on a scale of powers.
export const LIFE = [['none', 0], ['1 min', 60], ['1 hour', 3600], ['1 day', 86400], ['1 month', 2592000], ['1 year', 31536000]];

export function lifetime(f) {
  const W = 330;
  const place = (sec) => {
    if (sec < 30) return 8;
    const last = LIFE.length - 1;
    let i = LIFE.findLastIndex(([, v]) => v <= sec);
    if (i >= last) return W - 12;
    const lo = Math.max(LIFE[i][1], 1);
    const part = i === 0 ? sec / 60 : Math.log(sec / lo) / Math.log(LIFE[i + 1][1] / lo);
    return 8 + ((W - 20) / last) * (i + part);
  };
  return s('svg', { class: 'life', viewBox: `0 0 ${W} 16`, role: 'img', 'aria-label': f.keep }, s('line', { x1: 8, x2: W - 12, y1: 8, y2: 8 }),
    LIFE.map((_, i) => s('line', { x1: 8 + ((W - 20) / 5) * i, x2: 8 + ((W - 20) / 5) * i, y1: 5, y2: 11 })),
    s('circle', { class: f.said ? 'dot' : 'guess', cx: place(f.lifetime), cy: 8, r: 4.5 }));
}

// twin draws a number before, in grey, and after, in black.
export function twin(before, after) {
  const top = Math.max(before, after, 1);
  return s('svg', { class: 'twin', viewBox: '0 0 260 18', 'aria-hidden': 'true' },
    s('rect', { class: 'was', y: 1, width: (260 * Math.max(before, 0)) / top, height: 7 }), s('rect', { class: 'is', y: 10, width: (260 * Math.max(after, 0)) / top, height: 7 }));
}
