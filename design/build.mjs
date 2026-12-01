#!/usr/bin/env node
// Builds the static dashboard mockups into design/out/*.html (one self-contained file per screen).
// Run: node design/build.mjs
// Every figure on a screen is computed from the sample data below; the asserts keep the copies in agreement.
import assert from 'node:assert/strict';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const DIR = dirname(fileURLToPath(import.meta.url));
const OUT = join(DIR, 'out');
const css = readFileSync(join(DIR, 'styles.css'), 'utf8');
const FIGMA = join(OUT, 'figma');
const cssDesktop = css.slice(0, css.indexOf('/* ---------- tablet and phone'));
mkdirSync(FIGMA, { recursive: true });

// ------------------------------------------------------------------ sample data
const NOW = '11:42';
const TODAY = 'Thu 3 Dec';
const OWNER = { name: 'Sam Rivera', business: 'Northlane Studio', address: '418 Cedar Street, Austin, TX 78701', alias: 'hello@northlane.example', booking: 'northlane.example/call' };

const funnel = [
  { stage: 'Found', n: 412 }, { stage: 'Qualified', n: 131 }, { stage: 'Contacted', n: 96 },
  { stage: 'Replied', n: 11 }, { stage: 'Positive', n: 4 }, { stage: 'Call booked', n: 2 },
];
const campaigns = [
  { name: 'Austin clinics', where: 'US, email on', enrolled: 58, contacted: 44, replied: 6, positive: 3, waiting: 3 },
  { name: 'Austin home services', where: 'US, email on', enrolled: 47, contacted: 38, replied: 4, positive: 1, waiting: 2 },
  { name: 'Toronto clinics', where: 'Canada, published addresses only', enrolled: 19, contacted: 14, replied: 1, positive: 0, waiting: 1 },
];
const sum = (rows, k) => rows.reduce((a, r) => a + r[k], 0);
const approvals = { sequences: 6, replies: 2 };
const waiting = approvals.sequences + approvals.replies;

// Ramp: 5 a day rising to 20 over 21 days, weekdays only. Day index 0 is Fri 20 Nov; today is index 13.
const cap = (d) => (d >= 21 ? 20 : Math.round(5 + (15 * d) / 21));
const rampDays = Array.from({ length: 21 }, (_, d) => ({ d, weekend: [1, 2, 8, 9, 15, 16].includes(d), cap: cap(d) }));
const sentByDay = { 0: 5, 3: 7, 4: 8, 5: 9, 6: 9, 7: 10, 10: 12, 11: 13, 12: 14, 13: 9 };
const TODAY_IDX = 13;
const sentToday = sentByDay[TODAY_IDX];
const capToday = cap(TODAY_IDX);
const followUpsToday = 6;

// Model spend in cents per day, 4 Nov to 3 Dec (30 days). The bot first ran on 17 Nov.
const spend = [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4, 11, 14, 18, 0, 0, 29, 31, 34, 33, 37, 1, 0, 50, 52, 58, 14];
const spendTasks = [
  { task: 'Drafting sequences', calls: 143, cents: 283 }, { task: 'Scoring leads', calls: 281, cents: 92 },
  { task: 'Drafting replies', calls: 7, cents: 9 }, { task: 'Classifying replies', calls: 9, cents: 2 },
];
const spendModels = [
  { model: 'anthropic/claude-haiku-5.5', use: 'Drafting sequences and replies', cents: 283 + 9 },
  { model: 'deepseek/deepseek-chat', use: 'Scoring and classifying', cents: 92 + 2 },
];
const BUDGET = 100;
const spend30 = spend.reduce((a, b) => a + b, 0);
const spendToday = spend.at(-1);

const replyClasses = [['Interested', 4], ['Question', 1], ['Not now', 2], ['Not interested', 2], ['Stop', 2]];

// The figures that must agree.
assert.equal(sum(campaigns, 'contacted'), funnel[2].n);
assert.equal(sum(campaigns, 'replied'), funnel[3].n);
assert.equal(sum(campaigns, 'positive'), funnel[4].n);
assert.equal(sum(campaigns, 'waiting'), approvals.sequences);
assert.ok(sum(campaigns, 'enrolled') <= funnel[1].n);
assert.equal(Object.values(sentByDay).reduce((a, b) => a + b, 0), funnel[2].n);
assert.equal(capToday, 14);
assert.equal(spend.length, 30);
assert.equal(spend30, 386);
assert.equal(sum(spendTasks, 'cents'), spend30);
assert.equal(sum(spendModels, 'cents'), spend30);
assert.equal(replyClasses.reduce((a, [, n]) => a + n, 0), funnel[3].n);
assert.equal(replyClasses[0][1], funnel[4].n);

// ------------------------------------------------------------------ helpers
const esc = (s) => String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
const money = (cents) => `$${(Math.round(cents) / 100).toFixed(2)}`;
const n = (v) => v.toLocaleString('en-US');
const paras = (t) => esc(t).split('\n\n').map((x) => `<p>${x.replace(/\n/g, '<br>')}</p>`).join('');
const pct = (a, b) => `${Math.round((a / b) * 100)}%`;

const ICONS = {
  overview: '<rect x="2.5" y="2.5" width="4.5" height="4.5" rx="1"/><rect x="9" y="2.5" width="4.5" height="4.5" rx="1"/><rect x="2.5" y="9" width="4.5" height="4.5" rx="1"/><rect x="9" y="9" width="4.5" height="4.5" rx="1"/>',
  approvals: '<rect x="2.5" y="2.5" width="11" height="11" rx="2"/><path d="M5.5 8.2l1.8 1.8 3.4-3.6"/>',
  inbox: '<path d="M2.5 9.5l1.6-5.2a1 1 0 0 1 1-.8h5.8a1 1 0 0 1 1 .8l1.6 5.2v2.5a1 1 0 0 1-1 1h-9a1 1 0 0 1-1-1z"/><path d="M2.5 9.5h3l.8 1.5h3.4l.8-1.5h3"/>',
  leads: '<circle cx="6" cy="5.5" r="2.3"/><path d="M2 13c.4-2.2 2-3.5 4-3.5s3.6 1.3 4 3.5"/><path d="M10.5 3.6a2.3 2.3 0 0 1 0 3.9M11.8 9.8c1.2.5 2 1.6 2.2 3.2"/>',
  campaigns: '<path d="M3.5 14V2.5"/><path d="M3.5 3h8l-1.6 2.8 1.6 2.7h-8"/>',
  channels: '<rect x="2" y="3.5" width="12" height="9" rx="1.5"/><path d="M2.5 4.5l5.5 4 5.5-4"/>',
  costs: '<path d="M3.5 13V8.5M8 13V3M12.5 13V6"/>',
  system: '<path d="M1.5 8h3l1.7-4.5 3 9L11 8h3.5"/>',
  settings: '<path d="M2.5 5h5M11.5 5h2M2.5 11h2M8.5 11h5"/><circle cx="9.5" cy="5" r="1.7"/><circle cx="6.5" cy="11" r="1.7"/>',
  search: '<circle cx="7" cy="7" r="4.2"/><path d="M10.2 10.2l3.3 3.3"/>',
  chevron: '<path d="M4.5 6.5L8 10l3.5-3.5"/>',
  menu: '<path d="M2.5 4.5h11M2.5 8h11M2.5 11.5h11"/>',
  fleet: '<path d="M8 2.5l5.5 3L8 8.5 2.5 5.5z"/><path d="M2.5 9l5.5 3 5.5-3"/>',
  resources: '<rect x="2.5" y="3" width="11" height="4" rx="1"/><rect x="2.5" y="9" width="11" height="4" rx="1"/><path d="M5 5h.01M5 11h.01"/>',
  plus: '<path d="M8 3.5v9M3.5 8h9"/>',
  brief: '<rect x="3" y="2" width="10" height="12" rx="1.5"/><path d="M5.5 5.5h5M5.5 8h5M5.5 10.5h3"/>',
  strategy: '<circle cx="4.5" cy="4.5" r="1.8"/><circle cx="11.5" cy="11.5" r="1.8"/><path d="M6.3 4.5h3.2a2 2 0 0 1 2 2v3.2"/>',
  posts: '<path d="M3 3.5h10a1 1 0 0 1 1 1v6a1 1 0 0 1-1 1H6.5L3 14V4.5a1 1 0 0 1 1-1z"/><path d="M5.5 6.3h5M5.5 8.7h3.5"/>',
  publishing: '<circle cx="4.5" cy="8" r="1.8"/><circle cx="11.5" cy="4.5" r="1.8"/><circle cx="11.5" cy="11.5" r="1.8"/><path d="M6.2 7.2l3.6-1.9M6.2 8.8l3.6 1.9"/>',
  environments: '<rect x="2" y="3" width="12" height="10" rx="1.5"/><path d="M2 6.2h12M4.5 4.6h.01M6.5 4.6h.01"/>',
  suggestions: '<path d="M6 12.5h4M6.8 14h2.4M8 2.2a4.3 4.3 0 0 1 2.6 7.7c-.5.4-.8 1-.8 1.6H6.2c0-.6-.3-1.2-.8-1.6A4.3 4.3 0 0 1 8 2.2z"/>',
  experiments: '<path d="M2.5 8h3.5l2.5-3.5h5M6 8l2.5 3.5h5"/><path d="M12 3l1.5 1.5L12 6M12 10l1.5 1.5L12 13"/>',
  quality: '<path d="M8 2.2l5 2v3.6c0 3.1-2.1 5.2-5 6.2-2.9-1-5-3.1-5-6.2V4.2z"/><path d="M5.8 8.1l1.5 1.5 3-3.1"/>',
};
const icon = (name, size = 16) =>
  `<svg width="${size}" height="${size}" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${ICONS[name]}</svg>`;
// The product's mark: a ring that opens where a stroke leaves it. Outbound.
const mark = (size = 20) =>
  `<svg width="${size}" height="${size}" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M10 3a7 7 0 1 0 7 7"/><path d="M10.5 9.5L17 3M12.5 3H17v4.5"/></svg>`;

const pill = (text, cls = '') => `<span class="pill ${cls}">${esc(text)}</span>`;
const STAGE_PILL = { Found: '', Qualified: '', Contacted: '', Replied: 'data', Positive: 'pos', 'Call booked': 'pos', Disqualified: '', 'Do not contact': 'neg', Lost: '' };
const stagePill = (s) => pill(s, STAGE_PILL[s] ?? '');
const CLASS_PILL = { Interested: 'pos', Question: 'data', 'Not now': '', 'Not interested': '', Stop: 'neg', Bounce: 'neg' };

// Sequence strip: the product's own element. A 10-day line with a mark for each step.
const MARK = {
  sent: (x, y) => `<circle cx="${x}" cy="${y}" r="4.5" style="fill:var(--text)"/>`,
  planned: (x, y) => `<circle cx="${x}" cy="${y}" r="3.75" style="fill:var(--surface);stroke:var(--text);stroke-width:1.5"/>`,
  cancelled: (x, y) => `<path d="M${x - 3} ${y - 3}l6 6M${x + 3} ${y - 3}l-6 6" style="stroke:var(--faint);stroke-width:1.5;stroke-linecap:round"/>`,
  reply: (x, y) => `<rect x="${x - 4}" y="${y - 4}" width="8" height="8" rx="1.5" transform="rotate(45 ${x} ${y})" style="fill:var(--data)"/>`,
};
const MARK_LABEL = { sent: 'Sent', planned: 'Planned', reply: 'Reply', cancelled: 'Cancelled' };
function strip(marks, width = 168) {
  const x = (day) => 8 + (day * (width - 16)) / 10;
  return `<svg width="${width}" height="20" viewBox="0 0 ${width} 20" role="img" aria-label="${esc(marks.map((m) => `${MARK_LABEL[m.kind]} day ${m.day}`).join(', '))}">
    <path d="M${x(0)} 10H${x(10)}" style="stroke:var(--grid);stroke-width:2;stroke-linecap:round"/>${marks.map((m) => MARK[m.kind](x(m.day), 10)).join('')}</svg>`;
}
const stripLegend = (kinds) =>
  `<div class="legend">${kinds.map((k) => `<span><svg width="12" height="12" viewBox="0 0 12 12">${MARK[k](6, 6)}</svg>${MARK_LABEL[k]}</span>`).join('')}</div>`;

const kpis = (cells) =>
  `<div class="kpis" style="grid-template-columns:repeat(${cells.length},minmax(0,1fr))">${cells
    .map((c) => `<div class="kpi ${c.lead ? 'lead' : ''}"><div class="k">${c.k}</div><div class="v ${c.money ? 'money' : ''}">${c.v}</div><div class="c">${c.c}</div></div>`)
    .join('')}</div>`;

const card = (title, body, { right = '', flush = false } = {}) =>
  `<section class="card"><div class="card-h"><h2>${title}</h2>${right}</div><div class="card-b ${flush ? 'flush' : ''}">${body}</div></section>`;

const table = (head, rows, { foot = '' } = {}) =>
  `<table><thead><tr>${head.map((h) => `<th class="${h.cls ?? ''}">${h.t}</th>`).join('')}</tr></thead><tbody>${rows
    .map((r) => `<tr class="${r.cls ?? ''}">${r.cells.map((c, i) => `<td class="${head[i].cls ?? ''} ${i === 0 ? 'id' : ''}">${c}</td>`).join('')}</tr>`)
    .join('')}${foot}</tbody></table>`;

const POSTS_PER_WEEK = 5;
const NAV = [
  ['overview', 'Overview', 'overview.html'],
  ['approvals', 'Approvals', 'approvals.html', waiting],
  ['inbox', 'Inbox', 'inbox.html', approvals.replies],
  ['leads', 'Leads', 'leads.html'],
  ['campaigns', 'Campaigns', 'campaign.html'],
];
const NAV_R5 = [
  ['overview', 'Overview', 'overview.html'],
  ['approvals', 'Approvals', 'approvals.html', waiting],
  ['posts', 'Posts', 'posts.html', POSTS_PER_WEEK],
  ['inbox', 'Inbox', 'inbox.html', approvals.replies],
  ['leads', 'Leads', 'leads.html'],
  ['campaigns', 'Campaigns', 'campaign.html'],
];
const NAV_BOT = [['channels', 'Channels', 'channels.html'], ['costs', 'Costs', 'costs.html'], ['system', 'System', 'system.html']];
const NAV_BOT_R4 = [['brief', 'Brief', 'brief.html'], ['strategy', 'Strategy', 'strategy.html'], ...NAV_BOT];
const navLink = (current) => ([id, label, href, count]) =>
  `<a href="${href}" ${id === current ? 'aria-current="page"' : ''}>${icon(id)}<span>${label}</span>${count ? `<span class="count">${count}</span>` : ''}</a>`;
const botSide = (current) => `
    <a class="brand" href="fleet.html">${mark()}<b>Outreach</b></a>
    <p class="scope small muted">${esc(BOT_NAME)}</p>
    <nav class="nav" aria-label="Fleet" style="margin-bottom:12px">${navLink(current)(['fleet', 'All bots', 'fleet.html'])}</nav>
    <nav class="nav" aria-label="Main">${NAV.map(navLink(current)).join('')}</nav>
    <p class="nav-label">The bot</p>
    <nav class="nav" aria-label="The bot">${NAV_BOT_R4.map(navLink(current)).join('')}</nav>
    <div class="side-foot">
      <nav class="nav" aria-label="Settings">${navLink(current)(['settings', 'Settings', 'settings.html'])}</nav>
      <p class="status-row small muted"><span class="dot"></span>Running since 08:02</p>
    </div>`;
const botSideR5 = (current) => `
    <a class="brand" href="fleet.html">${mark()}<b>Outreach</b></a>
    <p class="scope small muted">${esc(BOT_NAME)}</p>
    <nav class="nav" aria-label="Fleet" style="margin-bottom:12px">${navLink(current)(['fleet', 'All bots', 'fleet.html'])}</nav>
    <nav class="nav" aria-label="Main">${NAV_R5.map(navLink(current)).join('')}</nav>
    <p class="nav-label">The bot</p>
    <nav class="nav" aria-label="The bot">${NAV_BOT_R4.map(navLink(current)).join('')}</nav>
    <div class="side-foot">
      <nav class="nav" aria-label="Settings">${navLink(current)(['settings', 'Settings', 'settings.html'])}</nav>
      <p class="status-row small muted"><span class="dot"></span>Running since 08:02</p>
    </div>`;

const BOT_NAME = 'Web clients, Austin';
function page(file, { nav, title, body, theme = 'light', side = '' }) {
  const html = `<!doctype html>
<html lang="en" data-theme="${theme}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${esc(title)} | Outreach</title>
<link rel="preconnect" href="https://fonts.googleapis.com"><link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link href="https://fonts.googleapis.com/css2?family=Geist:wght@400;500;700&family=Geist+Mono:wght@400;500&display=swap" rel="stylesheet">
<style>${css}</style>
</head>
<body>
<div class="app">
  <aside class="side">${side || `
    <a class="brand" href="fleet.html">${mark()}<b>Outreach</b></a>
    <p class="scope small muted">${esc(BOT_NAME)}</p>
    <nav class="nav" aria-label="Fleet" style="margin-bottom:12px">${navLink(nav)(['fleet', 'All bots', 'fleet.html'])}</nav>
    <nav class="nav" aria-label="Main">${NAV.map(navLink(nav)).join('')}</nav>
    <p class="nav-label">The bot</p>
    <nav class="nav" aria-label="The bot">${NAV_BOT.map(navLink(nav)).join('')}</nav>
    <div class="side-foot">
      <nav class="nav" aria-label="Settings">${navLink(nav)(['settings', 'Settings', 'settings.html'])}</nav>
      <p class="status-row small muted"><span class="dot"></span>Running since 08:02</p>
    </div>`}
  </aside>
  <div>
    <header class="topbar"><a class="brand" href="overview.html">${mark()}<b>Outreach</b></a><button class="btn text" aria-label="Open menu">${icon('menu', 20)}</button></header>
    <main class="canvas">${body}</main>
  </div>
</div>
</body>
</html>`;
  writeFileSync(join(OUT, file), html);
  // Figma import: the same screen fixed at desktop width, without the tablet and phone rules.
  writeFileSync(join(FIGMA, file), html.replace(css, `${cssDesktop}\nhtml, body { width: 1440px; }\n.side, .queue { position: static; height: auto; }`));
}

const titleRow = (h1, sub, actions = '') =>
  `<div class="title-row"><div><h1>${h1}</h1><p class="sub">${sub}</p></div>${actions ? `<div class="actions">${actions}</div>` : ''}</div>`;
const seg = (items, on) => `<div class="seg" role="group">${items.map((t) => `<span aria-pressed="${t === on}">${t}</span>`).join('')}</div>`;
const select = (label) => `<span class="select">${esc(label)}${icon('chevron')}</span>`;
const field = (label, value, { area = false, mono = false } = {}) =>
  `<div class="field"><label>${label}</label><span class="${area ? 'area' : 'input'} ${mono ? 'mono' : ''}">${esc(value)}</span></div>`;

// ------------------------------------------------------------------ Overview
function overviewBody() {
  const rows = funnel
    .map((f, i) => {
      const prev = funnel[i - 1];
      let conv = 'across 3 campaigns';
      if (prev) conv = prev.n >= 20 ? `${pct(f.n, prev.n)} of ${prev.stage.toLowerCase()}` : `${f.n} of ${prev.n}, too few to say`;
      return `<span>${f.stage}</span><span><i class="bar" style="width:${Math.max((f.n / funnel[0].n) * 100, 0.6)}%"></i></span><span class="n">${n(f.n)}</span><span class="conv">${conv}</span>`;
    })
    .join('');
  const camp = table(
    [{ t: 'Campaign' }, { t: 'Enrolled', cls: 'num opt' }, { t: 'Contacted', cls: 'num' }, { t: 'Replied', cls: 'num' }, { t: 'Positive', cls: 'num opt' }, { t: 'To approve', cls: 'num opt' }],
    campaigns.map((c) => ({
      cells: [`${c.name}<span class="two">${c.where}</span><span class="m-sub">${c.enrolled} enrolled, ${c.positive} positive, ${c.waiting} to approve</span>`, c.enrolled, c.contacted, c.replied, c.positive, c.waiting],
    })),
    {
      foot: `<tr><td class="muted">All campaigns</td><td class="num opt">${sum(campaigns, 'enrolled')}</td><td class="num">${sum(campaigns, 'contacted')}</td><td class="num">${sum(campaigns, 'replied')}</td><td class="num opt">${sum(campaigns, 'positive')}</td><td class="num opt">${sum(campaigns, 'waiting')}</td></tr>`,
    },
  );
  const flights = [
    ['Harbour Dental Studio', [{ day: 0, kind: 'sent' }, { day: 3, kind: 'reply' }, { day: 4, kind: 'cancelled' }, { day: 10, kind: 'cancelled' }]],
    ['Tidewater Auto Repair', [{ day: 0, kind: 'sent' }, { day: 4, kind: 'sent' }, { day: 10, kind: 'planned' }]],
    ['Juniper Yoga Loft', [{ day: 0, kind: 'sent' }, { day: 4, kind: 'planned' }, { day: 10, kind: 'planned' }]],
    ['Oak & Ember Barbers', [{ day: 0, kind: 'sent' }, { day: 4, kind: 'planned' }, { day: 10, kind: 'planned' }]],
    ['Lakeshore Veterinary Clinic', [{ day: 0, kind: 'sent' }, { day: 4, kind: 'sent' }, { day: 10, kind: 'sent' }]],
  ];
  return `
${titleRow('Overview', `<b>${approvals.replies} replies are waiting on you.</b> Harbour Dental Studio asked for a call 38 minutes ago.`, `<a class="btn secondary" href="#">Pause sending</a><a class="btn primary" href="approvals.html">Review ${approvals.sequences} drafts</a>`)}
<div class="scope-row">${seg(['7 days', '30 days'], '30 days')}<span class="stamp">Updated ${NOW}</span></div>
<!-- grid: 1440 - 240 sidebar - 2 x 32 gutter = 1136 = 740 + 12 + 384 -->
<div class="cols" style="grid-template-columns:minmax(0,1fr) 384px">
  <div class="stack">
    ${kpis([
      { lead: true, k: 'Waiting on you', v: waiting, c: `${approvals.sequences} sequences, ${approvals.replies} replies` },
      { k: 'First contacts today', v: `${sentToday}<small>of ${capToday}</small>`, c: 'ramp day 14 of 21' },
      { k: 'Replies, 30 days', v: funnel[3].n, c: `${pct(funnel[3].n, funnel[2].n)} of ${funnel[2].n} contacted` },
      { money: true, k: 'Model spend today', v: `${money(spendToday)}<small>of ${money(BUDGET)}</small>`, c: `${money(spend30)} in 30 days` },
    ])}
    ${card('Pipeline, last 30 days', `<div class="funnel">${rows}</div>`, { right: '<span class="small muted">Leads that reached each stage</span>' })}
    ${card('Campaigns', camp, { flush: true, right: '<a class="btn text sm" href="campaign.html">View all</a>' })}
  </div>
  <div class="stack">
    <section class="card"><div class="card-h"><h2>Needs you</h2></div><div class="card-b flush"><div class="rows">
      <a href="approvals.html"><span><b style="font-weight:500">${approvals.sequences} sequences to approve</b><br><span class="small muted">Oldest has waited 3 h 10 m</span></span><span class="end btn outline sm">Review</span></a>
      <a href="inbox.html"><span><b style="font-weight:500">${approvals.replies} replies to answer</b><br><span class="small muted">1 asks for a call, 1 asks about price</span></span><span class="end btn outline sm">Open</span></a>
      <a href="channels.html"><span><b style="font-weight:500">1 send to check</b><br><span class="small muted">It may or may not have gone out</span></span><span class="end btn outline sm">Check</span></a>
    </div></div></section>
    ${card(
      'Sending today',
      `<div class="track"><i style="width:${(sentToday / capToday) * 100}%"></i></div><div class="ends"><span>${sentToday} first contacts sent</span><span>Cap ${capToday}</span></div>
       <dl class="kv" style="margin-top:16px"><dt>Next send</dt><dd class="num">11:58</dd><dt>Follow-ups sent</dt><dd class="num">${followUpsToday}</dd><dt>Working hours</dt><dd class="num">09:00 to 17:00</dd><dt>Email</dt><dd>${pill('Working', 'pos')} <span class="small muted">last send 11:31</span></dd></dl>`,
    )}
    ${card('Sequences in flight', `<div style="padding:0 var(--card-pad) 8px">${stripLegend(['sent', 'planned', 'reply', 'cancelled'])}</div><div class="rows">${flights.map(([name, m]) => `<div style="border-top:1px solid var(--rule)"><span class="clip">${esc(name)}</span><span class="end" style="flex:none">${strip(m)}</span></div>`).join('')}</div>`, { flush: true, right: '<span class="small muted">10 days each</span>' })}
  </div>
</div>`;
}

// ------------------------------------------------------------------ Approvals
const DRAFT = [
  {
    step: 'Step 1', when: `Today, ${TODAY}`, subject: 'Your booking page on phones',
    body: `Hi,\n\nI looked at brightsidephysio.example on a phone this morning. The page has no mobile layout, so the booking button sits off the right edge of the screen and visitors have to pinch and scroll sideways to reach it.\n\nMost people looking for a physio are on their phone. I build small-business sites that fix exactly this, usually in about two weeks.\n\nWould it help if I sent a two-minute screen recording of what I saw?`,
  },
  {
    step: 'Step 2', when: 'Day 4, Mon 7 Dec', subject: 'Re: Your booking page on phones',
    body: `One more thing I noticed: the site loads over plain http, so Chrome shows visitors a "Not secure" warning before they see your name.\n\nThat is a quick fix on its own. Happy to do just that part if a full rebuild is more than you need right now.`,
  },
  {
    step: 'Step 3', when: 'Day 10, Mon 14 Dec', subject: 'Re: Your booking page on phones',
    body: `I won't keep writing after this. If the phone layout or the security warning becomes worth fixing later, a reply to this email reaches me directly.`,
  },
];
const FOOTER = `${OWNER.name}\n${OWNER.business}\n${OWNER.address}\n\nIf you'd rather not hear from me, reply with "stop" and I won't contact you again.`;
const words = (s) => s.trim().split(/\s+/).length;
assert.ok(words(DRAFT[0].body) <= 90, `step 1 is ${words(DRAFT[0].body)} words`);

// A spot check (architecture-fleet §13.3): one in ten trusted sequences, shown to the owner after it was sent.
const SPOT_DRAFT = [
  {
    step: 'Step 1', when: 'Sent today at 09:14', subject: 'The quote form on your site',
    body: `Hi,\n\nI looked at bartoncreekroofing.example this morning. The "Get a quote" button leads to a page that no longer exists, so anyone asking for a quote from the site sees an error instead.\n\nRoof work is often urgent, and people who hit an error tend to call the next roofer. I build small-business sites and fix problems like this, usually within a week.\n\nWould a short screen recording of what I saw be useful?`,
  },
  {
    step: 'Step 2', when: 'Day 4, Mon 7 Dec', subject: 'Re: The quote form on your site',
    body: `One more thing: the site loads over plain http, so Chrome warns visitors that it is "Not secure" before they see your name.\n\nHappy to fix just the quote form and that warning if a full rebuild is more than you need.`,
  },
  {
    step: 'Step 3', when: 'Day 10, Mon 14 Dec', subject: 'Re: The quote form on your site',
    body: `I won't keep writing after this. If the quote form becomes worth fixing later, a reply to this email reaches me directly.`,
  },
];
assert.ok(words(SPOT_DRAFT[0].body) <= 90, `spot check step 1 is ${words(SPOT_DRAFT[0].body)} words`);
const TRUSTED = { campaign: campaigns[1], since: 'Mon 30 Nov', sentOnItsOwn: 12, waitedOnACheck: 2, facts: 4 };
const spotChecks = Math.floor(TRUSTED.sentOnItsOwn / 10);
assert.equal(TRUSTED.waitedOnACheck, TRUSTED.campaign.waiting);

const messages = (draft, firstSent) => `<div style="border-top:1px solid var(--border)">${draft.map(
  (d, i) => `<article class="msg"><div class="msg-h"><h3>${d.step} <span class="muted" style="font-weight:400">${d.when}</span>${i === 0 && firstSent ? ` ${pill('Sent', 'pos')}` : ''}</h3><span class="small muted num">${words(d.body)} words</span></div>
        <p style="font-weight:500;margin-bottom:8px">${esc(d.subject)}</p><div class="msg-body">${paras(d.body)}</div>
        ${i === 0 ? `<div class="msg-foot">${paras(FOOTER)}</div>` : '<p class="small muted" style="margin-top:10px">Ends with the same name, address and opt-out line.</p>'}</article>`,
).join('')}</div>`;

const sequenceDetail = () => `
  <section class="card">
    <div class="card-h" style="align-items:flex-start"><div><h2>Brightside Physio</h2><p class="muted">brightsidephysio.example, Austin, US</p></div><div class="actions"><button class="btn text danger">Reject</button><button class="btn outline">Snooze</button><button class="btn outline">Edit</button><button class="btn primary">Approve sequence</button></div></div>
    <div class="card-b">
      <dl class="kv">
        <dt>To</dt><dd>hello@brightsidephysio.example <span class="small muted">published on their contact page</span></dd>
        <dt>What the bot found</dt><dd><span class="chips">${pill('Not usable on a phone')}${pill('No HTTPS')}${pill('jQuery 1.x')}</span></dd>
        <dt>Score</dt><dd><span class="num">74</span> <span class="muted">Takes bookings online, and two fixable problems are costing it visitors.</span></dd>
        <dt>Campaign</dt><dd>Austin clinics <span class="muted">with the angle "Lead with the phone layout"</span></dd>
        <dt>Planned</dt><dd style="display:flex;align-items:center;gap:12px;flex-wrap:wrap">${strip([{ day: 0, kind: 'planned' }, { day: 4, kind: 'planned' }, { day: 10, kind: 'planned' }])}<span class="muted">Today, then Mon 7 Dec and Mon 14 Dec</span></dd>
      </dl>
    </div>
    ${messages(DRAFT, false)}
  </section>`;

const spotCheckDetail = () => `
  <section class="card">
    <div class="card-h" style="align-items:flex-start"><div><h2>Barton Creek Roofing</h2><p class="muted">bartoncreekroofing.example, Austin, US</p></div><div class="actions"><button class="btn text danger">Reject</button><button class="btn outline">Edit</button><button class="btn primary">Looks right</button></div></div>
    <div class="card-b" style="display:flex;flex-direction:column;gap:16px">
      <div class="notice" style="background:var(--raised);color:var(--text);border-color:var(--border)"><span><b style="font-weight:500">Spot check: this sequence was not held for you.</b> Its first email went out at 09:14, because ${esc(TRUSTED.campaign.name)} is trusted. One trusted sequence in ten is shown to you like this.</span></div>
      <dl class="kv">
        <dt>To</dt><dd>office@bartoncreekroofing.example <span class="small muted">published on their contact page</span></dd>
        <dt>What the bot found</dt><dd><span class="chips">${pill('Quote form is broken')}${pill('No HTTPS')}</span></dd>
        <dt>Campaign</dt><dd>${esc(TRUSTED.campaign.name)} <span class="muted">trusted since ${TRUSTED.since}, <a href="campaign-trusted.html" style="text-decoration:underline">see its trust</a></span></dd>
        <dt>Checks it passed</dt><dd><span class="chips">${pill('Code checks', 'pos')}${pill('No missing facts', 'pos')}${pill(`Fact check: ${TRUSTED.facts} of ${TRUSTED.facts} statements matched`, 'pos')}</span></dd>
        <dt>Sequence</dt><dd style="display:flex;align-items:center;gap:12px;flex-wrap:wrap">${strip([{ day: 0, kind: 'sent' }, { day: 4, kind: 'planned' }, { day: 10, kind: 'planned' }])}<span class="muted">Sent today, then Mon 7 Dec and Mon 14 Dec</span></dd>
      </dl>
      <div class="rows" style="margin:0 calc(-1 * var(--card-pad)) calc(-1 * var(--card-pad));border-top:1px solid var(--rule)">
        <div><span><b style="font-weight:500">Looks right</b> <span class="muted">keeps the campaign trusted.</span></span></div>
        <div><span><b style="font-weight:500">Edit</b> <span class="muted">changes the two emails still to come, and sends ${esc(TRUSTED.campaign.name)} back to review all: every new sequence waits for you again.</span></span></div>
        <div><span><b style="font-weight:500">Reject</b> <span class="muted">stops this sequence, so nothing more goes to this lead, and sends the campaign back to review all.</span></span></div>
      </div>
    </div>
    ${messages(SPOT_DRAFT, true)}
  </section>`;

function approvalsBody(selected) {
  const queue = [
    ['Harbour Dental Studio', 'Reply: proposes a call on Friday morning', '11:06', pill('Urgent', 'warn')],
    ['Mesa Verde Landscaping', 'Reply: answers a question about price', '10:41', pill('Urgent', 'warn')],
    ['Brightside Physio', '3 emails, first one goes today', '08:32', '', 'approvals.html'],
    ['Kestrel Accounting', '3 emails, first one goes today', '08:32'],
    ['Pinecrest Plumbing', '3 emails, first one goes today', '08:33'],
    ['Calloway & Finch Bakery', '3 emails, first one goes tomorrow', '08:34'],
    ['Northgate Chiropractic', '3 emails, first one goes tomorrow', '08:35'],
    ['Elm Street Optometry', '3 emails, first one goes tomorrow', '08:35'],
    ['Barton Creek Roofing', 'Spot check: first email already sent', '09:14', pill('Spot check'), 'approvals-spot-check.html'],
  ];
  assert.equal(queue.length, waiting + spotChecks);
  const postsCard = selected === 'approvals.html'
    ? `<section class="card" style="margin-bottom:12px"><div class="card-b" style="display:flex;align-items:center;justify-content:space-between;gap:16px;padding-block:12px;flex-wrap:wrap"><div><b style="font-weight:500">${POSTS_PER_WEEK} posts for the week of 7 Dec are waiting</b><p class="small muted" style="margin-top:2px">Weekly social posts are reviewed together on Posts and never go out automatically.</p></div><a class="btn outline sm" href="posts.html">Open Posts</a></div></section>\n`
    : '';
  return `
${titleRow('Approvals', `<b>${waiting} items to decide, and ${spotChecks} spot check to look at.</b> The oldest has waited 3 h 10 m.`)}
<div class="scope-row">${seg([`All ${waiting + spotChecks}`, `Sequences ${approvals.sequences}`, `Replies ${approvals.replies}`, `Spot checks ${spotChecks}`], `All ${waiting + spotChecks}`)}<span class="stamp">Only a trusted campaign sends without waiting. Replies always wait for you.</span></div>
${postsCard}<!-- 1136 = 360 + 12 + 764 -->
<div class="panes">
  <nav class="card queue" aria-label="Waiting for a decision">${queue
    .map(([name, line, at, tag, href]) => `<a href="${href ?? '#'}" ${href === selected ? 'aria-current="true"' : ''}><span class="l1"><b>${esc(name)}</b>${tag ?? ''}<span class="when num">${at}</span></span><span class="l2">${esc(line)}</span></a>`)
    .join('')}</nav>${selected === 'approvals.html' ? sequenceDetail() : spotCheckDetail()}
</div>`;
}

// ------------------------------------------------------------------ Inbox
function inboxBody() {
  const list = [
    ['Harbour Dental Studio', 'Interested', 'Asks for a call on Friday morning', '11:04', true],
    ['Mesa Verde Landscaping', 'Question', 'Asks what a rebuild would cost', '10:22'],
    ['Tidewater Auto Repair', 'Not now', 'Busy until the new year', 'Wed'],
    ['Bluebonnet Family Dental', 'Interested', 'Wants to see past work', 'Tue'],
    ['Copperfield Roofing', 'Stop', 'Asked to be removed', 'Tue'],
    ['Lone Star Pediatric Dentistry', 'Not interested', 'Has an agency already', 'Mon'],
    ['Cedar Park Animal Hospital', 'Interested', 'Forwarded to the owner, who replied', 'Mon'],
    ['Hilltop Electric', 'Not now', 'Asked to hear back in spring', '27 Nov'],
  ];
  return `
${titleRow('Inbox', `<b>${funnel[3].n} replies in 30 days.</b> ${approvals.replies} are waiting for your answer.`)}
<div class="scope-row">${seg([`All ${funnel[3].n}`, ...replyClasses.map(([c, k]) => `${c} ${k}`)], `All ${funnel[3].n}`)}<span class="stamp">Mailbox read at 11:40</span></div>
<div class="panes">
  <nav class="card queue" aria-label="Replies">${list
    .map(([name, cls, line, at, on]) => `<a href="#" ${on ? 'aria-current="true"' : ''}><span class="l1"><b>${esc(name)}</b>${pill(cls, CLASS_PILL[cls])}<span class="when num">${at}</span></span><span class="l2">${esc(line)}</span></a>`)
    .join('')}<a href="#" class="muted">Show 3 older replies</a></nav>
  <div class="stack">
    <section class="card">
      <div class="card-h"><div><h2>Harbour Dental Studio</h2><p class="muted">harbourdental.example, Austin, US</p></div><a class="btn outline sm" href="lead.html">Open lead</a></div>
      <div class="card-b" style="padding:12px 0 0">
        <article class="msg"><div class="msg-h"><h3>You, step 1 <span class="muted" style="font-weight:400">Mon 30 Nov, 10:14</span></h3><span class="small muted">to info@harbourdental.example</span></div>
          <p class="msg-body muted">Hi, I tried to book a check-up on harbourdental.example from my phone on Friday. The booking form is wider than the screen, so the "Confirm" button can't be reached without zooming out…</p></article>
        <article class="msg"><div class="msg-h"><h3>Dana Whitlock <span class="muted" style="font-weight:400">Today, 11:04</span></h3>${pill('Interested', 'pos')}</div>
          <div class="msg-body">${paras(`Hi Sam,\n\nThanks for flagging this. We've had two patients mention the booking page this month, so the timing is good.\n\nCould you do a call Friday morning?\n\nDana Whitlock\nPractice Manager`)}</div>
          <p class="small muted" style="margin-top:12px">Replied from a different address than the one emailed. Matched by the email thread.</p></article>
      </div>
    </section>
    <section class="card">
      <div class="card-h"><h2>Drafted answer</h2>${pill('Waiting for you', 'warn')}</div>
      <div class="card-b"><div class="msg-body">${paras(`Friday morning works. My calendar is at ${OWNER.booking}: pick any slot before noon and I'll have a short recording of the booking problem ready to walk through.\n\n${OWNER.name}\n${OWNER.business}`)}</div></div>
      <div class="bar-actions"><span class="small muted">The 3-email sequence stopped at 11:05. Steps 2 and 3 were cancelled.</span><span class="spacer"></span><a class="btn outline" href="approvals.html">Edit</a><a class="btn primary" href="approvals.html">Approve and send</a></div>
    </section>
  </div>
</div>`;
}

// ------------------------------------------------------------------ Leads
const LEADS = [
  ['Harbour Dental Studio', 'harbourdental.example', 'US', 'Positive', 82, 'Not usable on a phone, slow, footer says 2019', '11:05'],
  ['Mesa Verde Landscaping', 'mesaverdelandscaping.example', 'US', 'Replied', 71, 'No HTTPS, broken images', '10:22'],
  ['Brightside Physio', 'brightsidephysio.example', 'US', 'Qualified', 74, 'Not usable on a phone, no HTTPS, jQuery 1.x', '08:32'],
  ['Oak & Ember Barbers', 'oakandember.example', 'US', 'Contacted', 66, 'Slow, footer says 2020', '09:12'],
  ['Tidewater Auto Repair', 'tidewaterauto.example', 'US', 'Replied', 69, 'Not usable on a phone', 'Wed'],
  ['Juniper Yoga Loft', 'juniperyoga.example', 'US', 'Contacted', 58, 'Broken images', 'Wed'],
  ['Northgate Chiropractic', 'northgatechiro.example', 'CA', 'Qualified', 77, 'Not usable on a phone, slow', '08:35'],
  ['Copperfield Roofing', 'copperfieldroofing.example', 'US', 'Do not contact', 63, 'No HTTPS', 'Tue'],
  ['Lakeshore Veterinary Clinic', 'lakeshorevet.example', 'US', 'Contacted', 61, 'Footer says 2018', 'Tue'],
  ['Pinecrest Plumbing', 'pinecrestplumbing.example', 'US', 'Qualified', 55, 'Slow, frames layout', '08:33'],
  ['Sunrise Bagel Co.', 'sunrisebagel.example', 'US', 'Disqualified', null, 'No problems found', 'Mon'],
  ['Kestrel Accounting', 'kestrelaccounting.example', 'US', 'Qualified', 80, 'Not usable on a phone, no HTTPS', '08:32'],
];
function leadsBody() {
  return `
${titleRow('Leads', `<b>${n(funnel[0].n)} leads.</b> ${funnel[1].n} qualified, ${funnel[2].n} contacted, ${funnel[3].n} replied.`, '<a class="btn outline" href="#">Import CSV</a><a class="btn secondary" href="#">Add lead</a>')}
<div class="scope-row"><div style="display:flex;gap:8px;flex-wrap:wrap"><span class="search">${icon('search')}Search name or website</span><span style="width:150px">${select('Any stage')}</span><span style="width:150px">${select('Any country')}</span><span style="width:150px">${select('Any campaign')}</span></div><span class="stamp num">1 to ${LEADS.length} of ${n(funnel[0].n)}</span></div>
<section class="card">${table(
    [{ t: 'Lead' }, { t: 'Country', cls: 'opt' }, { t: 'Stage' }, { t: 'Score', cls: 'num' }, { t: 'What the bot found', cls: 'opt' }, { t: 'Updated', cls: 'num opt' }],
    LEADS.map(([name, site, country, stage, score, found, at], i) => ({
      cls: i === 0 ? 'sel' : '',
      cells: [`${esc(name)}<span class="two">${site}</span><span class="m-sub">${esc(found)}</span>`, country, stagePill(stage), score ?? '<span class="muted">–</span>', `<span class="muted">${esc(found)}</span>`, at],
    })),
  )}<div class="bar-actions"><span class="small muted">Sorted by last update</span><span class="spacer"></span><button class="btn outline sm">Load 50 more</button></div></section>`;
}

// ------------------------------------------------------------------ Lead detail
const BEARS_ON = {
  what: ['What they do', ''],
  who: ['Who they serve', ''],
  need: ['Visible need', 'data'],
};
const LEAD_QUOTES = [
  { bearsOn: 'what', pageUrl: 'https://harbourdental.example/services', quote: 'General, restorative and cosmetic dentistry from a four-chair family practice on South Lamar.' },
  { bearsOn: 'who', pageUrl: 'https://harbourdental.example/about', quote: 'Caring for Austin families and downtown commuters since 2014, with 7:30 am appointments Tuesday to Friday.' },
  { bearsOn: 'need', pageUrl: 'https://harbourdental.example/contact', quote: 'Our online booking form works best on a desktop screen; from a phone, please call the front desk to book.' },
];
assert.ok(LEAD_QUOTES.length <= 5);
assert.deepEqual(LEAD_QUOTES.map((q) => q.bearsOn), ['what', 'who', 'need']);
for (const q of LEAD_QUOTES) {
  assert.ok(q.quote.length <= 300, q.quote);
  assert.ok(q.pageUrl.startsWith('https://harbourdental.example/'), q.pageUrl);
}
function leadBody() {
  const dot = (kind) => `<svg width="12" height="12" viewBox="0 0 12 12">${MARK[kind](6, 6)}</svg>`;
  const tl = [
    ['Today 11:06', 'sent', '<b>Answer drafted</b>', 'Waiting for your approval.'],
    ['Today 11:05', 'sent', '<b>You were alerted</b>', 'Desktop notification: a lead asked for a call.'],
    ['Today 11:05', 'sent', '<b>Classified as interested</b>', 'The reply asks for a call on Friday morning.'],
    ['Today 11:05', 'cancelled', '<b>Sequence stopped</b>', 'Steps 2 and 3 cancelled because the lead replied.'],
    ['Today 11:04', 'reply', '<b>Reply received</b>', 'From dana@harbourdental.example. Matched by the email thread.'],
    ['Mon 30 Nov 10:14', 'sent', '<b>Step 1 sent</b>', 'To info@harbourdental.example.'],
    ['Mon 30 Nov 08:40', 'planned', '<b>You approved the sequence</b>', 'After editing step 1.'],
    ['Fri 27 Nov 16:12', 'sent', '<b>Sequence drafted</b>', '3 emails, cost $0.02.'],
    ['Fri 27 Nov 16:10', 'sent', '<b>Enrolled in Austin clinics</b>', 'Angle: "Lead with the phone layout".'],
    ['Fri 27 Nov 15:58', 'sent', '<b>Scored 82 and qualified</b>', 'Cost $0.003.'],
    ['Fri 27 Nov 15:58', 'sent', '<b>Evidence gathered</b>', `${LEAD_QUOTES.length} quotes from 3 pages on harbourdental.example.`],
    ['Fri 27 Nov 15:57', 'sent', '<b>Site checked</b>', '3 problems found, 1 address published.'],
    ['Fri 27 Nov 15:41', 'sent', '<b>Found in map data</b>', 'Dentists in Austin, Texas.'],
  ];
  const quotes = `<div class="rows">${LEAD_QUOTES.map((q) => {
    const [label, cls] = BEARS_ON[q.bearsOn];
    const shortUrl = q.pageUrl.replace(/^https:\/\//, '');
    return `<div style="flex-direction:column;align-items:stretch;gap:6px;padding-block:12px">
      <div style="display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap">${pill(label, cls)}<a class="small muted" href="${esc(q.pageUrl)}" target="_blank" rel="noopener noreferrer" style="text-decoration:underline">${esc(shortUrl)}</a></div>
      <p>"${esc(q.quote)}"</p>
    </div>`;
  }).join('')}</div><p class="small muted" style="padding:10px var(--card-pad) 12px;border-top:1px solid var(--rule)">Quoted word for word from harbourdental.example on 27 Nov. Never rewritten by the model.</p>`;
  return `
<p class="small muted" style="margin-bottom:8px"><a href="leads.html">Leads</a> / Harbour Dental Studio</p>
${titleRow('Harbour Dental Studio', `<b>Asked for a call 38 minutes ago.</b> harbourdental.example, Austin, US.`, `<span style="width:170px">${select('Stage: Positive')}</span><a class="btn primary" href="inbox.html">Answer reply</a>`)}
<div class="cols" style="grid-template-columns:minmax(0,1fr) 384px;margin-top:20px">
  ${card('Everything that happened', `<div class="tl">${tl.map(([when, kind, what, note]) => `<span class="when">${when}</span><span class="mk">${dot(kind)}</span><span class="what">${what} <span class="muted">${note}</span></span>`).join('')}</div>`, { right: stripLegend(['sent', 'planned', 'reply', 'cancelled']).replace('Sent', 'Bot').replace('Planned', 'You') })}
  <div class="stack">
    ${card('Sequence', `${strip([{ day: 0, kind: 'sent' }, { day: 3, kind: 'reply' }, { day: 4, kind: 'cancelled' }, { day: 10, kind: 'cancelled' }], 344)}<div class="ends"><span>Day 0, Mon 30 Nov</span><span>Day 10</span></div><dl class="kv" style="grid-template-columns:132px minmax(0,1fr);margin-top:16px"><dt>Emailed</dt><dd>info@harbourdental.example<br><span class="small muted">published on their site</span></dd><dt>Replied from</dt><dd>dana@harbourdental.example</dd></dl>`)}
    ${card('Why it qualified', `<p><span class="num" style="font-size:24px;letter-spacing:-0.02em">82</span> <span class="muted">out of 100</span></p><p class="muted" style="margin-top:6px">A clinic that takes bookings online, with a booking page that does not work on a phone.</p>`)}
    ${card('Evidence from their site', quotes, { flush: true, right: `<span class="small muted">${LEAD_QUOTES.length} quotes</span>` })}
    ${card('Site check, 27 Nov', `<dl class="kv" style="grid-template-columns:132px minmax(0,1fr)"><dt>Phone layout</dt><dd>No viewport tag; the page is 980 px wide on a phone</dd><dt>Speed</dt><dd>The page took 5.2 s to arrive</dd><dt>Freshness</dt><dd>Footer says © 2019</dd><dt>HTTPS</dt><dd class="muted">Fine</dd></dl>`, { right: '<span class="small muted">For website checks</span>' })}
  </div>
</div>
${linkedinLeadSection(dot)}`;
}

// ------------------------------------------------------------------ Campaign setup
// Trust (architecture-fleet §13.3, PRD-v2 §10): review_all until 20 owner-decided sequences in a row are approved unedited.
const TRUST_RUN = 20;
const REVIEWING = { streak: 14 };
assert.ok(REVIEWING.streak < TRUST_RUN);
const TRUST_CHECKS = ['The code checks: links, prices, placeholders, length and formatting', 'The writer reported no missing facts', 'A second check matches every factual statement to what the bot found or to your profile'];
function trustPanel(trusted) {
  const checks = `<div><p class="lbl" style="margin-bottom:6px">A sequence sends on its own only after all three checks pass</p><ol class="muted" style="padding-left:18px;display:flex;flex-direction:column;gap:4px">${TRUST_CHECKS.map((t) => `<li>${t}</li>`).join('')}</ol><p class="small muted" style="margin-top:8px">A draft that fails any check waits for you. Replies always wait for you.</p></div>`;
  if (!trusted) {
    return `<div class="panel">
      <div style="display:flex;align-items:center;gap:10px"><span class="lbl">Trust</span>${pill('Review all')}<span class="small muted" style="margin-left:auto">Every sequence waits for you</span></div>
      <div><div style="display:flex;justify-content:space-between;gap:12px"><span>Approved in a row without an edit</span><span class="num"><b style="font-weight:500">${REVIEWING.streak} of ${TRUST_RUN}</b></span></div><div class="track" style="margin-top:8px"><i style="width:${(REVIEWING.streak / TRUST_RUN) * 100}%"></i></div>
        <p class="small muted" style="margin-top:8px">${TRUST_RUN - REVIEWING.streak} more and this campaign becomes trusted. An edit or a rejection starts the count again.</p></div>
      ${checks}</div>`;
  }
  return `<div class="panel">
      <div style="display:flex;align-items:center;gap:10px;flex-wrap:wrap"><span class="lbl">Trust</span>${pill('Trusted', 'pos')}<span class="small muted">since ${TRUSTED.since}, after ${TRUST_RUN} of ${TRUST_RUN} approved without an edit</span></div>
      <dl class="kv" style="grid-template-columns:200px minmax(0,1fr)">
        <dt>Sent on their own</dt><dd class="num">${TRUSTED.sentOnItsOwn} sequences</dd>
        <dt>Waited for you</dt><dd class="num">${TRUSTED.waitedOnACheck} <span class="muted">a check could not match a statement</span></dd>
        <dt>Spot checks</dt><dd class="num">${spotChecks} to look at <span class="muted">one in ten, shown after it was sent</span> <a href="approvals-spot-check.html" style="text-decoration:underline">Open</a></dd>
      </dl>
      ${checks}
      <div style="display:flex;justify-content:space-between;align-items:center;gap:16px;padding-top:16px;border-top:1px solid var(--rule)"><span class="small muted">It goes back to review all on its own when you edit or reject a spot check, when a mailbox pauses for stop requests, or when you change the sequence or the angles below.</span><button class="btn outline">Back to review all</button></div></div>`;
}

const CAMPAIGN_SETUP = [
  { c: campaigns[0], cats: ['Dentists', 'Physiotherapists', 'Vets', 'Chiropractors', 'Opticians'], variants: [['Lead with the phone layout', 'Open with what the site looks like on a phone.', 31, 24, 4, true], ['Lead with page speed', 'Open with how long the page takes to load.', 27, 20, 2, true]] },
  { c: campaigns[1], cats: ['Plumbers', 'Electricians', 'Roofers', 'Heating and cooling', 'Landscapers'], variants: [['Lead with the broken form', 'Open with a form or button on the site that fails.', 24, 19, 3, true], ['Lead with page speed', 'Open with how long the page takes to load.', 23, 19, 1, true]] },
];
function campaignBody(trusted) {
  const { c, cats, variants } = CAMPAIGN_SETUP[trusted ? 1 : 0];
  const steps = [
    ['Day 0', 'One specific problem found on their site, why it costs them customers, and a one-line offer. Under 90 words.'],
    ['Day 4', 'One more useful finding, or one relevant piece of past work.'],
    ['Day 10', 'A short closing note. No further contact unless they reply.'],
  ];
  assert.equal(variants[0][2] + variants[1][2], c.enrolled);
  assert.equal(variants[0][3] + variants[1][3], c.contacted);
  assert.equal(variants[0][4] + variants[1][4], c.replied);
  return `
<p class="small muted" style="margin-bottom:8px"><a href="#">Campaigns</a> / ${c.name}</p>
${titleRow(c.name, `<b>Active${trusted ? ' and trusted' : ''}.</b> ${c.enrolled} enrolled, ${c.contacted} contacted, ${c.replied} replied, ${c.waiting} waiting for approval.`, '<button class="btn secondary">Pause campaign</button><button class="btn primary">Save changes</button>')}
<div style="margin-top:16px">
  <section class="set"><div><h2>Trust</h2><p class="desc">A new campaign starts at review all: every sequence waits for your approval. After ${TRUST_RUN} in a row are approved without an edit, it becomes trusted, and a sequence that passes every check sends without waiting.</p><p class="desc">One trusted sequence in ten comes to Approvals afterwards as a spot check, for as long as the campaign stays trusted.</p></div>
    ${trustPanel(trusted)}</section>
  <section class="set"><div><h2>Who to contact</h2><p class="desc">Small businesses whose website has a problem the bot can point to. Only leads scoring at or above the minimum are enrolled.</p></div>
    <div class="panel"><div class="grid3">${field('Name', c.name)}<div class="field"><label>Segment</label>${select('A. Weak website')}</div><div class="field"><label>Channel</label>${select('Email')}</div></div>
      <div class="grid3">${field('New leads a day', '5')}${field('Minimum score', '50')}<div class="field"><label>Status</label>${select('Active')}</div></div></div></section>
  <section class="set"><div><h2>Where to hunt</h2><p class="desc">The bot looks in open map data for businesses in these places and categories that list a website. It hunts once a day.</p></div>
    <div class="panel"><div class="field"><label>Places</label><span class="chips"><span class="chip">Austin, Texas, US</span><span class="chip">Round Rock, Texas, US</span></span></div>
      <div style="display:flex;gap:8px"><span class="input" style="color:var(--faint)">Add a town or city</span><button class="btn outline">Find</button></div>
      <div class="field"><label>Categories</label><span class="chips">${cats.map((t) => `<span class="chip">${t}</span>`).join('')}</span></div></div></section>
  <section class="set"><div><h2>Countries</h2><p class="desc">Email goes only where the country's rule allows it. Change a country's rule in Settings.</p></div>
    <div class="panel"><div class="rows" style="margin:-8px calc(-1 * var(--card-pad))"><div><span>United States</span><span class="end">${pill('Email on', 'pos')}</span></div><div><span>Canada</span><span class="end">${pill('Published addresses only')}</span></div><div><span class="muted">United Kingdom</span><span class="end small muted">No email is sent here until its rule is checked</span></div></div></div></section>
  <section class="set"><div><h2>The sequence</h2><p class="desc">Three emails over ten days. You write the brief; the bot writes each email from it, the site check and your profile. Any reply stops the sequence.</p><p class="desc">Changing a step or an angle sends the campaign back to review all.</p><p style="margin-top:16px">${strip([{ day: 0, kind: 'planned' }, { day: 4, kind: 'planned' }, { day: 10, kind: 'planned' }], 220)}</p></div>
    <div class="panel">${steps.map(([day, brief]) => `<div style="display:grid;grid-template-columns:72px minmax(0,1fr);gap:16px;align-items:start"><span class="lbl" style="padding-top:9px">${day}</span><span class="area">${brief}</span></div>`).join('')}</div></section>
  <section class="set"><div><h2>Angles</h2><p class="desc">Each lead gets one angle at random, so you can see which opening gets more replies. The counts are too small to compare yet.</p></div>
    <div class="panel" style="padding:0;gap:0">${table(
      [{ t: 'Angle' }, { t: 'Enrolled', cls: 'num' }, { t: 'Sent', cls: 'num' }, { t: 'Replied', cls: 'num' }, { t: 'In use', cls: 'num' }],
      variants.map(([name, brief, e, s, r, on]) => ({ cells: [`${name}<span class="two">${brief}</span>`, e, s, r, `<span class="toggle ${on ? 'on' : ''}" style="display:inline-block;vertical-align:middle"></span>`] })),
    )}</div></section>
</div>`;
}

// ------------------------------------------------------------------ Channels
function rampChart() {
  const W = 700, H = 220, L = 36, R = 12, T = 16, B = 28;
  const x = (d) => L + ((d + 0.5) * (W - L - R)) / 21;
  const y = (v) => T + (H - T - B) * (1 - v / 20);
  const bw = 18;
  const grid = [0, 5, 10, 15, 20].map((v) => `<path d="M${L} ${y(v)}H${W - R}" style="stroke:var(--grid);stroke-width:1"/><text x="${L - 8}" y="${y(v) + 4}" text-anchor="end" style="fill:var(--faint);font-size:12px">${v}</text>`).join('');
  const bars = Object.entries(sentByDay).map(([d, v]) => `<rect x="${x(+d) - bw / 2}" y="${y(v)}" width="${bw}" height="${y(0) - y(v)}" style="fill:var(--data)"/>`).join('');
  const capLine = rampDays.filter((r) => !r.weekend).map((r, i) => `${i ? 'L' : 'M'}${x(r.d)} ${y(r.cap)}`).join(' ');
  const labels = [[0, '20 Nov'], [7, '27 Nov'], [13, 'Today'], [20, '10 Dec']].map(([d, t]) => `<text x="${x(d)}" y="${H - 8}" text-anchor="middle" style="fill:${d === TODAY_IDX ? 'var(--text)' : 'var(--faint)'};font-size:12px">${t}</text>`).join('');
  return `<svg viewBox="0 0 ${W} ${H}" width="100%" role="img" aria-label="First contacts sent per day against the daily cap">${grid}${bars}<path d="${capLine}" style="fill:none;stroke:var(--text);stroke-width:1.5;stroke-dasharray:4 3"/><text x="${x(20)}" y="${y(19) - 10}" text-anchor="end" style="fill:var(--text);font-size:12px">Cap reaches 20 on 11 Dec</text>${labels}</svg>`;
}
// Social networks and channel stop reasons (architecture-fleet §15.4).
const SOCIAL_CAPS = { bluesky: 2, mastodon: 2, linkedin: 1 };
const CHANNEL_STOP_REASONS = {
  reconnect_needed: ['Account needs signing in again', 'Sign in to the network again in the publisher, then press Resume.'],
  publish_refused: ['The publisher refused a post', 'The publisher rejected the hand-off before sending it. Check the account in the publisher, then press Resume.'],
  publish_failed: ['A post failed on the network', 'The network rejected a post or left it pending for more than 24 hours. Check the reason on Posts, then press Resume.'],
};
const CHANNEL_NETWORKS = [
  { network: 'bluesky', label: 'Bluesky', account: '@northlane.example', status: 'ok', sentToday: 2, cap: SOCIAL_CAPS.bluesky, note: 'Last post handed over today at 11:35', stopCode: '' },
  { network: 'mastodon', label: 'Mastodon', account: '@northlane@social.northlane.example', status: 'stopped', sentToday: 1, cap: SOCIAL_CAPS.mastodon, note: 'Sign in to Mastodon again in the publisher', stopCode: 'reconnect_needed' },
  { network: 'linkedin', label: 'LinkedIn', account: 'Sam Rivera (@sam.example)', status: 'stopped', sentToday: 0, cap: SOCIAL_CAPS.linkedin, note: 'A post failed on LinkedIn: Advertising API access is not yet approved', stopCode: 'publish_failed' },
];
assert.deepEqual(
  new Set([...CHANNEL_NETWORKS.filter((c) => c.stopCode).map((c) => c.stopCode), 'publish_refused']),
  new Set(Object.keys(CHANNEL_STOP_REASONS)),
);
const BOT1_POSTS_TODAY = sum(CHANNEL_NETWORKS, 'sentToday');
assert.equal(BOT1_POSTS_TODAY, 3);

function channelsBody() {
  const days = ['20', '21', '22', '23', '24', '25', '26', '27', '28', '29', '30', '1', '2', '3'];
  const bounces = [0, 0, 0, 1, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0];
  const stops = [0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 1, 0, 0];
  assert.equal(stops.reduce((a, b) => a + b, 0), replyClasses[4][1]);
  const cell = (v) => `<td class="num" style="padding:0 6px;height:36px">${v ? v : '<span class="muted">0</span>'}</td>`;
  const netRows = CHANNEL_NETWORKS.map((c) => ({
    cells: [
      `${esc(c.label)}<span class="two">${esc(c.account)}</span><span class="m-sub">${c.sentToday} of ${c.cap} today · ${esc(c.note)}</span>`,
      `${c.status === 'ok' ? pill('Working', 'pos') : pill('Stopped', 'neg')}<span class="two" style="white-space:normal">${esc(c.note)}</span>`,
      `${c.sentToday} <span class="muted">of ${c.cap}</span><span class="two">daily cap ${c.cap}</span>`,
      c.status === 'stopped' ? '<button class="btn outline sm">Resume</button>' : '<span class="muted">–</span>',
    ],
  }));
  const stopGuide = `<div class="rows" style="border-top:1px solid var(--rule);background:var(--raised)">
    ${Object.values(CHANNEL_STOP_REASONS).map(([title, desc]) => `<div style="padding-block:8px"><span><span class="small" style="font-weight:500">${esc(title)}:</span> <span class="small muted">${esc(desc)}</span></span></div>`).join('')}
  </div>`;
  const sToday = BOT1_SOCIAL_TODAY;
  return `
${titleRow('Channels', `<b>Email and Bluesky are working; LinkedIn (browser) is ready to turn on; Mastodon and LinkedIn publishing are stopped.</b> ${sentToday} of ${capToday} first contacts, ${sToday.comments} LinkedIn comments, ${sToday.connects} connection requests, ${sToday.messages} LinkedIn messages and ${BOT1_POSTS_TODAY} social posts went out today.`, '<button class="btn outline">Test email connection</button>')}
<div class="notice" style="margin:20px 0 12px;align-items:flex-start;flex-direction:column;gap:8px">
  <div><b style="font-weight:500">2 sends may or may not have gone out.</b> Check your Sent folder or the social network first, then say which. The bot never retries these on its own.</div>
  <div class="rows" style="width:100%;margin:0;border-top:1px solid var(--pill-warning-line)">
    <div style="padding:10px 0 6px;border-top:0;flex-wrap:wrap"><span><b style="font-weight:500">Email</b> · Step 1 to Pinecrest Plumbing, "Your booking page on phones", lost its connection at 10:47</span><span class="end" style="display:flex;gap:8px;flex:none"><button class="btn outline sm">It was sent</button><button class="btn outline sm">It was not sent</button></span></div>
    <div style="padding:10px 0 2px;border-top:1px solid var(--pill-warning-line);flex-wrap:wrap"><span><b style="font-weight:500">Mastodon post</b> · "Most clinic websites lose phone visitors on the booking step…", connection to the publisher dropped at 11:12<span class="small" style="display:block;opacity:0.85">"It went out" marks the post handed over so the bot checks for its link; "It did not" puts it back in line to publish.</span></span><span class="end" style="display:flex;gap:8px;flex:none"><button class="btn outline sm">It went out</button><button class="btn outline sm">It did not</button></span></div>
  </div>
</div>
<div class="cols" style="grid-template-columns:minmax(0,1fr) 384px">
  <div class="stack">
    ${linkedinBrowserChannelCard()}
    ${card(
      'Social publishing',
      `<div style="overflow-x:auto">${table([{ t: 'Network' }, { t: 'State and stop reason' }, { t: 'Today\'s posts', cls: 'num opt' }, { t: '', cls: 'num' }], netRows)}</div>${stopGuide}`,
      { flush: true, right: '<a class="btn text sm" href="connections.html">Choose networks</a>' },
    )}
    ${card('First contacts a day during ramp-up', rampChart(), { right: `<div class="legend"><span><svg width="10" height="10"><rect width="10" height="10" style="fill:var(--data)"/></svg>Sent</span><span><svg width="16" height="10"><path d="M0 5h16" style="stroke:var(--text);stroke-width:1.5;stroke-dasharray:4 3"/></svg>Daily cap</span></div>` })}
    ${card(
      'Bounces and stop requests, last 14 days',
      `<div style="overflow-x:auto"><table><thead><tr><th></th>${days.map((d) => `<th class="num" style="padding:0 6px">${d}</th>`).join('')}<th class="num">Total</th></tr></thead><tbody>
        <tr><td class="id">Bounces</td>${bounces.map(cell).join('')}<td class="num">${bounces.reduce((a, b) => a + b, 0)}</td></tr>
        <tr><td class="id">Stop requests</td>${stops.map(cell).join('')}<td class="num">${stops.reduce((a, b) => a + b, 0)}</td></tr></tbody></table></div>`,
      { flush: true, right: '<span class="small muted">These are the only early warnings the mailbox gives</span>' },
    )}
  </div>
  <div class="stack">
    ${card(
      'Email',
      `<dl class="kv" style="grid-template-columns:132px minmax(0,1fr)"><dt>Status</dt><dd>${pill('Working', 'pos')}</dd><dt>Sends from</dt><dd>${OWNER.alias}</dd><dt>Last send</dt><dd class="num">Today 11:31</dd><dt>Mailbox read</dt><dd class="num">Today 11:40</dd><dt>Today's cap</dt><dd class="num">${capToday} <span class="muted">ramp day 14 of 21</span></dd><dt>Working hours</dt><dd class="num">09:00 to 17:00, Mon to Fri</dd></dl>
       <p class="small muted" style="margin-top:14px">Passwords are kept in this bot's own store and are never shown.</p>`,
    )}
    ${card(
      'Browser channel rules',
      `<div class="rows">${[
        ['Every action waits for you', 'Comments, connection requests and messages are approved one at a time on Approvals'],
        ['Only after a signal', 'The bot acts only when a matching post, comment reply, accepted request or message allows it'],
        ['Stops on any check', 'A sign-in prompt, verification step or warning stops the account at once'],
      ].map(([t, d]) => `<div style="flex-direction:column;align-items:flex-start;gap:2px;padding-block:10px"><span style="font-weight:500">${t}</span><span class="small muted">${d}</span></div>`).join('')}</div>`,
      { flush: true, right: '<span class="small muted">Always on</span>' },
    )}
  </div>
</div>`;
}

// ------------------------------------------------------------------ Costs
function spendChart() {
  const W = 1096, H = 220, L = 48, R = 8, T = 12, B = 28, MAX = 60;
  const x = (i) => L + ((i + 0.5) * (W - L - R)) / 30;
  const y = (v) => T + (H - T - B) * (1 - v / MAX);
  const grid = [0, 20, 40, 60].map((v) => `<path d="M${L} ${y(v)}H${W - R}" style="stroke:var(--grid);stroke-width:1"/><text x="${L - 8}" y="${y(v) + 4}" text-anchor="end" style="fill:var(--faint);font-size:12px">${money(v)}</text>`).join('');
  const bars = spend.map((v, i) => (v ? `<rect x="${x(i) - 11}" y="${y(v)}" width="22" height="${y(0) - y(v)}" style="fill:var(--data)"/>` : '')).join('');
  const labels = [[0, '4 Nov'], [6, '10 Nov'], [13, '17 Nov'], [20, '24 Nov'], [29, 'Today']].map(([i, t]) => `<text x="${x(i)}" y="${H - 8}" text-anchor="middle" style="fill:${i === 29 ? 'var(--text)' : 'var(--faint)'};font-size:12px">${t}</text>`).join('');
  const first = `<path d="M${x(13)} ${T}V${y(0)}" style="stroke:var(--faint);stroke-width:1"/><text x="${x(13) - 6}" y="${T + 10}" text-anchor="end" style="fill:var(--muted);font-size:12px">Bot first ran</text>`;
  return `<svg viewBox="0 0 ${W} ${H}" width="100%" role="img" aria-label="Model spend per day for 30 days">${grid}${first}${bars}${labels}</svg>`;
}
function costsBody() {
  const peak = Math.max(...spend);
  return `
${titleRow('Costs', `<b>${money(spendToday)} spent today</b> of a ${money(BUDGET)} daily budget. Drafting stops for the day when the budget is reached.`)}
<div style="margin-top:20px" class="stack">
  ${kpis([
    { lead: true, money: true, k: 'Today', v: `${money(spendToday)}<small>of ${money(BUDGET)}</small>`, c: `${Math.round((spendToday / BUDGET) * 100)}% of the daily budget` },
    { money: true, k: 'Last 30 days', v: money(spend30), c: 'the bot first ran on 17 Nov' },
    { money: true, k: 'Per qualified lead', v: money(spend30 / funnel[1].n), c: `${money(spend30)} over ${funnel[1].n} qualified leads` },
    { money: true, k: 'Per positive reply', v: money(Math.round(spend30 / funnel[4].n + 0.001)), c: `${money(spend30)} over ${funnel[4].n} positive replies` },
  ])}
  ${card('Spend per day', spendChart(), { right: `<span class="small muted">Highest day ${money(peak)}, on Wed 2 Dec</span>` })}
  <div class="cols" style="grid-template-columns:1fr 1fr">
    ${card('By job', table([{ t: 'Job' }, { t: 'Calls', cls: 'num' }, { t: 'Cost', cls: 'num' }], spendTasks.map((t) => ({ cells: [t.task, n(t.calls), money(t.cents)] })), { foot: `<tr><td class="muted">Total</td><td class="num">${n(sum(spendTasks, 'calls'))}</td><td class="num money">${money(spend30)}</td></tr>` }), { flush: true })}
    ${card('By model', table([{ t: 'Model' }, { t: 'Cost', cls: 'num' }], spendModels.map((m) => ({ cells: [`<span class="mono">${m.model}</span><span class="two">${m.use}</span>`, money(m.cents)] })), { foot: `<tr><td class="muted">Total</td><td class="num money">${money(spend30)}</td></tr><tr><td class="muted">Daily budget</td><td class="num">${money(BUDGET)}</td></tr><tr><td class="muted">Left today</td><td class="num">${money(BUDGET - spendToday)}</td></tr>` }), { flush: true })}
  </div>
</div>`;
}

// ------------------------------------------------------------------ System
function systemBody() {
  const sched = [['Heartbeat', 'Every minute', '11:42', '11:43'], ['Send approved emails', 'Every 5 minutes', '11:40', '11:45'], ['Read the mailbox', 'Every 5 minutes', '11:40', '11:45'], ['Enrol qualified leads', 'Every hour', '11:00', '12:00'], ['Hunt for new leads', 'Every day', '08:05', 'Tomorrow 08:05']];
  const fails = [['Wed 2 Dec 14:12', 'Check a site', 'pinecrestplumbing.example did not answer within 15 s', 'Done on retry'], ['Tue 1 Dec 09:31', 'Hunt for new leads', 'The map data service was busy', 'Done on retry']];
  // Running spans per day as [start hour, end hour]; the last row is today so far.
  const up = [['Fri 20', [[8.1, 18.4]]], ['Sat 21', [[10.2, 12.5]]], ['Sun 22', []], ['Mon 23', [[8.0, 18.6]]], ['Tue 24', [[8.2, 12.9], [13.6, 18.1]]], ['Wed 25', [[7.9, 18.5]]], ['Thu 26', [[8.1, 17.8]]], ['Fri 27', [[8.0, 18.2]]], ['Sat 28', []], ['Sun 29', []], ['Mon 30', [[8.0, 18.7]]], ['Tue 1', [[8.3, 18.4]]], ['Wed 2', [[8.1, 19.0]]], ['Today', [[8.03, 11.7]]]];
  const W = 250;
  const row = ([d, spans]) => `<div style="min-height:29px;padding-block:0;border-top:0"><span class="num ${d === 'Today' ? '' : 'muted'}" style="width:52px;flex:none">${d}</span><svg width="${W}" height="8" viewBox="0 0 ${W} 8" style="flex:none"><rect width="${W}" height="8" rx="2" style="fill:var(--raised)"/>${spans.map(([a, b]) => `<rect x="${(a / 24) * W}" width="${((b - a) / 24) * W}" height="8" rx="2" style="fill:var(--data)"/>`).join('')}</svg></div>`;
  return `
${titleRow('System', `<b>Running since 08:02 today.</b> Every job that was due has run. The Mac slept through last weekend.`)}
<div style="margin-top:20px" class="stack">
  ${kpis([{ k: 'Waiting to run', v: 3, c: 'oldest queued 40 s ago' }, { k: 'Running now', v: 1, c: 'reading the mailbox' }, { k: 'Finished, 7 days', v: n(2418), c: 'jobs done' }, { k: 'Failed, then retried', v: 2, c: 'both finished on the retry' }, { k: 'Given up', v: 0, c: 'none in 7 days' }])}
  <div class="cols" style="grid-template-columns:minmax(0,1fr) 384px">
    <div class="stack">
      ${card('What runs, and when', table([{ t: 'Job' }, { t: 'How often', cls: 'opt' }, { t: 'Last ran', cls: 'num' }, { t: 'Runs next', cls: 'num' }], sched.map((s) => ({ cells: [`${s[0]}<span class="m-sub">${s[1]}</span>`, `<span class="muted">${s[1]}</span>`, s[2], s[3]] }))), { flush: true })}
      ${card('Failures, last 7 days', table([{ t: 'When', cls: 'opt' }, { t: 'Job' }, { t: 'What went wrong', cls: 'opt' }, { t: 'Outcome' }], fails.map((f) => ({ cells: [`<span class="num muted" style="font-weight:400">${f[0]}</span>`, `${f[1]}<span class="m-sub">${f[0]}. ${f[2]}</span>`, `<span class="muted">${f[2]}</span>`, f[3]] }))), { flush: true })}
    </div>
    ${card('When the bot was running', `<div class="rows" style="margin:0 calc(-1 * var(--card-pad))">${up.map(row).join('')}</div><div class="ends" style="padding-left:64px"><span>00:00</span><span>12:00</span><span>24:00</span></div>`, { right: '<span class="small muted">14 days</span>' })}
  </div>
</div>`;
}

// ------------------------------------------------------------------ Settings
const settingsTabs = (on) => `<nav class="tabs" aria-label="Settings areas">${[['Sending', 'settings.html'], ['Connections', 'connections.html'], ['Your profile', 'settings-profile.html'], ['Countries', 'settings-countries.html']].map(([t, h]) => `<a href="${h}" ${t === on ? 'aria-current="page"' : ''}>${t}</a>`).join('')}</nav>`;
const saveRow = '<div style="display:flex;justify-content:flex-end"><button class="btn outline">Save</button></div>';
function settingsBody() {
  const dayChips = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'].map((d, i) => `<span class="chip ${i < 5 ? 'on' : ''}">${d}</span>`).join('');
  return `
${titleRow('Sending', `<b>Up to ${capToday} first contacts today,</b> between 09:00 and 17:00, with every draft approved by you first.`)}
${settingsTabs('Sending')}
<section class="set"><div><h2>Working hours</h2><p class="desc">The bot only sends inside these hours, spread through the day with uneven gaps. Hunting, checking and drafting run at any time.</p></div>
  <div class="panel"><div class="grid3"><div class="field"><label>Timezone</label>${select('America/Chicago')}</div>${field('From', '09:00')}${field('Until', '17:00')}</div><div class="field"><label>Days</label><span class="chips">${dayChips}</span></div>${saveRow}</div></section>
<section class="set"><div><h2>Daily caps</h2><p class="desc">New contacts start low and rise slowly, so the mailbox keeps a good reputation.</p><p class="desc"><b style="color:var(--text);font-weight:500">Today is ramp day 14 of 21, so the cap is ${capToday}.</b> It reaches 20 on 11 Dec.</p></div>
  <div class="panel"><div class="grid3">${field('First contacts a day', '20')}${field('Follow-ups a day', '40')}${field('Replies a day', '40')}</div><div class="grid3">${field('Ramp starts at', '5')}${field('Ramp ends at', '20')}${field('Over this many days', '21')}</div>${saveRow}</div></section>
<section class="set"><div><h2>The model</h2><p class="desc">A cheap model sorts and scores; a stronger one writes anything a lead will read. When the daily budget is spent, drafting waits until tomorrow.</p></div>
  <div class="panel"><div class="grid2">${field('Daily budget', '$1.00')}${field('After "not now", remind me in', '60 days')}</div><div class="grid2">${field('Scoring leads', 'deepseek/deepseek-chat', { mono: true })}${field('Classifying replies', 'deepseek/deepseek-chat', { mono: true })}</div><div class="grid2">${field('Drafting sequences', 'anthropic/claude-haiku-5.5', { mono: true })}${field('Drafting replies', 'anthropic/claude-haiku-5.5', { mono: true })}</div>${saveRow}</div></section>
<section class="set"><div><h2>Approval</h2><p class="desc">Everything the bot sends waits for your approval. Sending without approval arrives in a later release, one kind of message at a time.</p></div>
  <div class="panel" style="gap:0;padding:4px var(--card-pad)"><div class="rows" style="margin:0 calc(-1 * var(--card-pad))">${['First emails', 'Follow-ups', 'Replies'].map((t) => `<div><span>${t}</span><span class="end small muted">Needs approval</span><span class="toggle"></span></div>`).join('')}</div></div></section>`;
}
function profileBody() {
  return `
${titleRow('Your profile', `<b>The bot may only state facts from this page</b> and from what it saw on a lead's own site. Anything else, it asks you.`)}
${settingsTabs('Your profile')}
<section class="set"><div><h2>Who you are</h2><p class="desc">This is added to the end of every email, followed by the opt-out line:</p><div class="msg-foot" style="margin-top:12px">${paras(FOOTER)}</div></div>
  <div class="panel"><div class="grid2">${field('Your name', OWNER.name)}${field('Business name', OWNER.business)}</div>${field('Business address', OWNER.address)}${field('Booking link', OWNER.booking)}${saveRow}</div></section>
<section class="set"><div><h2>What you do</h2><p class="desc">The bot picks from these when it describes how you can help.</p></div>
  <div class="panel"><div class="field"><label>Services</label><span class="chips"><span class="chip">Website rebuilds</span><span class="chip">Mobile layouts</span><span class="chip">Booking and contact forms</span><span class="chip">Speed fixes</span><span class="chip">Mobile apps</span></span></div><div class="field"><label>Technologies</label><span class="chips"><span class="chip">Next.js</span><span class="chip">React Native</span><span class="chip">WordPress</span><span class="chip">Cloudflare</span></span></div>${field('Availability', 'Two new projects a month, starting January')}${saveRow}</div></section>
<section class="set"><div><h2>Past work and prices</h2><p class="desc">Drafts may link only to these projects and quote only these prices.</p></div>
  <div class="panel" style="padding:0;gap:0">${table([{ t: 'Project' }, { t: 'Link', cls: 'opt' }], [['Bluebird Dental, booking rebuild', 'northlane.example/work/bluebird'], ['Garza Plumbing, new site in 9 days', 'northlane.example/work/garza']].map(([a, b]) => ({ cells: [a, `<span class="muted">${b}</span>`] })))}
    ${table([{ t: 'Service' }, { t: 'From', cls: 'num' }, { t: 'To', cls: 'num' }], [['Website rebuild', '$1,500', '$4,000'], ['Phone layout fix', '$400', '$900']].map((r) => ({ cells: r })))}</div></section>`;
}
const COUNTRIES = {
  'Tier 1, start here': [['United States', 'On', 'Opt-out rules apply', 'pos'], ['Canada', 'Published addresses only', 'A published business address counts as consent', ''], ['Australia', 'Published addresses only', 'A published business address counts as consent', ''], ['New Zealand', 'Published addresses only', 'A published business address counts as consent', ''], ['United Kingdom', 'Off', 'Not checked yet', 'off'], ['Ireland', 'Off', 'Not checked yet', 'off'], ['Netherlands', 'Off', 'Not checked yet', 'off'], ['Sweden', 'Off', 'Not checked yet', 'off'], ['Denmark', 'Off', 'Not checked yet', 'off'], ['Norway', 'Off', 'Not checked yet', 'off'], ['Finland', 'Off', 'Not checked yet', 'off'], ['Switzerland', 'Off', 'Not checked yet', 'off']],
  'Tier 2, large and non-English': ['Germany', 'France', 'Italy', 'Spain', 'Belgium', 'Austria', 'Poland', 'Portugal', 'Luxembourg'].map((c) => [c, 'Off', 'Not checked yet', 'off']),
};
function countriesBody() {
  const total = 35, on = 4;
  const rows = Object.entries(COUNTRIES).flatMap(([tier, list]) => [
    { cells: [`<span class="muted" style="font-weight:400">${tier}</span>`, '', '', ''] },
    ...list.map(([c, mode, note, k]) => ({ cells: [c, `<span style="display:inline-block;width:230px">${select(mode)}</span>`, `<span class="muted">${note}</span>`, k === 'off' ? '<span class="muted">–</span>' : '15 Nov'] })),
  ]);
  return `
${titleRow('Countries', `<b>Cold email is on in ${on} of ${total} countries.</b> The other ${total - on} stay off until their rule has been checked against an official source.`)}
${settingsTabs('Countries')}
<section class="card">${table([{ t: 'Country' }, { t: 'Cold email' }, { t: 'Why', cls: 'opt' }, { t: 'Checked', cls: 'num opt' }], rows)}
<div class="bar-actions"><span class="small muted">Tier 3 holds 14 smaller markets, all off</span><span class="spacer"></span><button class="btn outline sm">Show tier 3</button></div></section>
<p class="small muted" style="margin-top:12px;max-width:720px">Social outreach runs in all ${total} countries, because it answers people's own posts. Turning email on for a country needs a note naming the official source.</p>`;
}

// ------------------------------------------------------------------ Foundations
function foundationsBody() {
  const sw = [['Ground', '--ground', '#f2f4f7'], ['Surface', '--surface', '#ffffff'], ['Raised', '--raised', '#eceef2'], ['Border', '--border', '#e1e4ea'], ['Text', '--text', '#0a0a0a'], ['Muted text', '--muted', '#5b6370'], ['Data', '--data', '#1d5fbf'], ['Data, soft', '--data-soft', '#dfe9f8'], ['Primary', '--primary', '#141414'], ['Positive', '--positive', '#2e7d32'], ['Negative', '--negative', '#c4242a'], ['Notice', '--pill-warning-bg', '#fffbeb']];
  return `
${titleRow('Foundations', `<b>Achromatic ledger.</b> The chrome holds no colour; one ledger-ink blue marks the main data on each screen; status colours appear only on status.`)}
<div style="margin-top:20px" class="stack">
  ${card('Colour', `<div class="swatches">${sw.map(([name, v, hex]) => `<div class="sw"><i style="background:var(${v})"></i><b>${name}</b><span class="small muted mono">${hex}</span></div>`).join('')}</div>`)}
  <div class="cols" style="grid-template-columns:1fr 1fr">
    ${card('Type, Geist', `<p style="font-size:24px;line-height:32px;font-weight:500;letter-spacing:-0.02em">Page title, 24 medium</p><p style="font-size:30px;line-height:36px;font-weight:500;letter-spacing:-0.02em" class="num">412 <span class="muted" style="font-size:14px;letter-spacing:0">lead figure, 30</span></p><p style="font-size:16px;line-height:24px;font-weight:500;margin-top:6px">Section heading, 16 medium</p><p style="margin-top:6px">Body and table cells, 14 regular</p><p class="small muted" style="margin-top:6px">Labels and notes, 12 regular</p><p class="money num" style="margin-top:6px">$3.86 <span class="muted" style="font-weight:400">bold is for money only</span></p>`)}
    ${card('Controls and status', `<div style="display:flex;gap:8px;flex-wrap:wrap"><button class="btn primary">Approve sequence</button><button class="btn secondary">Pause sending</button><button class="btn outline">Snooze</button><button class="btn text danger">Reject</button></div><div class="chips" style="margin-top:16px">${pill('Working', 'pos')}${pill('Replied', 'data')}${pill('Urgent', 'warn')}${pill('Stop', 'neg')}${pill('Qualified')}</div><div style="margin-top:16px;display:flex;align-items:center;gap:16px">${strip([{ day: 0, kind: 'sent' }, { day: 3, kind: 'reply' }, { day: 4, kind: 'cancelled' }, { day: 10, kind: 'planned' }])}${stripLegend(['sent', 'planned', 'reply', 'cancelled'])}</div><p class="small muted" style="margin-top:8px">The sequence strip: one line for ten days, one mark per step.</p><div style="margin-top:16px;display:flex;gap:12px;align-items:center"><span style="width:200px">${select('Any stage')}</span><span class="toggle on"></span><span class="toggle"></span></div>`)}
  </div>
</div>`;
}


// ------------------------------------------------------------------ Fleet (version 2)
const BOTS = [
  { slug: 'web', name: BOT_NAME, goal: 'Book calls', state: 'Running', sent: sentToday, cap: capToday, ready: 37, capTomorrow: 15, replies: 2, needs: waiting, tokIn: 412, tokOut: 38, cents: spendToday, budget: BUDGET, cpu: 2.1, mem: 48, netIn: 18, netOut: 6, senders: '1 ramping', href: 'overview.html' },
  { slug: 'acct', name: 'Accounting firm leads', goal: 'Book calls', state: 'Running', sent: 22, cap: 45, ready: 18, capTomorrow: 51, replies: 1, needs: 12, tokIn: 655, tokOut: 61, cents: 31, budget: 150, cpu: 3.8, mem: 52, netIn: 31, netOut: 11, senders: '1 healthy, 2 ramping', href: 'fleet-bot.html' },
  { slug: 'app', name: 'Invoicing app launch', goal: 'Get signups', state: 'Running', sent: 12, cap: 30, ready: 64, capTomorrow: 30, replies: 0, needs: 3, tokIn: 180, tokOut: 22, cents: 9, budget: 100, cpu: 1.2, mem: 44, netIn: 9, netOut: 3, senders: '2 ramping', href: '#' },
  { slug: 'aud', name: 'Studio audience', goal: 'Grow audience', state: 'Paused', sent: 0, cap: 0, ready: null, capTomorrow: 0, replies: 0, needs: 0, tokIn: 0, tokOut: 0, cents: 0, budget: 50, cpu: 0.1, mem: 41, netIn: 0, netOut: 0, senders: 'No email', href: '#' },
];
const FLEET_SVC = { cpu: 0.4, mem: 38 };
const MAX_BOTS = 5;
const fleetNeeds = sum(BOTS, 'needs');
const fleetSent = sum(BOTS, 'sent');
const fleetCap = sum(BOTS, 'cap');
const fleetCents = sum(BOTS, 'cents');
const fleetBudget = sum(BOTS, 'budget');
const fleetTokIn = sum(BOTS, 'tokIn');
const fleetTokOut = sum(BOTS, 'tokOut');
const stackMem = sum(BOTS, 'mem') + FLEET_SVC.mem;
const stackCpu = Math.round((sum(BOTS, 'cpu') + FLEET_SVC.cpu) * 10) / 10;
assert.equal(BOTS[0].needs, waiting);
assert.equal(fleetNeeds, 23);
const STATE_PILL = { Running: 'pos', Paused: '', Stopped: 'neg', Planning: 'data', Draft: '' };
const kTok = (k) => (k >= 1000 ? `${(k / 1000).toFixed(2)}M` : `${k}k`);
const miniTrack = (a, b) => `<span class="track" style="display:block;width:96px;margin-top:6px"><i style="width:${b ? Math.min((a / b) * 100, 100) : 0}%"></i></span>`;

// R4 fleet view: slot 4 has no approved strategy yet, so its row shows Planning and Needs you lists Strategy to approve.
// BOTS stays unchanged above so fleet-bot.html and fleet-new-bot.html keep their exact figures.
const FLEET_BOTS = [
  ...BOTS.slice(0, 3).map((b) => ({ ...b, approvedStrategy: true, waitingStrategies: 0 })),
  { slug: 'pet', name: 'Clients for the pet clinic', goal: 'Book calls', state: 'Planning', approvedStrategy: false, waitingStrategies: 1, sent: 0, cap: 0, ready: null, capTomorrow: 0, replies: 0, needs: 1, tokIn: 14, tokOut: 3, cents: 2, budget: 100, cpu: 0.2, mem: 42, netIn: 1, netOut: 1, senders: '1 ramping', href: 'strategy.html' },
];
for (const b of FLEET_BOTS) assert.equal(b.state === 'Planning', !b.approvedStrategy, b.name);
assert.equal(FLEET_BOTS[3].needs, FLEET_BOTS[3].waitingStrategies);

const FLEET_BOTS_R5 = [
  { ...FLEET_BOTS[0], postsToday: BOT1_POSTS_TODAY, postsWaiting: POSTS_PER_WEEK, needs: waiting + POSTS_PER_WEEK },
  { ...FLEET_BOTS[1], postsToday: 0, postsWaiting: 0 },
  { ...FLEET_BOTS[2], postsToday: 2, postsWaiting: 0 },
  { ...FLEET_BOTS[3], postsToday: 0, postsWaiting: 0 },
];

const fleetSide = (current, bots = BOTS) => {
  const needsTotal = sum(bots, 'needs');
  return `
    <a class="brand" href="fleet.html">${mark()}<b>Outreach</b></a>
    <p class="scope small muted">${esc(OWNER.name)}'s bots</p>
    <nav class="nav" aria-label="Fleet">${[['fleet', 'Fleet', 'fleet.html'], ['approvals', 'Needs you', '#', bots.length ? needsTotal : 0], ['resources', 'Resources', '#']].map(navLink(current)).join('')}</nav>
    <p class="nav-label">Bots, ${bots.length} of ${MAX_BOTS}</p>
    <nav class="nav" aria-label="Bots">${bots.map((b) => `<a href="${b.href}" ${current === b.slug ? 'aria-current="page"' : ''}><span class="dot ${b.state === 'Running' ? '' : 'idle'}" style="margin:0 5px"></span><span class="clip">${esc(b.name)}</span>${b.needs ? `<span class="count">${b.needs}</span>` : ''}</a>`).join('')}<a href="fleet-new-bot.html" ${current === 'new' ? 'aria-current="page"' : ''}>${icon('plus')}<span>Add a bot</span></a></nav>
    <div class="side-foot">
      <nav class="nav" aria-label="Settings">${navLink(current)(['settings', 'Fleet settings', '#'])}</nav>
      <p class="status-row small muted"><span class="dot ${bots.length ? '' : 'idle'}"></span>${bots.length ? `${bots.filter((b) => b.state === 'Running').length} of ${bots.length} bots running` : 'No bots yet'}</p>
    </div>`;
};

const fleetSideR5 = (current, bots = FLEET_BOTS_R5) => {
  const needsTotal = sum(bots, 'needs');
  return `
    <a class="brand" href="fleet.html">${mark()}<b>Outreach</b></a>
    <p class="scope small muted">${esc(OWNER.name)}'s bots</p>
    <nav class="nav" aria-label="Fleet">${[['fleet', 'Fleet', 'fleet.html'], ['approvals', 'Needs you', '#', bots.length ? needsTotal : 0], ['publishing', 'Publishing', 'fleet-publishing.html'], ['resources', 'Resources', '#']].map(navLink(current)).join('')}</nav>
    <p class="nav-label">Bots, ${bots.length} of ${MAX_BOTS}</p>
    <nav class="nav" aria-label="Bots">${bots.map((b) => `<a href="${b.href}" ${current === b.slug ? 'aria-current="page"' : ''}><span class="dot ${b.state === 'Running' ? '' : 'idle'}" style="margin:0 5px"></span><span class="clip">${esc(b.name)}</span>${b.needs ? `<span class="count">${b.needs}</span>` : ''}</a>`).join('')}<a href="fleet-new-bot.html" ${current === 'new' ? 'aria-current="page"' : ''}>${icon('plus')}<span>Add a bot</span></a></nav>
    <div class="side-foot">
      <nav class="nav" aria-label="Settings">${navLink(current)(['settings', 'Fleet settings', '#'])}</nav>
      <p class="status-row small muted"><span class="dot ${bots.length ? '' : 'idle'}"></span>${bots.length ? `${bots.filter((b) => b.state === 'Running').length} of ${bots.length} bots running` : 'No bots yet'}</p>
    </div>`;
};

function memChart(nowMem = stackMem) {
  const high = nowMem > 300;
  const W = 700, H = 276, L = high ? 68 : 52, R = 12, T = 14, B = 28;
  const MAX = high ? 1500 : 300;
  const steps = high ? [0, 500, 1000, 1500] : [0, 100, 200, 300];
  // Stack memory in MB, one point per hour for 24 hours; the last point is now.
  const pts = high
    ? [812, 811, 810, 810, 811, 810, 812, 815, 824, 1102, 1106, 1108, 1105, 1109, 1112, 1107, 1104, 1110, 1114, 1109, 1106, 1105, 1108, nowMem]
    : [181, 181, 180, 180, 181, 180, 181, 182, 205, 214, 219, 221, 220, 222, 224, 221, 219, 222, 225, 223, 220, 219, 221, nowMem];
  const x = (i) => L + (i * (W - L - R)) / (pts.length - 1);
  const y = (v) => T + (H - T - B) * (1 - v / MAX);
  const grid = steps.map((v) => `<path d="M${L} ${y(v)}H${W - R}" style="stroke:var(--grid);stroke-width:1"/><text x="${L - 8}" y="${y(v) + 4}" text-anchor="end" style="fill:var(--faint);font-size:12px">${n(v)} MB</text>`).join('');
  const line = pts.map((v, i) => `${i ? 'L' : 'M'}${x(i).toFixed(1)} ${y(v).toFixed(1)}`).join(' ');
  const labels = [[0, '12:00'], [6, '18:00'], [12, '00:00'], [18, '06:00'], [23, 'Now']].map(([i, t]) => `<text x="${x(i)}" y="${H - 8}" text-anchor="${i === 23 ? 'end' : 'middle'}" style="fill:${i === 23 ? 'var(--text)' : 'var(--faint)'};font-size:12px">${t}</text>`).join('');
  const note = `<path d="M${x(8)} ${T}V${y(0)}" style="stroke:var(--faint);stroke-width:1"/><text x="${x(8) + 6}" y="${T + 10}" style="fill:var(--muted);font-size:12px">Sending hours began</text>`;
  return `<svg viewBox="0 0 ${W} ${H}" width="100%" role="img" aria-label="Memory used by all containers over 24 hours">${grid}${note}<path d="${line}" style="fill:none;stroke:var(--data);stroke-width:2"/>${labels}</svg>`;
}

function fleetRowR5(b) {
  const dash = '<span class="muted">–</span>';
  const head = `<a href="${b.href}">${esc(b.name)}</a> ${pill(b.state, STATE_PILL[b.state])}<span class="two">${b.goal}${b.state === 'Planning' ? ', no approved strategy yet' : ''}</span><span class="m-sub">${b.state === 'Stopped' ? 'Stopped' : `${b.cap ? `${b.sent} of ${b.cap} sent` : 'Not sending yet'}${b.postsToday ? `, ${b.postsToday} posts` : ''}, ${money(b.cents)} today`}</span>`;
  if (b.state === 'Stopped') {
    return { cells: [head, dash, dash, dash, dash, dash, dash, dash, dash, dash] };
  }
  return {
    cells: [
      head,
      b.cap ? `${b.sent} <span class="muted">of ${b.cap}</span>${miniTrack(b.sent, b.cap)}` : dash,
      b.postsToday ? `${b.postsToday}` : '<span class="muted">0</span>',
      b.ready === null ? dash : `${b.ready}${b.ready < b.capTomorrow ? ` ${pill('Short', 'warn')}` : ''}<span class="two">${b.capTomorrow} can go tomorrow</span>`,
      b.replies,
      b.needs ? `<b style="font-weight:500">${b.needs}</b>` : '<span class="muted">0</span>',
      b.tokIn ? `${kTok(b.tokIn + b.tokOut)}<span class="two">${kTok(b.tokIn)} in, ${kTok(b.tokOut)} out</span>` : '<span class="muted">0</span>',
      `<span class="money">${money(b.cents)}</span> <span class="muted">of ${money(b.budget)}</span>${miniTrack(b.cents, b.budget)}`,
      `${b.cpu.toFixed(1)}%`,
      `${b.mem} MB`,
    ],
  };
}
assert.equal(fleetRowR5({ ...FLEET_BOTS_R5[0], state: 'Stopped' }).cells[2], '<span class="muted">–</span>');

function fleetRowR6(b) {
  const dash = '<span class="muted">–</span>';
  const s = b.socialToday;
  const socialTotal = s.comments + s.connects + s.messages;
  const head = `<a href="${b.href}">${esc(b.name)}</a> ${pill(b.state, STATE_PILL[b.state])}<span class="two">${b.goal}${b.state === 'Planning' ? ', no strategy yet' : ''}</span><span class="m-sub">${b.state === 'Stopped' ? 'Stopped' : `${b.cap ? `${b.sent} of ${b.cap} sent` : 'Not sending yet'}${b.postsToday ? `, ${b.postsToday} posts` : ''}${s.comments ? `, ${s.comments} comments` : ''}, ${money(b.cents)} today`}</span>`;
  if (b.state === 'Stopped') {
    return { cells: [head, dash, dash, dash, dash, dash, dash, dash, dash, dash] };
  }
  const topLine = b.postsToday
    ? `${b.postsToday} ${b.postsToday === 1 ? 'post' : 'posts'}`
    : s.comments
      ? `${s.comments} ${s.comments === 1 ? 'comment' : 'comments'}`
      : '';
  const subParts = [];
  if (b.postsToday && s.comments) subParts.push(`${s.comments} ${s.comments === 1 ? 'comment' : 'comments'}`);
  if (s.connects) subParts.push(`${s.connects} ${s.connects === 1 ? 'req' : 'reqs'}`);
  if (s.messages) subParts.push(`${s.messages} ${s.messages === 1 ? 'msg' : 'msgs'}`);
  const socialSub = subParts.length ? subParts.join(', ') : (b.socialNote || '');
  const socialCell = topLine || socialTotal
    ? `${topLine || `${socialTotal} social`}${socialSub ? `<span class="two" style="white-space:normal;max-width:108px">${esc(socialSub)}</span>` : ''}`
    : `<span class="muted">0</span>${b.socialNote ? `<span class="two">${esc(b.socialNote)}</span>` : ''}`;
  const env = b.envSlot ? ENVIRONMENTS.find((e) => e.slot === b.envSlot) : null;
  const ownEnv = env && !env.shared && env.running ? env : null;
  const rowCpu = ownEnv ? b.cpu + ownEnv.cpu : b.cpu;
  const rowMem = ownEnv ? b.mem + ownEnv.mem : b.mem;
  const memSub = ownEnv
    ? `<span class="two">${b.mem} + ${ownEnv.mem} MB</span>`
    : env && env.shared
      ? '<span class="two">+ shared</span>'
      : '';
  return {
    cells: [
      head,
      b.cap ? `${b.sent} <span class="muted">of ${b.cap}</span>${miniTrack(b.sent, b.cap)}` : dash,
      socialCell,
      b.ready === null ? dash : `${b.ready}${b.ready < b.capTomorrow ? ` ${pill('Short', 'warn')}` : ''}<span class="two">${b.capTomorrow} can go tomorrow</span>`,
      b.replies,
      b.needs ? `<b style="font-weight:500">${b.needs}</b>` : '<span class="muted">0</span>',
      b.tokIn ? `${kTok(b.tokIn + b.tokOut)}<span class="two">${kTok(b.tokIn)} in, ${kTok(b.tokOut)} out</span>` : '<span class="muted">0</span>',
      `<span class="money">${money(b.cents)}</span> <span class="muted">of ${money(b.budget)}</span>${miniTrack(b.cents, b.budget)}`,
      `${rowCpu.toFixed(1)}%`,
      `${rowMem} MB${memSub}`,
    ],
  };
}

function fleetBody() {
  const bots = FLEET_BOTS_R6;
  const sharedEnv = ENVIRONMENTS[0];
  const stoppedEnv = ENVIRONMENTS[1];
  const fNeeds = fleetTotalNeedsR6(bots);
  const fSent = sum(bots, 'sent');
  const fCap = sum(bots, 'cap');
  const fPosts = sum(bots, 'postsToday');
  const fComments = bots.reduce((a, b) => a + b.socialToday.comments, 0);
  const fConnects = bots.reduce((a, b) => a + b.socialToday.connects, 0);
  const fMessages = bots.reduce((a, b) => a + b.socialToday.messages, 0);
  const fCents = sum(bots, 'cents');
  const fBudget = sum(bots, 'budget');
  const fTokIn = sum(bots, 'tokIn');
  const fTokOut = sum(bots, 'tokOut');
  const runningEnvs = ENVIRONMENTS.filter((e) => e.running);
  const fMem = sum(bots, 'mem') + FLEET_SVC.mem + sum(runningEnvs, 'mem');
  const fCpu = Math.round((sum(bots, 'cpu') + FLEET_SVC.cpu + sum(runningEnvs, 'cpu')) * 10) / 10;
  const fRx = sum(bots, 'netIn') + 1 + sum(runningEnvs, 'netIn');
  const fTx = sum(bots, 'netOut') + 1 + sum(runningEnvs, 'netOut');
  const short = bots.find((b) => b.ready !== null && b.ready < b.capTomorrow);
  const sharedRow = {
    cells: [
      `<a href="environment.html">${esc(sharedEnv.name)}</a> ${pill('Shared')}<span class="two">Bots 1 and 2 · counted once</span>`,
      '<span class="muted">–</span>',
      `<span class="muted">${sharedEnv.accounts[0].today.comment} comments</span><span class="two" style="white-space:normal;max-width:108px">${sharedEnv.accounts[0].today.connect} reqs, ${sharedEnv.accounts[0].today.message} msgs</span>`,
      '<span class="muted">–</span>',
      '<span class="muted">–</span>',
      '<span class="muted">–</span>',
      '<span class="muted">–</span>',
      '<span class="muted">–</span>',
      `${sharedEnv.cpu.toFixed(1)}%`,
      `${sharedEnv.mem} MB`,
    ],
  };
  const rows = [fleetRowR6(bots[0]), fleetRowR6(bots[1]), sharedRow, fleetRowR6(bots[2]), fleetRowR6(bots[3])];
  const needs = [
    ['LinkedIn stopped: asked to sign in again', `${stoppedEnv.name} · ${bots[2].name}`, 'Stopped at 10:48; sign in through the browser view, then press "I\'ve signed in"', 'Sign in', 'environment.html'],
    ['Strategy to approve', 'Clients for the pet clinic', 'Version 1 is waiting; nothing runs until you approve it', 'Review', 'strategy.html'],
    ['2 replies to answer', BOT_NAME, '1 asks for a call, 1 asks about price', 'Open', 'inbox.html'],
    [`${SOCIAL_APPROVALS.length} LinkedIn drafts to approve`, BOT_NAME, '1 comment, 1 connection request and 2 messages, each with its signal', 'Review', 'approvals-social.html'],
    ['12 sequences to approve', 'Accounting firm leads', 'Oldest has waited 2 h 5 m', 'Review', '#'],
    [`${approvals.sequences} sequences to approve`, BOT_NAME, 'Oldest has waited 3 h 10 m', 'Review', 'approvals.html'],
    [`${POSTS_PER_WEEK} posts to approve`, BOT_NAME, 'Week of Mon 7 Dec; posts always wait for you', 'Review', 'posts.html'],
    ['3 spot checks', 'Invoicing app launch', 'Sent without waiting; 1 in 10 shown to you', 'Check', 'approvals-spot-check.html'],
  ];
  assert.equal(fNeeds, 1 + 1 + 2 + SOCIAL_APPROVALS.length + 12 + approvals.sequences + POSTS_PER_WEEK + 3);
  const containerRows = [
    { cells: ['Fleet service', '<span class="muted">Main screen, shared lists and browser turns</span>', `${FLEET_SVC.cpu.toFixed(1)}%`, `${FLEET_SVC.mem} MB`, '1 MB', '1 MB', '08:02'] },
    ...bots.map((b, i) => ({
      cells: [esc(b.name), `<span class="muted">Bot ${i + 1}</span>`, `${b.cpu.toFixed(1)}%`, `${b.mem} MB`, `${b.netIn} MB`, `${b.netOut} MB`, '08:02'],
    })),
    ...ENVIRONMENTS.map((e) => {
      const usedBy = e.bots.length ? e.bots.map((sl) => bots[sl - 1].name).join(' and ') : 'Not used by a bot';
      const badge = !e.running ? ` ${pill('Stopped')}` : e.shared ? ` ${pill('Shared')}` : '';
      const dash = '<span class="muted">–</span>';
      return {
        cells: [
          `<a href="environment.html">${esc(e.name)}</a>${badge}`,
          `<span class="muted">Browser environment · ${esc(usedBy)}</span>`,
          e.running ? `${e.cpu.toFixed(1)}%` : dash,
          e.running ? `${e.mem} MB` : dash,
          e.running ? `${e.netIn} MB` : dash,
          e.running ? `${e.netOut} MB` : dash,
          e.running ? esc(e.upSince) : dash,
        ],
      };
    }),
  ];
  return `
${titleRow('Fleet', `<b>${fNeeds} items are waiting on you across ${bots.filter((b) => b.needs).length} bots and 1 browser.</b> ${short.name} has ${short.ready} leads ready and room to send ${short.capTomorrow} tomorrow.`, `<a class="btn secondary" href="#">Pause all sending</a><a class="btn primary" href="#">Review ${fNeeds} items</a>`)}
<div class="scope-row">${seg(['Today', '7 days', '30 days'], 'Today')}<span class="stamp">Updated ${NOW}</span></div>
<div class="stack">
  ${kpis([
    { lead: true, k: 'Waiting on you', v: fNeeds, c: `across ${bots.filter((b) => b.needs).length} bots and 1 stopped account` },
    { k: 'Today\'s work', v: `${fSent}<small>of ${fCap} emails</small>`, c: `${fPosts} posts, ${fComments} comments, ${fConnects} requests, ${fMessages} messages` },
    { k: 'Replies today', v: sum(bots, 'replies'), c: '1 asks for a call' },
    { money: true, k: 'Model spend today', v: `${money(fCents)}<small>of ${money(fBudget)}</small>`, c: 'all budgets together' },
    { k: 'Tokens today', v: kTok(fTokIn + fTokOut), c: `${kTok(fTokIn)} in, ${kTok(fTokOut)} out` },
  ])}
  <section class="card"><div class="card-h"><h2>Bots</h2><span class="small muted">${bots.length} of ${MAX_BOTS} in use · shared browsers shown once</span></div><div class="card-b flush tight" style="overflow-x:auto">${table(
    [{ t: 'Bot' }, { t: 'Sent today' }, { t: 'Social', cls: 'opt' }, { t: 'Leads ready', cls: 'opt' }, { t: 'Replies', cls: 'num' }, { t: 'Needs you', cls: 'num' }, { t: 'Tokens', cls: 'num opt' }, { t: 'Cost today', cls: 'opt' }, { t: 'CPU', cls: 'num opt' }, { t: 'Memory', cls: 'num opt' }],
    rows,
    { foot: `<tr><td colspan="10"><a href="fleet-new-bot.html" class="muted" style="display:inline-flex;align-items:center;gap:8px">${icon('plus')}Add a bot. 1 place is free.</a></td></tr>` },
  )}</div></section>
  <!-- 1136 = 562 + 12 + 562 -->
  <div class="cols" style="grid-template-columns:1fr 1fr">
    <section class="card"><div class="card-h"><h2>Needs you</h2><span class="small muted">Most urgent first</span></div><div class="card-b flush"><div class="rows">${needs.map(([what, bot, note, act, href]) => `<a href="${href}"><span><b style="font-weight:500">${what}</b> <span class="muted">${esc(bot)}</span><br><span class="small muted">${note}</span></span><span class="end btn outline sm">${act}</span></a>`).join('')}</div></div></section>
    ${card('Memory used by the whole stack', memChart(fMem), { right: `<span class="small muted">${n(fMem)} MB now, ${fCpu.toFixed(1)}% CPU</span>` })}
  </div>
  <section class="card"><div class="card-h"><h2>Containers</h2><span class="small muted">Measured every 15 seconds · shared browsers counted once</span></div><div class="card-b flush tight" style="overflow-x:auto">${table(
    [{ t: 'Service or browser' }, { t: 'Runs', cls: 'opt' }, { t: 'CPU', cls: 'num' }, { t: 'Memory', cls: 'num' }, { t: 'Received today', cls: 'num opt' }, { t: 'Sent today', cls: 'num opt' }, { t: 'Up since', cls: 'num opt' }],
    containerRows,
    { foot: `<tr><td class="muted">Whole stack</td><td class="opt"></td><td class="num">${fCpu.toFixed(1)}%</td><td class="num">${n(fMem)} MB</td><td class="num opt">${fRx} MB</td><td class="num opt">${fTx} MB</td><td class="opt"></td></tr>` },
  )}</div></section>
</div>`;
}

function fleetBotBody() {
  const b = FLEET_BOTS_R6[1];
  const env = ENVIRONMENTS[0];
  const senders = [['ana@ledgerline.example', 'Healthy', 30, 14, 1, 0], ['ben@ledgerline.example', 'Ramping, day 6 of 21', 12, 6, 0, 0], ['cara@ledgerline.example', 'Ramping, day 2 of 21', 6, 2, 0, 0]];
  assert.equal(senders.reduce((a, r) => a + r[3], 0), b.sent);
  const totalCpu = (b.cpu + env.cpu).toFixed(1);
  const totalMem = b.mem + env.mem;
  const browserChoices = [
    ['Its own', `Creates a separate browser named after ${b.name}, with its own sign-ins and daily caps.`, false],
    [`Bot 1's (${env.name})`, `Shares ${env.name} with ${BOT_NAME}. They take turns one action at a time and share its daily caps.`, true],
    [`Bot 3's (${ENVIRONMENTS[1].name})`, `Shares ${ENVIRONMENTS[1].name} with ${FLEET_BOTS_R6[2].name}.`, false],
    ['None', 'No browser channel. Email and social publishing keep working.', false],
  ];
  const resourceRows = [
    {
      cells: [
        `This bot<span class="two">${esc(b.name)}</span>`,
        `${b.cpu.toFixed(1)}%`,
        `${b.mem} MB`,
        `${b.netIn} MB in, ${b.netOut} MB out`,
      ],
    },
    {
      cells: [
        `<a href="environment.html">${esc(env.name)}</a> ${pill('Shared')}<span class="two">Shared with ${esc(BOT_NAME)}</span>`,
        `${env.cpu.toFixed(1)}%`,
        `${env.mem} MB`,
        `${env.netIn} MB in, ${env.netOut} MB out`,
      ],
    },
  ];
  return `
<p class="small muted" style="margin-bottom:8px"><a href="fleet.html">Fleet</a> / ${esc(b.name)}</p>
${titleRow(esc(b.name), `<b>Running since 08:02.</b> ${b.ready} leads are ready and ${b.capTomorrow} emails can go tomorrow, so it will run short.`, `<button class="btn secondary">Pause bot</button><a class="btn primary" href="#">Open its dashboard</a>`)}
<div style="margin-top:20px" class="stack">
  ${kpis([
    { lead: true, k: 'Needs you', v: b.needs, c: '12 sequences to approve' },
    { k: 'Today\'s work', v: `${b.sent}<small>of ${b.cap} emails</small>`, c: `${b.socialToday.comments} comments, ${b.socialToday.connects} request, ${b.socialToday.messages} messages on LinkedIn` },
    { money: true, k: 'Cost today', v: `${money(b.cents)}<small>of ${money(b.budget)}</small>`, c: `${kTok(b.tokIn)} tokens in, ${kTok(b.tokOut)} out` },
    { k: 'CPU and memory', v: `${totalCpu}%<small>${totalMem} MB</small>`, c: `${b.mem} MB bot + ${env.mem} MB shared browser` },
  ])}
  <div class="cols" style="grid-template-columns:minmax(0,1fr) 384px">
    <div class="stack">
      <section class="card"><div class="card-h"><h2>Mailboxes</h2><span class="small muted">ledgerline.example, DNS checked today</span></div><div class="card-b flush tight" style="overflow-x:auto">${table(
        [{ t: 'Mailbox' }, { t: 'State' }, { t: 'Sent today', cls: 'num' }, { t: 'Bounces, 7 days', cls: 'num opt' }, { t: 'Stop requests, 7 days', cls: 'num opt' }],
        senders.map(([a, st, cap, sent, bo, stp]) => ({ cells: [a, pill(st, st === 'Healthy' ? 'pos' : ''), `${sent} <span class="muted">of ${cap}</span>`, bo || '<span class="muted">0</span>', stp || '<span class="muted">0</span>'] })),
      )}</div></section>
      ${card('The job', `<dl class="kv"><dt>Goal</dt><dd>${b.goal}</dd><dt>Brief</dt><dd>Find owner-run businesses in Texas with 5 to 30 staff that do their own bookkeeping, and offer a fixed-price monthly accounting service.</dd><dt>Speaks as</dt><dd>Ana Ortiz, Ledgerline Accounting</dd><dt>Strategy</dt><dd>Version 2, approved Mon 30 Nov <a class="btn text sm" href="#">Open</a></dd></dl>`)}
      ${card(
        'Resources',
        table(
          [{ t: 'Part' }, { t: 'CPU', cls: 'num' }, { t: 'Memory', cls: 'num' }, { t: 'Network today', cls: 'num opt' }],
          resourceRows,
          { foot: `<tr><td class="muted">Together</td><td class="num">${totalCpu}%</td><td class="num">${totalMem} MB</td><td class="num opt muted">Database 14 MB, backed up 03:00</td></tr>` },
        ),
        { flush: true, right: '<span class="small muted">Shared browser counted once on Fleet</span>' },
      )}
    </div>
    <div class="stack">
      ${card('Limits', `<dl class="kv" style="grid-template-columns:132px minmax(0,1fr)"><dt>Daily budget</dt><dd class="num">${money(b.budget)}</dd><dt>Countries</dt><dd>United States</dd><dt>Approval</dt><dd>Review all <span class="small muted">14 of 20 approved unedited</span></dd><dt>Working hours</dt><dd class="num">09:00 to 17:00</dd></dl>`)}
      ${card(
        'Browser',
        `<div style="display:flex;flex-direction:column;gap:8px">
          ${browserChoices.map(([label, desc, on]) => `<div class="input" style="display:flex;flex-direction:column;gap:2px;${on ? 'border-color:var(--text)' : ''}"><div style="display:flex;align-items:center;justify-content:space-between;gap:8px"><b style="font-weight:500">${esc(label)}</b>${on ? pill('Selected', 'pos') : ''}</div><span class="small muted">${esc(desc)}</span></div>`).join('')}
        </div>
        <div style="display:flex;align-items:center;justify-content:space-between;gap:12px;margin-top:12px;padding-top:12px;border-top:1px solid var(--rule);flex-wrap:wrap">
          <span class="small muted">LinkedIn is ${pill('Live', 'pos')} · <a href="environment.html" style="text-decoration:underline;color:var(--text)">Open ${esc(env.name)}</a></span>
          <button class="btn secondary sm">Save</button>
        </div>
        <p class="small muted" style="margin-top:8px">Changes take effect at this bot's next turn.</p>`,
      )}
    </div>
  </div>
</div>`;
}

function newBotBody() {
  const goals = [['Book calls', 'A lead agrees to talk. For finding clients.', true], ['Get signups', 'A lead tries or buys the product. You mark who did.', false], ['Grow audience', 'Posts and replies only. No cold email.', false]];
  return `
<p class="small muted" style="margin-bottom:8px"><a href="fleet.html">Fleet</a> / New bot</p>
${titleRow('New bot', `<b>Place 5 of ${MAX_BOTS}.</b> Nothing runs until you approve the strategy it proposes.`, '<button class="btn secondary">Save as draft</button><button class="btn primary">Create and propose a strategy</button>')}
<div style="margin-top:16px">
  <section class="set"><div><h2>Start from</h2><p class="desc">A starting point fills in the goal and asks the right questions. You can change everything it sets.</p></div>
    <div class="panel"><div class="grid3">${STARTS.map(([t, d], i) => `<div class="input" style="${i === 2 ? 'border-color:var(--text)' : ''}"><b style="font-weight:500">${t}</b><br><span class="small muted">${d}</span></div>`).join('')}</div></div></section>
  <section class="set"><div><h2>The job</h2><p class="desc">Name it the way you would say it out loud. The goal decides what the bot counts as success.</p></div>
    <div class="panel">${field('Name', 'Clients for the pet clinic')}<div class="field"><label>Goal</label><div class="grid3">${goals.map(([g, d, on]) => `<div class="input" style="${on ? 'border-color:var(--text)' : ''}"><b style="font-weight:500">${g}</b><br><span class="small muted">${d}</span></div>`).join('')}</div></div></div></section>
  <section class="set"><div><h2>The brief</h2><p class="desc">In your own words. The bot builds its strategy from this and may state nothing that is not here or on the lead's own site.</p></div>
    <div class="panel">${field('What is being offered', 'A mobile vet visit for cats and dogs, same week, from $85.', { area: true })}${field('Who it is for, and where', 'Pet owners and small rescues within 20 miles of Austin, Texas.', { area: true })}${field('Proof you can point to', '', { area: true })}${field('Never say', 'Never promise emergency care.', { area: true })}</div></section>
  <section class="set"><div><h2>Who it speaks as</h2><p class="desc">Added to the end of every email, with the opt-out line.</p></div>
    <div class="panel"><div class="grid2">${field('Name', '')}${field('Business', '')}</div>${field('Business address', '')}${field('Booking or signup link', '')}</div></section>
  <section class="set"><div><h2>Limits</h2><p class="desc">The bot stops drafting for the day when its budget is spent. Its container can share another bot's browser later.</p></div>
    <div class="panel"><div class="grid3">${field('Daily model budget', '$1.00')}<div class="field"><label>Countries</label>${select('United States')}</div><div class="field"><label>Browser</label>${select('Its own')}</div></div></div></section>
</div>`;
}


// ------------------------------------------------------------------ First run and connections (a product anyone can set up)
const STARTS = [
  ['Freelancer finding clients', 'Designer, developer, writer, consultant'],
  ['Agency filling its pipeline', 'A studio or team selling a service'],
  ['Local service business', 'Customers near you'],
  ['Promoting a product or app', 'Signups, mostly through social channels'],
  ['Growing an audience', 'Posts and replies, no cold email'],
  ['Start from nothing', 'Fill everything in yourself'],
];
// The three ways to send, in PRD-v2 §9.4's words, with the cap each applies (architecture-fleet §13.1).
const WAYS = [
  { t: 'Gmail or Google Workspace', for: 'For trying the product, and low volume.', limit: 'About 20 to 30 new contacts a day per mailbox. Google may suspend a mailbox used for heavier cold outreach.', needs: 'Needs an app password', cap: 20 },
  { t: 'Any other mailbox', for: 'For business email you already have elsewhere.', limit: 'Whatever that provider tolerates. The same per-mailbox caps apply.', needs: 'Needs its IMAP and SMTP details', cap: 20 },
  { t: 'Your own mail server', for: 'For volume.', limit: 'About 30 a day per mailbox, across as many mailboxes as your server and domains allow.', needs: 'Needs a rented server and a domain, set up from the mail server guide', cap: 30 },
];
const wayCards = (on) => `<div class="grid3">${WAYS.map((w, i) => `<div class="input" style="display:flex;flex-direction:column;gap:6px;${i === on ? 'border-color:var(--text)' : ''}"><b style="font-weight:500">${w.t}</b><span class="small muted">${w.for} ${w.limit}</span><span class="small">${w.needs}</span><span class="small" style="margin-top:auto;padding-top:6px;border-top:1px solid var(--rule)">Cap it applies: <b style="font-weight:500">${w.cap} a day</b></span></div>`).join('')}</div>`;
const secretField = (label, state) => `<div class="field"><label>${label}</label><span class="input" style="display:flex;justify-content:space-between;gap:12px"><span class="muted">${state}</span><span style="font-weight:500">Replace</span></span></div>`;

function welcomeBody() {
  const steps = [['The rules every bot follows', 'Done'], ['Describe the job', 'Done'], ['Connect a model', 'Now'], ['Connect a way to send', ''], ['Read the proposed strategy', '']];
  const rules = ['Every email says who it is from and how to stop it.', 'Anyone who says stop is never contacted again, by any bot.', 'Daily caps and each country\'s rule are built in.', 'Nothing is sent until you approve it.'];
  return `
${titleRow('Set up your first bot', `<b>Step 3 of ${steps.length}.</b> About ten minutes in all. You can skip a step and finish it later.`)}
<!-- 1136 = 360 + 12 + 764 -->
<div class="panes" style="margin-top:20px">
  <div class="stack">
    <nav class="card queue" style="position:static" aria-label="Steps">${steps.map(([t, st], i) => `<a href="#" ${st === 'Now' ? 'aria-current="true"' : ''}><span class="l1"><b>${i + 1}. ${t}</b><span class="when">${st === 'Done' ? pill('Done', 'pos') : ''}</span></span></a>`).join('')}</nav>
    ${card('Always on, in every bot', `<ul style="list-style:none;display:flex;flex-direction:column;gap:10px">${rules.map((r) => `<li class="muted">${r}</li>`).join('')}</ul><p class="small muted" style="margin-top:12px">You answer for what your bots send. These rules cannot be switched off.</p>`)}
  </div>
  <div class="stack">
    <section class="card">
      <div class="card-h"><div><h2>Connect a model</h2><p class="muted">The model plans the strategy, scores leads and writes drafts for this bot. You pay the provider directly, and each bot stops for the day when its budget is spent.</p></div></div>
      <div class="card-b"><div class="stack" style="gap:16px;max-width:620px">
        <div class="field"><label>Provider</label>${select('OpenRouter')}<span class="small muted">Any provider that speaks the same interface works, including a model running on this machine, which costs nothing.</span></div>
        ${field('Key', 'Paste your key')}
        <div class="grid2">${field('For sorting and scoring', 'deepseek/deepseek-chat', { mono: true })}${field('For planning and writing', 'anthropic/claude-haiku-5.5', { mono: true })}</div>
        <p class="small muted" style="margin-top:-8px">The first model sorts leads, classifies replies and picks quotes from a lead's site. The second proposes strategies, writes emails and checks facts.</p>
        ${field('Daily budget for this bot', '$1.00')}
        <div class="notice" style="background:var(--pill-positive-bg);color:var(--pill-positive-ink);border-color:transparent"><span><b style="font-weight:500">Connected.</b> Both models answered, in 1.2 s and 2.1 s. This test cost less than a cent.</span><button class="btn outline sm">Test again</button></div>
        <p class="small muted">The key is stored on this machine, inside this bot only, and is never shown again.</p>
      </div></div>
      <div class="bar-actions"><button class="btn text">Back</button><span class="spacer"></span><button class="btn outline">Skip for now</button><button class="btn primary">Continue</button></div>
    </section>
    <p class="rail-h small muted">Step 5 of ${steps.length}, after connecting a way to send</p>
    <section class="card">
      <div class="card-h"><div><h2>Read the proposed strategy</h2><p class="muted">${esc(BOT_NAME)} is set up and proposing its first strategy from your brief.</p></div></div>
      <div class="card-b"><div class="stack" style="gap:12px;max-width:620px">
        <p>The planning model reads your brief and profile and proposes who to reach, where to find them, which evidence to look for, and the sequence to send. Nothing hunts, drafts or sends until you approve that strategy.</p>
        <p>On the Strategy screen you can approve the proposal as it stands, edit any field, or write the strategy yourself in plain words.</p>
        <p class="small muted">Skipped a connection? Without a model yet, the Strategy screen asks you to connect one first so it can write a proposal. Without a mailbox yet, you can still review and approve the strategy before connecting a way to send.</p>
      </div></div>
      <div class="bar-actions"><a class="btn text" href="fleet.html">Go to the Fleet</a><span class="spacer"></span><a class="btn secondary" href="strategy.html">Open its strategy</a></div>
    </section>
  </div>
</div>`;
}

// The sending pool (architecture-fleet §13). Ramp idx 0 is ramp day 1; TODAY_IDX 13 is ramp day 14.
const rampCap = (capPerDay, d) => (d >= 21 ? capPerDay : Math.round(5 + ((capPerDay - 5) * d) / 21));
assert.equal(rampCap(20, TODAY_IDX), capToday);
const SERVER = { host: 'mail.northlane.example', ipv4: '203.0.113.25', day: 9 }; // first own-server send on Tue 24 Nov
const serverCap = (d) => (d >= 42 ? 300 : Math.round(20 + (280 * d) / 42));
// Health (architecture-fleet §13.3): at least 5 bounces over 5% of sends, or at least 5 stops over 3% of people contacted.
const unhealthy = (m) => (m.bounces >= 5 && m.bounces / m.sends7 > 0.05) || (m.stops >= 5 && m.stops / m.contacted7 > 0.03);
const MAILBOXES = [
  { address: OWNER.alias, way: 0, status: 'ok', ready: true, rampIdx: TODAY_IDX, sent: sentToday, sends7: 52, contacted7: 44, bounces: 0, stops: 1 },
  { address: 'sam@northlane-office.example', way: 1, status: 'ok', ready: true, rampIdx: 30, sent: 18, sends7: 104, contacted7: 88, bounces: 1, stops: 0 },
  { address: 'sam@northlane-mail.example', way: 2, status: 'ok', ready: true, rampIdx: SERVER.day, sent: 11, sends7: 81, contacted7: 70, bounces: 1, stops: 1 },
  { address: 'studio@northlane-mail.example', way: 2, status: 'ok', ready: true, rampIdx: SERVER.day, sent: 10, sends7: 79, contacted7: 69, bounces: 2, stops: 0 },
  { address: 'hi@northlane-mail.example', way: 2, status: 'paused', reason: 'bounces', at: '10:52', ready: true, rampIdx: SERVER.day, sent: 0, sends7: 84, contacted7: 75, bounces: 6, stops: 0 },
  { address: 'team@northlane.example', way: 0, status: 'paused', reason: 'login_rejected', at: '09:02', ready: true, rampIdx: 5, sent: 0, sends7: 38, contacted7: 34, bounces: 0, stops: 0 },
  { address: 'hello@northlane-hello.example', way: 2, status: 'ok', ready: false, rampIdx: null, sent: 0, sends7: 0, contacted7: 0, bounces: 0, stops: 0 },
];
for (const m of MAILBOXES) assert.equal(unhealthy(m), m.reason === 'bounces', m.address);
const capOf = (m) => (m.rampIdx === null ? WAYS[m.way].cap : rampCap(WAYS[m.way].cap, m.rampIdx));
const sendable = MAILBOXES.filter((m) => m.status === 'ok' && m.ready);
const poolCap = sendable.reduce((a, m) => a + capOf(m), 0);
const serverSent = sum(MAILBOXES.filter((m) => m.way === 2), 'sent');
assert.ok(serverSent <= serverCap(SERVER.day));
const PAUSE_WHY = {
  bounces: (m) => `At ${m.at}: ${m.bounces} of its ${m.sends7} sends bounced in 7 days (${pct(m.bounces, m.sends7)})`,
  login_rejected: (m) => `At ${m.at}: Google refused its app password. Replace it, then resume.`,
};
function mailboxRow(m) {
  const health = m.sends7 ? `${m.bounces} ${m.bounces === 1 ? 'bounce' : 'bounces'}, ${m.stops} stop ${m.stops === 1 ? 'request' : 'requests'} in 7 days` : 'Nothing sent yet';
  let state;
  const why = (t) => `<span class="two" style="white-space:normal">${t}</span>`;
  if (m.status === 'paused') state = pill('Paused', 'neg') + why(PAUSE_WHY[m.reason](m));
  else if (!m.ready) state = pill('Not ready', 'warn') + why('Waits for its domain to pass the checks below');
  else state = (m.rampIdx >= 21 ? pill('Healthy', 'pos') : pill('Ramping')) + why(health);
  const ramp = m.rampIdx === null ? 'Ramp starts at first send' : m.rampIdx >= 21 ? 'Warmed up' : `Ramp day ${m.rampIdx + 1} of 21`;
  const today = m.rampIdx === null ? `<span class="muted">0 of ${capOf(m)}</span>` : `${m.sent} of ${capOf(m)}`;
  const act = m.status === 'paused' ? '<button class="btn outline sm">Resume</button>' : '<button class="btn text sm" style="color:var(--muted)">Remove</button>';
  return { cells: [`${m.address}<span class="two">${WAYS[m.way].t}</span>`, state, `${today}<span class="two">${ramp}</span>`, act] };
}
const RECORDS = [
  ['MX', 'Receives mail for the domain'],
  ['SPF', `Allows ${SERVER.ipv4} to send for it`],
  ['DKIM', 'Signing key, under the name "mail"'],
  ['DMARC', 'Tells receivers what to do with mail that fails'],
  ['Reverse name', `${SERVER.ipv4} is named ${SERVER.host}, which points back to it`],
];
const DOMAINS = [
  { domain: 'northlane-mail.example', checked: 'today at 06:00', missing: [], test: { sent: 'Tue 24 Nov 14:02', passed: 'Tue 24 Nov 14:05' } },
  { domain: 'northlane-hello.example', checked: 'today at 11:15', missing: ['DMARC'], test: { sent: 'Today 11:20', passed: null } },
];
for (const d of DOMAINS) assert.equal(MAILBOXES.filter((m) => m.address.endsWith(`@${d.domain}`)).every((m) => m.ready), d.missing.length === 0 && !!d.test.passed, d.domain);
function domainPanel(d) {
  const ready = d.missing.length === 0 && d.test.passed;
  const rec = RECORDS.map(([k, what]) => `<div><span>${what} <span class="small muted">${k}</span></span><span class="end">${d.missing.includes(k) ? pill('Not found', 'neg') : pill('Found', 'pos')}</span></div>`).join('');
  const test = d.test.passed
    ? `<div><span>Test message <span class="small muted">sent ${d.test.sent}, arrived ${d.test.passed}</span></span><span class="end">${pill('Arrived', 'pos')}</span></div>`
    : `<div style="flex-wrap:wrap"><span>Test message <span class="small muted">sent to you@example.com at ${d.test.sent.replace('Today ', '')}. Did it reach the inbox, not spam?</span></span><span class="end" style="display:flex;gap:8px"><button class="btn outline sm">It arrived</button></span></div>`;
  return `<div class="panel" style="gap:12px">
    <div style="display:flex;align-items:center;gap:10px;flex-wrap:wrap"><b style="font-weight:500">${d.domain}</b>${ready ? pill('Ready', 'pos') : pill('Not ready', 'warn')}<span class="small muted" style="margin-left:auto">Checked ${d.checked}</span><button class="btn outline sm">Check again</button></div>
    <div class="rows" style="margin:0 calc(-1 * var(--card-pad));border-top:1px solid var(--rule)">${rec}${test}</div>
    ${d.test.passed ? '' : `<div style="display:flex;gap:8px;align-items:center"><span class="input" style="flex:1">you@example.com</span><button class="btn outline">Send a test</button></div>
    <p class="small muted">One test an hour for each domain, outside the daily caps. It goes only to an address you can read, never to a lead or anyone who asked to stop.</p>`}
  </div>`;
}
const SERVER_HOLDS = [
  ['Within today\'s limit for the server', 'Its mailboxes send as their own caps allow', true],
  ['This bot reached the server\'s limit for today', 'Its server mailboxes wait until tomorrow'],
  ['Your bots together reached the server\'s limit', 'Every bot\'s server mailboxes wait until tomorrow'],
  ['Paused, here or by another bot', 'A refusal or a blocklist named the server. Every bot\'s server mailboxes wait until you resume one'],
];

// Publishing panel on Connections (architecture-fleet §15.3–15.5, CO-098).
const WORKSPACE_ACCOUNTS = [
  { network: 'bluesky', label: 'Bluesky', limit: 300, cap: SOCIAL_CAPS.bluesky, chosen: true, accounts: [{ name: '@northlane.example', needsReconnect: false, disabled: false }] },
  { network: 'mastodon', label: 'Mastodon', limit: 500, cap: SOCIAL_CAPS.mastodon, chosen: true, accounts: [{ name: '@northlane@social.northlane.example', needsReconnect: true, disabled: false }] },
  { network: 'linkedin', label: 'LinkedIn', limit: 3000, cap: SOCIAL_CAPS.linkedin, chosen: false, accounts: [{ name: 'Sam Rivera (@sam.example)', needsReconnect: false, disabled: false }, { name: 'Northlane Studio (@northlane.example)', needsReconnect: false, disabled: false }] },
];
for (const w of WORKSPACE_ACCOUNTS) {
  if (w.chosen) assert.equal(w.accounts.length, 1, w.network);
}
assert.ok(POSTS_PER_WEEK >= 0 && POSTS_PER_WEEK <= 14);

function publishingNetworkRow(w) {
  const count = w.accounts.length;
  const canChoose = count === 1 && !w.accounts[0].disabled;
  let foundLine;
  let pillHtml;
  if (count === 0) {
    pillHtml = pill('No account');
    foundLine = 'Cannot be chosen: no account is connected for this network in this bot\'s workspace. Connect one in the publisher, then press Test.';
  } else if (count > 1) {
    pillHtml = pill(`${count} accounts`, 'warn');
    foundLine = `Found ${w.accounts.map((a) => a.name).join(' and ')}. Cannot be chosen: keep only one ${w.label} account in this bot's workspace so the bot knows which one to post from, then press Test.`;
  } else {
    const acc = w.accounts[0];
    pillHtml = acc.needsReconnect ? pill('Sign in again', 'warn') : pill('1 account', 'pos');
    foundLine = `Account found: ${acc.name} · up to ${w.limit} characters, cap ${w.cap} a day${acc.needsReconnect ? '. Sign in again in the publisher before resuming on Channels.' : ''}`;
  }
  const control = canChoose
    ? `<span class="end" style="display:flex;align-items:center;gap:8px;flex:none"><span class="small muted">${w.chosen ? 'Posting' : 'Off'}</span><span class="toggle ${w.chosen ? 'on' : ''}"></span></span>`
    : `<span class="end" style="display:flex;align-items:center;gap:8px;flex:none;opacity:0.45"><span class="small muted">Unavailable</span><span class="toggle"></span></span>`;
  return `<div style="align-items:flex-start;padding-block:12px"><div style="min-width:0"><div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap"><b style="font-weight:500">${esc(w.label)}</b>${pillHtml}</div><p class="small muted" style="margin-top:4px">${esc(foundLine)}</p></div>${control}</div>`;
}

function connectionsBody() {
  const paused = MAILBOXES.filter((m) => m.status === 'paused').length;
  const notReady = MAILBOXES.filter((m) => !m.ready).length;
  const chosenNets = WORKSPACE_ACCOUNTS.filter((w) => w.chosen).map((w) => w.label).join(' and ');
  const way = 2;
  return `
${titleRow('Connections', `<b>The model, ${MAILBOXES.length} mailboxes and social publishing are connected.</b> This bot can send up to ${poolCap} new emails today and drafts ${POSTS_PER_WEEK} posts a week for ${chosenNets}. ${paused} mailboxes are paused and ${notReady} waits for its domain's checks.`)}
${settingsTabs('Connections')}
<section class="set"><div><h2>The model</h2><p class="desc">Used for sorting, scoring and writing. Change which model does which job under Sending.</p></div>
  <div class="panel"><div class="grid2"><div class="field"><label>Provider</label>${select('OpenRouter')}</div>${secretField('Key', 'Set on 17 Nov')}</div>
    <div style="display:flex;justify-content:space-between;align-items:center;gap:12px"><span class="small muted">Last answered today at 11:41. ${money(spendToday)} spent today of ${money(BUDGET)}.</span><button class="btn outline">Test</button></div></div></section>
<section class="set"><div><h2>Mailboxes</h2><p class="desc">Where this bot sends from and reads replies. New sequences go to the mailbox with the most room today, and a lead's whole conversation stays on the mailbox that started it.</p>
  <p class="desc">A mailbox pauses itself and tells you when, in the last 7 days or since you last resumed it, at least 5 of its sends bounced and they are over 5% of its sends; when at least 5 people asked it to stop and they are over 3% of those it wrote to; or when a receiving server refused its mail as spam. It also pauses when its password is refused.</p>
  <p class="desc">If a refusal or a blocklist names your mail server, every mailbox on the server pauses. <b style="color:var(--text);font-weight:500">A paused mailbox sends nothing, replies included, until you resume it.</b> Replies waiting for it stay in the Inbox. A pause for stop requests also sends this bot's campaigns back to review all.</p></div>
  <div class="panel tight" style="padding:0;gap:0">${table(
    [{ t: 'Mailbox' }, { t: 'State' }, { t: 'Sent today', cls: 'num' }, { t: '', cls: 'num' }],
    MAILBOXES.map(mailboxRow),
    { foot: `<tr><td colspan="4" class="small muted" style="font-weight:400;white-space:normal;padding-top:12px;padding-bottom:12px">Removed on 28 Nov: info@northlane-office.example. The 2 sequences it had started ended; their leads are not written to from another mailbox.</td></tr>` },
  )}</div></section>
<section class="set"><div><h2>Add a mailbox</h2><p class="desc">Pick the way that fits; you can mix them in one bot. The connection is tested before it is saved, and the password is never shown again.</p><p class="desc">A new mailbox starts at 5 new contacts a day and rises to its cap over 21 days. You can set its cap anywhere from 1 to 50.</p></div>
  <div class="panel">${wayCards(way)}
    <div class="grid3">${field('Address', 'hello@northlane-hello.example')}${field('Password', 'Paste the password')}${field('Daily cap', String(WAYS[way].cap))}</div>
    <div style="display:flex;justify-content:space-between;align-items:center;gap:12px"><span class="small muted">Connects to your mail server, ${SERVER.host}. It sends only after its domain passes the checks below.</span><span style="display:flex;gap:8px"><button class="btn outline">Test connection</button><button class="btn secondary">Add mailbox</button></span></div></div></section>
<section class="set"><div><h2>Your mail server</h2><p class="desc">Only for mailboxes on your own server. You set it up from the mail server guide. Nothing in this product ever logs in to it.</p><p class="desc">All its mailboxes share one address, so together they also warm up: 20 new contacts a day at first, rising to 300 over 42 days, across all your bots.</p></div>
  <div class="panel"><div class="grid2">${field('Server name', SERVER.host)}${field('Address (IPv4)', SERVER.ipv4)}</div>
    <div><div style="display:flex;justify-content:space-between;gap:12px"><span>New contacts from the server today</span><span class="num"><b style="font-weight:500">${serverSent} of ${serverCap(SERVER.day)}</b> <span class="muted">day ${SERVER.day + 1} of 42</span></span></div><div class="track" style="margin-top:8px"><i style="width:${(serverSent / serverCap(SERVER.day)) * 100}%"></i></div></div>
    <div style="display:flex;justify-content:space-between;align-items:center;gap:12px"><span>Public blocklists <span class="small muted">looked up today at 06:00</span></span><span class="small" style="text-align:right">Not listed on 3. ${pill('1 did not answer')}</span></div>
    <p class="small muted" style="margin-top:-8px">A list that doesn't answer pauses nothing. A listing pauses every mailbox on the server.</p>
    <div class="rows" style="margin:0 calc(-1 * var(--card-pad)) calc(-1 * var(--card-pad));border-top:1px solid var(--rule)">${SERVER_HOLDS.map(([t, d, now]) => `<div><span>${t}<span class="small muted" style="display:block">${d}</span></span><span class="end">${now ? pill('Now', 'pos') : ''}</span></div>`).join('')}</div>
    ${saveRow}</div></section>
<section class="set"><div><h2>Domain checks</h2><p class="desc">A mailbox on your own server sends nothing until its domain passes. The bot looks up each record the guide asks you to add, then you send yourself a test and say whether it arrived.</p><p class="desc">Fixed a record? Press Check again.</p></div>
  <div class="stack">${DOMAINS.map(domainPanel).join('')}</div></section>
<section class="set"><div><h2>Publishing</h2><p class="desc">Short social posts go out through the publisher (Postiz), from a workspace dedicated to this bot. Create a workspace for this bot in the publisher, connect its social accounts there, and paste that workspace's key here.</p>
  <p class="desc">A network can be chosen only when the test finds one connected account for it in this workspace. Every post goes to all chosen networks, fits the shortest character limit among them, and waits for your approval on Posts.</p></div>
  <div class="stack">
    <div class="panel">
      <div class="grid2">${secretField('Publisher key', 'Set on 3 Dec')}<div class="field"><label>Posts per week</label><span class="input num">${POSTS_PER_WEEK}</span><span class="small muted">0 to 14 posts a week, spread across working days (0 turns weekly drafting off)</span></div></div>
      <div class="notice" style="background:var(--pill-positive-bg);color:var(--pill-positive-ink);border-color:transparent"><span><b style="font-weight:500">Workspace tested today at 11:38.</b> Found 4 connected accounts across 3 networks in this bot's workspace.</span><button class="btn outline sm">Test</button></div>
      <p class="small muted" style="margin-top:-6px">The key is stored inside this bot only and is never shown again. Testing with an empty key box reuses the saved key for this bot's publisher.</p>
      <div>
        <p class="lbl" style="margin-bottom:4px">Accounts found, and which networks this bot posts to</p>
        <p class="small muted" style="margin-bottom:8px">A network with no account connected, or with more than one account in the same workspace, cannot be chosen until this workspace has one active account for it.</p>
        <div class="rows" style="margin:0 calc(-1 * var(--card-pad));border-top:1px solid var(--rule)">
          ${WORKSPACE_ACCOUNTS.map(publishingNetworkRow).join('')}
        </div>
      </div>
      <div style="display:flex;justify-content:space-between;align-items:center;gap:12px;padding-top:8px;border-top:1px solid var(--rule);flex-wrap:wrap"><span class="small muted">Need to connect or remove an account? <a href="fleet-publishing.html" style="text-decoration:underline">Open Publishing on the fleet screen</a>.</span><button class="btn secondary">Save</button></div>
    </div>
    <div class="panel" style="gap:8px">
      <div style="display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap"><span class="lbl">When publishing is not set up on this machine</span>${pill('Other state')}</div>
      <p class="empty">Social publishing is not set up on this machine yet. Turn it on and connect your networks from <a href="fleet-publishing.html" style="text-decoration:underline;color:var(--text)">Publishing on the fleet screen</a>, then paste this bot's workspace key here.</p>
    </div>
  </div></section>`;
}

// ------------------------------------------------------------------ R4: Brief, Strategy and Strategy edit
const BOT_START = {
  title: STARTS[0][0],
  hint: 'Email to businesses with a visible need.',
};
const BOT_BRIEF = [
  'What you do: Rebuild slow or phone-broken websites and online booking pages for independent clinics and local service businesses, usually in two weeks.',
  'Who hires you: Owner-run dental, physiotherapy, veterinary, chiropractic and optometry practices, plus established home-service trades with 3 to 25 staff.',
  'Where they are: Austin and Round Rock in Texas first; Toronto and nearby Ontario towns where a business publishes its contact address.',
  'Work you can show: Rebuilt the booking flow for Bluebird Dental (northlane.example/work/bluebird) and launched Garza Plumbing\'s new site in 9 days (northlane.example/work/garza). Phone layout fixes run $400 to $900; full rebuilds run $1,500 to $4,000.',
  'Never say: Never claim a specific percentage increase in bookings or search rankings, never name a clinic\'s competitors, and never offer ongoing ad management.',
].join('\n\n');

function briefBody() {
  return `
${titleRow('Brief', `<b>What this bot offers, to whom, and what it must never say.</b> The bot plans its strategy from this page and your profile, and drafts may state only facts written here, on your profile, or quoted from a lead's own site.`, '<a class="btn outline" href="strategy.html">Open strategy</a>')}
<div style="margin-top:16px">
  <section class="set"><div><h2>In your own words</h2><p class="desc">Describe the offer, the kind of business that buys it, where to look, the proof you can stand behind, and anything the bot must never promise.</p><p class="desc">Saving changes what this bot reads the next time it proposes a strategy or writes a draft. Running campaigns keep their approved strategy until you approve a new version.</p></div>
    <div class="panel"><div class="field"><label>The brief</label><span class="area" style="min-height:220px">${esc(BOT_BRIEF)}</span></div>
      <div style="display:flex;justify-content:space-between;align-items:center;gap:12px;flex-wrap:wrap"><span class="small muted">Saved for this bot only. Last updated Mon 30 Nov at 08:45.</span><button class="btn primary">Save brief</button></div></div></section>
  <section class="set"><div><h2>Starting point</h2><p class="desc">Set once when this bot was created, to give the first strategy proposal a sensible direction. It cannot be edited here; your brief above always wins when the two differ.</p></div>
    <div class="panel" style="gap:10px">
      <div style="display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap"><span class="lbl">${esc(BOT_START.title)}</span>${pill('Read-only')}</div>
      <p class="muted">${esc(BOT_START.hint)}</p>
      <p class="small muted">When a bot starts from nothing, this line says only that you choose the channel.</p>
    </div></section>
  <section class="set"><div><h2>Who the bot speaks as</h2><p class="desc">Your name, business, postal address, booking link, services, past work and prices live on your profile under Settings. Every outbound email ends with that identity and the opt-out line.</p></div>
    <div class="panel">
      <dl class="kv">
        <dt>Speaks as</dt><dd>${esc(OWNER.name)}, ${esc(OWNER.business)}</dd>
        <dt>Postal address</dt><dd>${esc(OWNER.address)}</dd>
        <dt>Booking link</dt><dd>${esc(OWNER.booking)}</dd>
        <dt>Proof and prices</dt><dd>2 past projects linked; phone layout fixes $400 to $900, full rebuilds $1,500 to $4,000</dd>
      </dl>
      <div style="display:flex;justify-content:flex-end"><a class="btn outline" href="settings-profile.html">Edit your profile</a></div>
    </div></section>
</div>`;
}

// Validation rules (architecture-fleet §14.6): checked on the sample versions so the screens and rules stay in lockstep.
const EMAIL_ALLOWED_COUNTRIES = new Set(
  Object.values(COUNTRIES).flat().filter(([, mode]) => mode !== 'Off').map(([c]) => c),
);
EMAIL_ALLOWED_COUNTRIES.add('US');
EMAIL_ALLOWED_COUNTRIES.add('CA');
const EVIDENCE_LABEL = {
  site_check: 'Website check (layout, speed and HTTPS on map-data leads)',
  quotes: 'Quotes from the lead\'s own site (word for word)',
};
function validateStrategySection(sec, { webSearch = true } = {}) {
  const errs = {};
  if (sec.channel !== 'email') errs.channel = 'Email is the only channel supported here.';
  if (!sec.who.trim()) errs.who = 'Describe who this bot should reach.';
  const hasPlaces = sec.where.places.length > 0 && sec.where.categories.length > 0;
  if (!hasPlaces && sec.where.phrases.length === 0 && sec.where.pages.length === 0) {
    errs.where = 'Give at least one way to find leads: places with map categories, search phrases, or pages to read.';
  }
  const offPlace = sec.where.places.find((p) => {
    const country = p.split(',').at(-1).trim();
    return !EMAIL_ALLOWED_COUNTRIES.has(country);
  });
  if (offPlace) {
    const country = offPlace.split(',').at(-1).trim();
    errs.places = `${country} has cold email switched off under Countries. Keep places in countries where email is on, or check its rule in Settings first.`;
  }
  if (sec.where.categories.some((c) => !/^[a-z0-9_]+=[a-z0-9_]+$/.test(c))) {
    errs.categories = 'Write each map category with an equals sign, such as healthcare=dentist or shop=bakery.';
  }
  if (!webSearch && sec.where.phrases.length > 0) {
    errs.phrases = 'Web search is not available on this bot, so search phrases cannot be used.';
  } else if (sec.where.phrases.length > 10) {
    errs.phrases = 'Use at most 10 search phrases.';
  }
  if (sec.where.pages.length > 20 || sec.where.pages.some((u) => !/^https?:\/\/[^/\s]+\.[^/\s]+/.test(u))) {
    errs.pages = 'Every page address must start with https:// or http://, with at most 20 pages.';
  }
  if (!['site_check', 'quotes'].includes(sec.evidence)) {
    errs.evidence = 'Choose either quotes from the lead\'s own site or a website check.';
  } else if (sec.evidence === 'site_check' && sec.where.places.length === 0) {
    errs.evidence = 'A website check can be used only when places are set.';
  }
  if (!sec.fit.trim()) errs.fit = 'Say what makes a lead a fit on their own site.';
  if (sec.angles.length < 1 || sec.angles.length > 2 || sec.angles.some((a) => !a.trim())) {
    errs.angles = 'Give one or two opening angles.';
  }
  if (sec.steps.length < 1 || sec.steps.length > 3 || sec.steps.some((s) => !s.brief.trim())) {
    errs.steps = 'Give between 1 and 3 email steps, each with what it says.';
  }
  if (!Number.isInteger(sec.dailyVolume) || sec.dailyVolume < 1 || sec.dailyVolume > 50) {
    errs.dailyVolume = 'Enter a daily volume from 1 to 50. Your mailbox and server caps still limit what goes out each day.';
  }
  if (!sec.stopWhen.trim()) errs.stopWhen = 'Say when to stop writing to a lead.';
  if (!sec.success.trim()) errs.success = 'Say how success is judged.';
  return errs;
}

const STRATEGY_APPROVED = {
  version: 2,
  status: 'approved',
  origin: 'dictated',
  createdAt: 'Mon 30 Nov 08:52',
  decidedAt: 'Mon 30 Nov 09:00',
  dictatedText: 'Reach independent dental, physio and vet clinics in Austin and Round Rock. Check their site on a phone first; if the booking page overflows on mobile or loads over plain HTTP, send a 3-step sequence over 10 days offering a two-week fix, up to 15 new clinics a day. Stop on any reply or stop request.',
  missing: [],
  section: {
    channel: 'email',
    who: 'Independent dental, physiotherapy and veterinary clinics in Greater Austin that publish a website',
    where: {
      places: ['Austin, Texas, US', 'Round Rock, Texas, US'],
      categories: ['healthcare=dentist', 'healthcare=physiotherapist', 'amenity=veterinary'],
      phrases: [],
      pages: [],
    },
    evidence: 'site_check',
    fit: 'The clinic takes patient appointments and its site overflows on a phone screen, takes over 4 seconds to load, or lacks HTTPS.',
    angles: [
      'Lead with what happens on their booking page on a phone, and offer a short screen recording.',
      'Lead with how long the home page takes to load on mobile.',
    ],
    steps: [
      { day: 0, brief: 'One concrete website fault found on their site, why mobile visitors drop off, and an offer to send a two-minute screen recording. Under 90 words.' },
      { day: 4, brief: 'One second finding from the site check, or the Bluebird Dental booking rebuild, offering just the smaller fix.' },
      { day: 10, brief: 'Short closing note leaving a reply open; no further follow-up.' },
    ],
    dailyVolume: 15,
    stopWhen: 'Any reply, a stop request, a bounce, or no website fault found',
    success: 'Booked calls and positive replies per 100 clinics contacted',
  },
};

const STRATEGY_PROPOSED = {
  version: 5,
  status: 'proposed',
  origin: 'bot',
  createdAt: 'Today 11:20',
  decidedAt: '',
  missing: [
    'Whether you want Canadian clinics included now (Canada is set to published addresses only, so Ontario towns in your brief were left out until you confirm).',
    'Your typical turnaround time for fixing only a booking form, if shorter than a full two-week rebuild.',
  ],
  section: {
    channel: 'email',
    who: 'Owner-run dental, physiotherapy, chiropractic and optometry practices with 3 to 25 staff in Austin and Round Rock',
    where: {
      places: ['Austin, Texas, US', 'Round Rock, Texas, US'],
      categories: ['healthcare=dentist', 'healthcare=physiotherapist', 'healthcare=chiropractor', 'healthcare=optometrist'],
      phrases: ['"book an appointment" dentist austin tx', 'independent physical therapy clinic round rock tx', 'family optometry practice south austin'],
      pages: ['https://centraltexashealth.example/practices', 'https://austinclinics.example/directory'],
    },
    evidence: 'quotes',
    fit: 'Exact lines on the practice\'s own pages showing they treat local patients directly and mention phone-only booking, manual appointment requests, or an outdated form.',
    angles: [
      'Open with the exact booking wording quoted from their contact page, paired with the Bluebird Dental rebuild.',
      'Open with commuter or family appointment hours quoted from their site and a $400 to $900 phone-layout fix.',
    ],
    steps: [
      { day: 0, brief: 'Quote one line from their own site showing who they serve and the booking friction, mention Bluebird Dental, and offer a two-minute walkthrough. Under 90 words.' },
      { day: 4, brief: 'Offer the standalone phone-layout fix ($400 to $900 on your profile) if a full rebuild is more than they need right now.' },
      { day: 10, brief: 'Polite closing note; no further email unless they reply.' },
    ],
    dailyVolume: 25,
    stopWhen: 'Any reply, a stop request, a bounce, or when their site names a hospital network or retained agency',
    success: 'Positive replies and booked calls per 100 practices contacted',
  },
};

assert.deepEqual(validateStrategySection(STRATEGY_APPROVED.section), {});
assert.deepEqual(validateStrategySection(STRATEGY_PROPOSED.section), {});

const STRATEGY_STATUS_PILL = {
  writing: ['Being written', 'data'],
  proposed: ['Proposed', 'warn'],
  approved: ['Approved', 'pos'],
  superseded: ['Superseded', ''],
  discarded: ['Discarded', ''],
  failed: ['Failed', 'neg'],
};
const STRATEGY_ORIGIN_LABEL = {
  bot: 'Proposed by the bot',
  owner: 'Edited by you',
  dictated: 'From your own words',
};
const STRATEGY_VERSIONS = [
  { version: 5, status: 'proposed', origin: 'bot', when: 'Today 11:20', note: '2 missing facts listed; waiting for your decision', act: '<a class="btn outline sm" href="strategy-edit.html">Edit</a>' },
  { version: 4, status: 'discarded', origin: 'owner', basedOn: 2, when: 'Wed 2 Dec', note: 'Edited from version 2, then discarded without approving', act: '<a class="btn text sm" href="strategy-edit.html">View</a>' },
  { version: 3, status: 'failed', origin: 'bot', when: 'Tue 1 Dec', failReason: 'No model was chosen for planning. Pick a writing model under Settings, Connections, then ask for a proposal again.', act: '<span class="muted">–</span>' },
  { version: 2, status: 'approved', origin: 'dictated', when: 'Mon 30 Nov', note: 'Running now on Austin clinics', dictatedText: STRATEGY_APPROVED.dictatedText, act: '<a class="btn text sm" href="strategy-edit.html">View</a>' },
  { version: 1, status: 'superseded', origin: 'bot', when: 'Mon 30 Nov', note: 'Replaced when version 2 was approved', act: '<a class="btn text sm" href="strategy-edit.html">View</a>' },
];
assert.equal(STRATEGY_VERSIONS.filter((v) => v.status === 'approved').length, 1);
assert.deepEqual(
  new Set([...STRATEGY_VERSIONS.map((v) => v.status), 'writing']),
  new Set(Object.keys(STRATEGY_STATUS_PILL)),
);
assert.deepEqual(new Set(STRATEGY_VERSIONS.map((v) => v.origin)), new Set(Object.keys(STRATEGY_ORIGIN_LABEL)));

function renderWhere(w) {
  const places = w.places.length ? `<span class="chips">${w.places.map((p) => `<span class="chip">${esc(p)}</span>`).join('')}</span>` : '<span class="muted">None</span>';
  const cats = w.categories.length ? `<span class="chips">${w.categories.map((c) => `<span class="chip mono">${esc(c)}</span>`).join('')}</span>` : '<span class="muted">None</span>';
  const phrases = w.phrases.length
    ? `<ul style="padding-left:18px;display:flex;flex-direction:column;gap:4px">${w.phrases.map((p) => `<li>${esc(p)}</li>`).join('')}</ul>`
    : '<span class="muted">None (map data only)</span>';
  const pages = w.pages.length
    ? `<ul style="padding-left:18px;display:flex;flex-direction:column;gap:4px">${w.pages.map((u) => `<li class="mono">${esc(u)}</li>`).join('')}</ul>`
    : '<span class="muted">None</span>';
  return `<dl class="kv">
    <dt>Places</dt><dd>${places}</dd>
    <dt>Map categories</dt><dd>${cats}</dd>
    <dt>Search phrases</dt><dd>${phrases}</dd>
    <dt>Pages to read</dt><dd>${pages}</dd>
  </dl>`;
}

function renderSteps(steps) {
  return `<div class="stack" style="gap:10px">
    <div>${strip(steps.map((s) => ({ day: s.day, kind: 'planned' })), 220)}</div>
    ${steps.map((s) => `<div><span class="lbl">Day ${s.day}</span> <span class="muted">${esc(s.brief)}</span></div>`).join('')}
  </div>`;
}

function strategyBand(label, leftHtml, rightHtml) {
  return `<div style="padding:16px var(--card-pad);border-top:1px solid var(--rule)">
    <p class="small muted" style="margin-bottom:8px">${esc(label)}</p>
    <div class="grid2" style="align-items:start"><div style="min-width:0">${leftHtml}</div><div style="min-width:0">${rightHtml}</div></div>
  </div>`;
}

function strategyBody() {
  const p = STRATEGY_PROPOSED;
  const a = STRATEGY_APPROVED;
  const statusPill = (st) => pill(STRATEGY_STATUS_PILL[st][0], STRATEGY_STATUS_PILL[st][1]);
  const missingBox = `<div class="notice" style="align-items:flex-start;flex-direction:column;gap:8px">
    <div style="display:flex;align-items:center;justify-content:space-between;width:100%;gap:12px;flex-wrap:wrap">
      <b style="font-weight:500">What the bot didn't have for version ${p.version}</b>
      <span class="small">It used only your brief, your profile and countries with email on, and left these out rather than guessing</span>
    </div>
    <ul style="padding-left:18px;display:flex;flex-direction:column;gap:4px">${p.missing.map((m) => `<li>${esc(m)}</li>`).join('')}</ul>
    <p class="small">Add them on <a href="brief.html" style="text-decoration:underline">Brief</a> or <a href="settings-profile.html" style="text-decoration:underline">Your profile</a> and propose again, or <a href="strategy-edit.html" style="text-decoration:underline">edit version ${p.version}</a> directly.</p>
  </div>`;

  const comparison = `<section class="card">
    <div class="card-h" style="padding-bottom:14px">
      <div><h2>Email strategy, section by section</h2><p class="muted">Nothing runs from a version until you approve it, and the bot never changes its own strategy.</p></div>
      <span class="small muted">Channel: Email</span>
    </div>
    <div style="padding:14px var(--card-pad);border-top:1px solid var(--border);background:var(--raised)">
      <div class="grid2" style="align-items:start">
        <div style="display:flex;flex-direction:column;gap:6px">
          <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap"><b style="font-weight:500">Version ${p.version}</b>${statusPill(p.status)}<span class="small muted">${STRATEGY_ORIGIN_LABEL[p.origin]}, ${p.createdAt.toLowerCase()}</span></div>
          <p class="small muted">Waiting for your decision. Does not hunt or draft until approved.</p>
        </div>
        <div style="display:flex;flex-direction:column;gap:6px">
          <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap"><b style="font-weight:500">Version ${a.version}</b>${statusPill(a.status)}<span class="small muted">${STRATEGY_ORIGIN_LABEL[a.origin]}, ${a.decidedAt}</span></div>
          <p class="small muted">In use now on Austin clinics. Filed from what you wrote: "${esc(a.dictatedText)}"</p>
        </div>
      </div>
    </div>
    ${strategyBand('Who to reach', `<p>${esc(p.section.who)}</p>`, `<p>${esc(a.section.who)}</p>`)}
    ${strategyBand('Where to find them', renderWhere(p.section.where), renderWhere(a.section.where))}
    ${strategyBand(
      'What makes a fit, and which kind of evidence',
      `<p style="margin-bottom:6px">${pill('Quotes from their own site', 'data')}</p><p class="muted">${esc(p.section.fit)}</p>`,
      `<p style="margin-bottom:6px">${pill('Website check')}</p><p class="muted">${esc(a.section.fit)}</p>`,
    )}
    ${strategyBand(
      'The angles',
      `<ol style="padding-left:18px;display:flex;flex-direction:column;gap:6px">${p.section.angles.map((x) => `<li>${esc(x)}</li>`).join('')}</ol>`,
      `<ol style="padding-left:18px;display:flex;flex-direction:column;gap:6px">${a.section.angles.map((x) => `<li>${esc(x)}</li>`).join('')}</ol>`,
    )}
    ${strategyBand('The steps and days', renderSteps(p.section.steps), renderSteps(a.section.steps))}
    ${strategyBand(
      'Daily volume',
      `<p><span class="num" style="font-weight:500">${p.section.dailyVolume}</span> new contacts a day <span class="muted">(within this bot's mailbox and server caps)</span></p>`,
      `<p><span class="num" style="font-weight:500">${a.section.dailyVolume}</span> new contacts a day <span class="muted">(within this bot's mailbox and server caps)</span></p>`,
    )}
    ${strategyBand('When to stop', `<p>${esc(p.section.stopWhen)}</p>`, `<p>${esc(a.section.stopWhen)}</p>`)}
    ${strategyBand('How success is judged', `<p>${esc(p.section.success)}</p>`, `<p>${esc(a.section.success)}</p>`)}
    <div class="bar-actions">
      <span class="small muted">Approving version ${p.version} supersedes version ${a.version} for new leads. Sequences already approved finish as they were approved, and changed angles or steps return the campaign to review all.</span>
      <span class="spacer"></span>
      <button class="btn text danger">Discard</button>
      <a class="btn outline" href="strategy-edit.html">Edit</a>
      <button class="btn primary">Approve version ${p.version}</button>
    </div>
  </section>`;

  const createSection = `<section class="set" style="padding-bottom:8px">
    <div><h2>Make a new version</h2><p class="desc">Three ways, freely mixed: let the bot propose from your brief and profile, edit any version field by field, or write the plan in your own words for the bot to file into sections.</p><p class="desc">Every route produces a proposed version that waits for your approval before anything runs.</p></div>
    <div class="stack">
      <div class="panel" style="flex-direction:row;align-items:center;justify-content:space-between;flex-wrap:wrap">
        <div><b style="font-weight:500">Ask the bot for a proposal</b><p class="small muted" style="margin-top:2px">Reads only your brief, your profile, the goal, the starting-point hint, and the countries where email is on.</p></div>
        <button class="btn secondary">Propose a strategy</button>
      </div>
      <div class="panel">
        <div class="field">
          <label>Write or paste a strategy in plain words</label>
          <span class="area" style="min-height:96px;color:var(--muted)">Describe who to reach, where to look, what to check on their site, how many emails to send and when to stop. The bot files only what you wrote into the sections above for you to check and approve.</span>
        </div>
        <div style="display:flex;justify-content:space-between;align-items:center;gap:12px;flex-wrap:wrap"><span class="small muted">Nothing is added beyond what you state here.</span><button class="btn outline">File into sections</button></div>
      </div>
    </div>
  </section>`;

  const historyRows = STRATEGY_VERSIONS.map((v) => {
    const origin = `${STRATEGY_ORIGIN_LABEL[v.origin]}${v.basedOn ? `, from version ${v.basedOn}` : ''}`;
    let detail = v.failReason
      ? `<span style="color:var(--negative)">${esc(v.failReason)}</span>`
      : `<span class="muted">${esc(v.note)}</span>`;
    if (v.dictatedText) {
      detail += `<span class="two" style="white-space:normal">Your words: "${esc(v.dictatedText)}"</span>`;
    }
    const mobileNote = v.failReason || v.note;
    return {
      cells: [
        `Version ${v.version}<span class="two">${esc(v.when)}</span><span class="m-sub">${esc(mobileNote)}</span>`,
        statusPill(v.status),
        `<span class="muted">${esc(origin)}</span>`,
        `<div style="white-space:normal;padding-block:8px">${detail}</div>`,
        v.act,
      ],
    };
  });

  const otherStates = `<div class="stack" style="margin-top:12px">
    <div class="rail-h"><h2 style="font-size:16px">Other states on this screen</h2><p class="small muted">How this page looks before a brief or strategy exists, while a version is being written, when planning fails, and when web search is not set up.</p></div>
    <div class="grid2">
      ${card('No brief yet', `<p class="empty">This bot has no brief yet, so it cannot propose a strategy or file one from your words. Write what you offer and who it is for first.</p><div style="display:flex;justify-content:flex-end;margin-top:12px"><a class="btn outline sm" href="brief.html">Write the brief</a></div>`)}
      ${card('No strategy yet', `<p class="empty">No strategy yet. Nothing hunts, scores or drafts until you approve a version. Ask the bot to propose one from your brief, or write one in plain words above.</p><div style="display:flex;justify-content:flex-end;gap:8px;margin-top:12px"><button class="btn outline sm">Propose a strategy</button></div>`)}
    </div>
    <div class="grid2">
      ${card('Being written', `<div style="display:flex;align-items:center;gap:8px;margin-bottom:8px"><b style="font-weight:500">Version 6</b>${statusPill('writing')}<span class="small muted">Started 18 seconds ago</span></div><p class="muted">The planning model is writing sections from your brief and profile (or filing your words into sections). Version ${a.version} keeps running unchanged while you wait.</p>`)}
      ${card('Failed to write', `<div style="display:flex;align-items:center;gap:8px;margin-bottom:8px"><b style="font-weight:500">Version 3</b>${statusPill('failed')}<span class="small muted">Tue 1 Dec 09:15</span></div><p style="color:var(--negative)">No model was chosen for planning. Pick a writing model under Settings, Connections, then ask for a proposal again.</p><div style="display:flex;justify-content:flex-end;gap:8px;margin-top:12px"><a class="btn outline sm" href="connections.html">Open Connections</a><button class="btn outline sm">Propose again</button></div>`)}
    </div>
    ${card('Bot without web search', `<div class="notice" style="background:var(--raised);color:var(--text);border-color:var(--border)"><span><b style="font-weight:500">Web search is not set up on this bot.</b> Strategies here find leads through open map data (places and map categories) and specific listing pages you name, and do not offer search phrases.</span></div>`)}
  </div>`;

  return `
${titleRow('Strategy', `<b>Version ${p.version} is proposed and waiting for your decision,</b> beside version ${a.version} which is running now. Nothing runs until you approve it.`, '<a class="btn outline" href="brief.html">Read the brief</a>')}
<div style="margin-top:20px" class="stack">
  ${missingBox}
  ${comparison}
  ${createSection}
  ${card('Version history', table([{ t: 'Version' }, { t: 'Status' }, { t: 'How it was made', cls: 'opt' }, { t: 'Notes', cls: 'opt' }, { t: '', cls: 'num' }], historyRows), { flush: true, right: '<span class="small muted">Newest first, superseded and discarded versions kept</span>' })}
  ${otherStates}
</div>`;
}

// Invalid edit sample for strategy-edit.html: exercises field-level validation beside each problem field.
const STRATEGY_EDIT_INVALID = {
  ...STRATEGY_PROPOSED.section,
  where: {
    places: ['Austin, Texas, US', 'London, United Kingdom'],
    categories: ['healthcare=dentist', 'dentists'],
    phrases: STRATEGY_PROPOSED.section.where.phrases,
    pages: ['https://centraltexashealth.example/practices', 'austinclinics.example/directory'],
  },
  dailyVolume: 75,
};
const EDIT_PROBLEMS = validateStrategySection(STRATEGY_EDIT_INVALID);
assert.deepEqual(Object.keys(EDIT_PROBLEMS).sort(), ['categories', 'dailyVolume', 'pages', 'places']);

const editField = (label, value, { area = false, mono = false, hint = '', err = '' } = {}) => `
  <div class="field" style="min-width:0">
    <label>${esc(label)}</label>
    <span class="${area ? 'area' : 'input'} ${mono ? 'mono' : ''}" style="overflow-wrap:anywhere;${err ? 'border-color:var(--negative)' : ''}">${esc(value)}</span>
    ${err ? `<p class="small" role="alert" style="color:var(--negative)">${esc(err)}</p>` : hint ? `<p class="small muted">${esc(hint)}</p>` : ''}
  </div>`;

function strategyEditBody() {
  const s = STRATEGY_EDIT_INVALID;
  const errCount = Object.keys(EDIT_PROBLEMS).length;
  const evidenceCards = [
    ['quotes', 'Quotes from the lead\'s own site', 'Reads up to 3 pages on their site and keeps exact quotes bearing on what they do, who they serve, and a visible need.'],
    ['site_check', 'Website check', 'Checks mobile layout, load speed, freshness and HTTPS. Available only when map places are set.'],
  ];
  return `
<p class="small muted" style="margin-bottom:8px"><a href="strategy.html">Strategy</a> / Edit version ${STRATEGY_PROPOSED.version}</p>
${titleRow(`Edit version ${STRATEGY_PROPOSED.version}`, `<b>Saving creates a new proposed version</b> and leaves version ${STRATEGY_APPROVED.version} running until you approve the new one.`, `<a class="btn secondary" href="strategy.html">Cancel</a><button class="btn primary">Save as proposed version</button>`)}
<div class="notice" role="alert" style="margin-top:20px;background:var(--pill-negative-bg);color:var(--pill-negative-ink);border-color:transparent">
  <span><b style="font-weight:500">${errCount} fields need fixing before this version can be saved.</b> Nothing was created yet; each problem is shown beside its field below.</span>
</div>
<div style="margin-top:8px">
  <section class="set"><div><h2>Who to reach</h2><p class="desc">One section for Email. Describe the businesses this bot should contact in plain words.</p></div>
    <div class="panel">
      <div class="grid2"><div class="field"><label>Channel</label><span class="input muted" style="background:var(--raised)">Email</span></div><div class="field"><label>Based on</label><span class="input muted" style="background:var(--raised)">Version ${STRATEGY_PROPOSED.version} (proposed today at 11:20)</span></div></div>
      ${editField('Who to reach', s.who, { area: true })}
    </div></section>
  <section class="set"><div><h2>Where to find them</h2><p class="desc">Give at least one source: open map places with categories, web search phrases, or specific listing pages to read. Places must be in countries where cold email is switched on.</p></div>
    <div class="panel">
      ${editField('Places (one town or city per line, with country)', s.where.places.join('\n'), { area: true, err: EDIT_PROBLEMS.places })}
      ${editField('Map categories (one per line, such as healthcare=dentist)', s.where.categories.join('\n'), { area: true, mono: true, err: EDIT_PROBLEMS.categories })}
      ${editField('Search phrases (up to 10, one per line)', s.where.phrases.join('\n'), { area: true, hint: '3 of 10 phrases used. Only offered when web search is set up.' })}
      ${editField('Pages to read (up to 20 listing URLs, one per line)', s.where.pages.join('\n'), { area: true, mono: true, err: EDIT_PROBLEMS.pages })}
    </div></section>
  <section class="set"><div><h2>Fit and evidence</h2><p class="desc">Choose what the bot gathers from each lead's site and how scoring should judge whether they fit your brief.</p></div>
    <div class="panel">
      <div class="field"><label>Kind of evidence</label>
        <div class="grid2">${evidenceCards.map(([k, t, d]) => `<div class="input" style="display:flex;flex-direction:column;gap:4px;${s.evidence === k ? 'border-color:var(--text)' : ''}"><b style="font-weight:500">${esc(t)}</b><span class="small muted">${esc(d)}</span></div>`).join('')}</div>
      </div>
      ${editField('What makes a lead a fit on their own site', s.fit, { area: true, hint: Object.values(EVIDENCE_LABEL).join(' · ') && 'Scoring and evidence gathering look for this on the lead\'s own pages.' })}
    </div></section>
  <section class="set"><div><h2>The angles</h2><p class="desc">One or two opening angles. Each angle becomes a campaign variant; changing an angle returns a trusted campaign to review all.</p></div>
    <div class="panel">
      ${editField('Angle 1', s.angles[0], { area: true })}
      ${editField('Angle 2 (optional)', s.angles[1], { area: true, hint: 'At most 2 angles.' })}
    </div></section>
  <section class="set"><div><h2>The steps and days</h2><p class="desc">Between 1 and 3 emails. Day 0 is the first email; any reply or stop request cancels the remaining steps.</p><p style="margin-top:16px">${strip(s.steps.map((st) => ({ day: st.day, kind: 'planned' })), 220)}</p></div>
    <div class="panel">
      ${s.steps.map((st, idx) => `<div style="display:grid;grid-template-columns:96px minmax(0,1fr);gap:16px;align-items:start">${editField(`Step ${idx + 1} day`, String(st.day))}${editField(`What step ${idx + 1} says`, st.brief, { area: true })}</div>`).join('')}
      <p class="small muted">1 to 3 steps. Changing a step returns a trusted campaign to review all.</p>
    </div></section>
  <section class="set"><div><h2>Volume, stopping and success</h2><p class="desc">Daily volume sets the campaign's target from 1 to 50 new contacts a day. Your mailbox warm-up and server caps still apply on every send.</p></div>
    <div class="panel">
      <div style="max-width:340px">${editField('Daily volume (1 to 50)', String(s.dailyVolume), { err: EDIT_PROBLEMS.dailyVolume })}</div>
      <div class="grid2">
        ${editField('When to stop', s.stopWhen, { area: true })}
        ${editField('How success is judged', s.success, { area: true })}
      </div>
      <div style="display:flex;justify-content:space-between;align-items:center;gap:12px;padding-top:8px;border-top:1px solid var(--rule);flex-wrap:wrap">
        <span class="small muted">Valid edits save as version 6 (Proposed, edited by you) and return to Strategy for approval.</span>
        <div style="display:flex;gap:8px"><a class="btn outline" href="strategy.html">Cancel</a><button class="btn secondary">Save as proposed version</button></div>
      </div>
    </div></section>
</div>`;
}

// ------------------------------------------------------------------ R5: Posts and Fleet Publishing
const POST_LIMITS = { bluesky: 300, mastodon: 500, linkedin: 3000 };
const NETWORK_LABEL = { bluesky: 'Bluesky', mastodon: 'Mastodon', linkedin: 'LinkedIn' };
const ALLOWED_POST_LINKS = new Set([OWNER.booking, 'northlane.example/work/bluebird', 'northlane.example/work/garza']);

function validatePost(body, networks) {
  const problems = [];
  for (const net of networks) {
    const lim = POST_LIMITS[net];
    if (body.length > lim) {
      problems.push(`${body.length} characters: ${body.length - lim} over ${NETWORK_LABEL[net]}'s ${lim}-character limit.`);
    }
  }
  const mention = body.match(/(?:^|\s)(@[A-Za-z0-9_.-]+(?:@[A-Za-z0-9.-]+)?)/);
  if (mention) {
    problems.push(`Mentions ${mention[1].trim()}; posts never mention or tag anyone.`);
  }
  if (/\[[^\]]+\]|\{\{[^}]+\}\}/.test(body)) {
    problems.push('Contains a placeholder that was not filled in.');
  }
  if (/<[a-z][^>]*>/i.test(body)) {
    problems.push('Contains markup; posts are plain text only.');
  }
  const urls = body.match(/(?:https?:\/\/)?[a-z0-9.-]+\.example(?:\/[^\s.,;)]*)?/gi) ?? [];
  for (const raw of urls) {
    const clean = raw.replace(/^https?:\/\//i, '');
    if (!ALLOWED_POST_LINKS.has(clean)) {
      problems.push(`Links to ${clean}, which is not your booking link or a project on your profile.`);
    }
  }
  return problems;
}

const POST_STATUS_PILL = {
  draft: ['Waiting for you', 'warn'],
  approved: ['Approved', 'pos'],
  rejected: ['Rejected', 'neg'],
  cancelled: ['Cancelled', ''],
};
const TARGET_STATUS_PILL = {
  waiting: ['Waiting', ''],
  handed_over: ['Handed over', 'data'],
  published: ['Published', 'pos'],
  failed: ['Failed', 'neg'],
  cancelled: ['Cancelled', ''],
};

const WEEK_WAITING = [
  {
    id: 101,
    when: 'Mon 7 Dec, 13:00',
    status: 'draft',
    networks: ['bluesky', 'mastodon'],
    targets: [{ network: 'bluesky', status: 'waiting' }, { network: 'mastodon', status: 'waiting' }],
    body: 'Most clinic websites lose phone visitors on the booking page: the form is wider than the screen, or the confirm button sits below a fixed banner. When we rebuilt the booking flow for Bluebird Dental (northlane.example/work/bluebird), everything fit one thumb-friendly screen.',
    originalBody: '',
    missing: [],
  },
  {
    id: 102,
    when: 'Tue 8 Dec, 13:00',
    status: 'draft',
    networks: ['bluesky', 'mastodon'],
    targets: [{ network: 'bluesky', status: 'waiting' }, { network: 'mastodon', status: 'waiting' }],
    body: 'Before paying for a full website rebuild, test two things on your own phone over cellular data: how long the home page takes to show up, and whether Chrome warns that the page is Not secure. Either fix on its own runs $400 to $900.',
    originalBody: 'Before paying for a full website rebuild, test how long your home page takes to load on a phone and whether Chrome marks it Not secure.',
    missing: [],
  },
  {
    id: 103,
    when: 'Wed 9 Dec, 13:00',
    status: 'draft',
    networks: ['bluesky', 'mastodon'],
    targets: [{ network: 'bluesky', status: 'waiting' }, { network: 'mastodon', status: 'waiting' }],
    body: 'A local service site only needs to answer three questions fast on a phone: what you fix, which towns you cover, and how to book or call right now. Garza Plumbing\'s new site went live in 9 days: northlane.example/work/garza',
    originalBody: '',
    missing: [],
  },
  {
    id: 104,
    when: 'Thu 10 Dec, 13:00',
    status: 'draft',
    networks: ['bluesky', 'mastodon'],
    targets: [{ network: 'bluesky', status: 'waiting' }, { network: 'mastodon', status: 'waiting' }],
    body: 'If patients tell your front desk they gave up trying to book from their phone, open your appointment page on a narrow screen and try picking a morning slot yourself, the way @exampleclinic did before switching to a plain single-column form that loads fast over mobile data without pinching, zooming or scrolling sideways to confirm.',
    originalBody: '',
    missing: [],
    editing: true,
  },
  {
    id: 105,
    when: 'Fri 11 Dec, 13:00',
    status: 'draft',
    networks: ['bluesky', 'mastodon'],
    targets: [{ network: 'bluesky', status: 'waiting' }, { network: 'mastodon', status: 'waiting' }],
    body: 'Two website rebuild slots open for January ($1,500 to $4,000, usually two weeks from kickoff to launch). If your booking page still asks phone visitors to call the front desk instead, pick a time at northlane.example/call',
    originalBody: '',
    missing: ['Mobile load time before and after the Bluebird Dental rebuild: the writer wanted to cite it and left it out because it is not on your profile or brief.'],
  },
];

const UPCOMING_POSTS = [
  {
    id: 95,
    when: 'Today, Thu 3 Dec, 13:00',
    status: 'approved',
    networks: ['bluesky', 'mastodon'],
    targets: [
      { network: 'bluesky', status: 'waiting', note: 'Due at 13:00' },
      { network: 'mastodon', status: 'waiting', note: 'Held until Mastodon is resumed on Channels' },
    ],
    body: 'If your contact form still sends plain unencrypted HTTP, modern browsers warn visitors before they type their phone number. Turning HTTPS on cleanly is usually an afternoon\'s work, not a full site rebuild.',
  },
  {
    id: 96,
    when: 'Fri 4 Dec, 13:00',
    status: 'approved',
    networks: ['bluesky', 'mastodon'],
    targets: [
      { network: 'bluesky', status: 'waiting', note: 'Due Fri 13:00' },
      { network: 'mastodon', status: 'waiting', note: 'Held until Mastodon is resumed on Channels' },
    ],
    body: 'A phone-friendly booking page does not need a new brand or a 20-page redesign. Start with the one page patients open from map results, and make sure the confirm button stays on screen.',
  },
  {
    id: 94,
    when: 'Today, Thu 3 Dec, 11:35',
    status: 'approved',
    networks: ['bluesky', 'mastodon'],
    targets: [
      { network: 'bluesky', status: 'handed_over', note: 'Handed to the publisher at 11:35; checking for the live link' },
      { network: 'mastodon', status: 'waiting', note: 'Held because Mastodon is stopped' },
    ],
    body: 'Three signs a practice website was built for desktop monitors only: tiny tap targets, a multi-column intake table, and a note asking mobile visitors to call the front desk.',
  },
];

const PAST_POSTS = [
  {
    id: 93,
    when: 'Today, Thu 3 Dec, 09:30',
    status: 'approved',
    body: 'When a clinic\'s footer still says © 2019, new patients wonder whether the hours and phone number are current too. Keeping a small site fast and current takes far less than starting over.',
    targets: [
      { network: 'bluesky', status: 'published', url: 'https://bsky.example/profile/northlane.example/post/3l9j8a', at: '09:31' },
      { network: 'mastodon', status: 'published', url: 'https://social.northlane.example/@northlane/1135882041', at: '09:31' },
    ],
  },
  {
    id: 91,
    when: 'Tue 1 Dec, 13:00',
    status: 'approved',
    body: 'Rebuilt the patient booking flow for Bluebird Dental so mobile visitors can pick an appointment without pinching or scrolling sideways: northlane.example/work/bluebird',
    targets: [
      { network: 'bluesky', status: 'published', url: 'https://bsky.example/profile/northlane.example/post/3l9g4k', at: 'Tue 13:01' },
      { network: 'mastodon', status: 'failed', error: 'Sign in to Mastodon again in the publisher' },
    ],
  },
  {
    id: 89,
    when: 'Mon 30 Nov, 13:00',
    status: 'approved',
    body: 'Nine days from first call to live site for Garza Plumbing, focused on phone speed and a clear service-area map: northlane.example/work/garza',
    targets: [
      { network: 'bluesky', status: 'published', url: 'https://bsky.example/profile/northlane.example/post/3l9e1p', at: 'Mon 13:02' },
      { network: 'linkedin', status: 'failed', error: 'LinkedIn rejected the post: Advertising API access is not yet approved for this app' },
    ],
  },
  {
    id: 92,
    when: 'Wed 2 Dec, 13:00',
    status: 'cancelled',
    reason: 'Cancelled by you at 10:15 before its scheduled time.',
    body: 'Half of the local service sites we check take more than four seconds to show a phone number over mobile data.',
    targets: [
      { network: 'bluesky', status: 'cancelled' },
      { network: 'mastodon', status: 'cancelled' },
    ],
  },
  {
    id: 85,
    when: 'Fri 27 Nov, 13:00',
    status: 'cancelled',
    reason: 'Week of 23 Nov ended before this draft went out; nothing is published after its week.',
    body: 'Short checklist before winter rush: test your quote form from a phone, check HTTPS, and make sure holiday hours match map listings.',
    targets: [
      { network: 'bluesky', status: 'cancelled' },
      { network: 'mastodon', status: 'cancelled' },
    ],
  },
  {
    id: 84,
    when: 'Thu 26 Nov, 13:00',
    status: 'rejected',
    reason: 'Rejected by you: Too close to Tuesday\'s post.',
    body: 'Most independent practices don\'t need a marketing retainer, just a booking page that works on a phone.',
    targets: [
      { network: 'bluesky', status: 'cancelled' },
      { network: 'mastodon', status: 'cancelled' },
    ],
  },
];

assert.equal(WEEK_WAITING.length, POSTS_PER_WEEK);
assert.deepEqual(validatePost(WEEK_WAITING[0].body, WEEK_WAITING[0].networks), []);
assert.deepEqual(validatePost(WEEK_WAITING[1].body, WEEK_WAITING[1].networks), []);
assert.deepEqual(validatePost(WEEK_WAITING[2].body, WEEK_WAITING[2].networks), []);
assert.equal(validatePost(WEEK_WAITING[3].body, WEEK_WAITING[3].networks).length, 2);
assert.deepEqual(validatePost(WEEK_WAITING[4].body, WEEK_WAITING[4].networks), []);
const READY_WEEK_POSTS = WEEK_WAITING.filter((p) => validatePost(p.body, p.networks).length === 0 && p.missing.length === 0);
assert.equal(READY_WEEK_POSTS.length, 3);
assert.ok(publishingNetworkRow({ network: 'linkedin', label: 'LinkedIn', limit: 3000, cap: 1, chosen: false, accounts: [] }).includes('No account'));

// Every post status and every target status in architecture-fleet §15.2 appears on posts.html.
const ALL_SAMPLE_POSTS = [...WEEK_WAITING, ...UPCOMING_POSTS, ...PAST_POSTS];
assert.deepEqual(
  new Set(ALL_SAMPLE_POSTS.map((p) => p.status)),
  new Set(Object.keys(POST_STATUS_PILL)),
);
assert.deepEqual(
  new Set(ALL_SAMPLE_POSTS.flatMap((p) => p.targets.map((t) => t.status))),
  new Set(Object.keys(TARGET_STATUS_PILL)),
);
for (const p of PAST_POSTS) {
  for (const t of p.targets) {
    if (t.url) assert.match(t.url, /^https:\/\/[a-z0-9.-]+\.example\//);
  }
}

function postLengthBar(len, networks) {
  const shortest = Math.min(...networks.map((net) => POST_LIMITS[net]));
  const over = len > shortest;
  const pctUsed = Math.min((len / shortest) * 100, 100);
  const perNet = networks
    .map((net) => {
      const lim = POST_LIMITS[net];
      const bad = len > lim;
      return `<span class="num small ${bad ? '' : 'muted'}" style="${bad ? 'color:var(--negative);font-weight:500' : ''}">${len} / ${lim} ${NETWORK_LABEL[net]}</span>`;
    })
    .join('<span class="small muted"> · </span>');
  return `<div style="display:flex;align-items:center;gap:12px;flex-wrap:wrap">
    <span class="track" style="width:112px;flex:none"><i style="width:${pctUsed}%;${over ? 'background:var(--negative)' : ''}"></i></span>
    <span>${perNet}</span>
  </div>`;
}

function renderWaitingPost(p) {
  const problems = validatePost(p.body, p.networks);
  const ready = problems.length === 0 && p.missing.length === 0;
  const targets = p.targets
    .map((t) => pill(`${NETWORK_LABEL[t.network]} · ${TARGET_STATUS_PILL[t.status][0]}`, TARGET_STATUS_PILL[t.status][1]))
    .join('');
  const badge = problems.length
    ? pill('Needs fixing', 'neg')
    : p.missing.length
      ? pill('Missing fact', 'warn')
      : pill('Ready to approve', 'pos');
  return `<article class="msg" style="display:flex;flex-direction:column;gap:10px">
    <div class="msg-h" style="margin-bottom:0;align-items:center;flex-wrap:wrap">
      <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
        <h3>${esc(p.when)}</h3>
        ${badge}
        ${p.originalBody ? '<span class="small muted">Edited by you</span>' : ''}
        <span class="chips">${targets}</span>
      </div>
      ${postLengthBar(p.body.length, p.networks)}
    </div>
    ${p.editing
      ? `<div class="stack" style="gap:8px;max-width:760px">
          <span class="area" style="border-color:var(--negative)">${esc(p.body)}</span>
          ${problems.map((err) => `<p class="small" role="alert" style="color:var(--negative)">${esc(err)}</p>`).join('')}
          <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
            <button class="btn secondary sm">Save edit</button>
            <button class="btn outline sm">Cancel edit</button>
            <span class="spacer"></span>
            <span class="input" style="width:200px;min-height:28px;padding:4px 10px;color:var(--faint)">Reason to reject (optional)</span>
            <button class="btn text sm danger">Reject</button>
          </div>
        </div>`
      : `<div class="msg-body" style="max-width:760px"><p>${esc(p.body)}</p></div>
        ${problems.map((err) => `<p class="small" role="alert" style="color:var(--negative)">${esc(err)}</p>`).join('')}
        ${p.missing.length ? `<div class="notice" style="justify-content:flex-start;gap:8px;max-width:760px"><span><b style="font-weight:500">Missing fact:</b> ${esc(p.missing[0])} Editing this post clears the missing-fact hold.</span></div>` : ''}
        <div style="display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap">
          <span class="small muted">${ready ? 'Included when you press Approve the week.' : 'Skipped by Approve the week until you edit or reject it.'}</span>
          <div class="actions"><button class="btn text sm danger">Reject</button><button class="btn outline sm">Edit</button></div>
        </div>`}
  </article>`;
}

function renderUpcomingPost(p) {
  const locked = p.targets.some((t) => t.status !== 'waiting');
  const targets = p.targets
    .map((t) => {
      const [label, cls] = TARGET_STATUS_PILL[t.status];
      return `<span style="display:inline-flex;align-items:center;gap:6px">${pill(`${NETWORK_LABEL[t.network]}: ${label}`, cls)}<span class="small muted">${esc(t.note)}</span></span>`;
    })
    .join('<span class="small muted"> · </span>');
  return `<article class="msg" style="display:flex;flex-direction:column;gap:10px">
    <div class="msg-h" style="margin-bottom:0;align-items:center;flex-wrap:wrap">
      <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
        <h3>${esc(p.when)}</h3>
        ${pill(POST_STATUS_PILL[p.status][0], POST_STATUS_PILL[p.status][1])}
      </div>
      ${postLengthBar(p.body.length, p.networks)}
    </div>
    <div class="msg-body" style="max-width:760px"><p>${esc(p.body)}</p></div>
    <div style="display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap">
      <div style="display:flex;flex-wrap:wrap;gap:6px 12px">${targets}</div>
      ${locked
        ? '<span class="small muted">Already handed over; can no longer be edited or cancelled</span>'
        : '<div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap"><span class="small muted">Editing returns this post to waiting for you</span><button class="btn outline sm">Edit</button><button class="btn text sm danger">Cancel</button></div>'}
    </div>
  </article>`;
}

function renderPastPost(p) {
  const [stLabel, stCls] = POST_STATUS_PILL[p.status];
  const outcomes = p.targets
    .map((t) => {
      const [tLabel, tCls] = TARGET_STATUS_PILL[t.status];
      if (t.status === 'published') {
        const shortUrl = t.url.replace(/^https:\/\//, '');
        return `<div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap;min-width:0">${pill(`${NETWORK_LABEL[t.network]}: ${tLabel}`, tCls)}<a class="small mono" href="${esc(t.url)}" target="_blank" rel="noopener noreferrer" style="text-decoration:underline;overflow-wrap:anywhere;min-width:0">${esc(shortUrl)}</a><span class="small muted num">${esc(t.at)}</span></div>`;
      }
      if (t.status === 'failed') {
        return `<div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">${pill(`${NETWORK_LABEL[t.network]}: ${tLabel}`, tCls)}<span class="small" style="color:var(--negative)">${esc(t.error)}</span><a class="small muted" href="channels.html" style="text-decoration:underline">Open Channels</a></div>`;
      }
      return `<div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">${pill(`${NETWORK_LABEL[t.network]}: ${tLabel}`, tCls)}</div>`;
    })
    .join('');
  return `<article class="msg" style="display:flex;flex-direction:column;gap:8px">
    <div class="msg-h" style="margin-bottom:0;align-items:center;flex-wrap:wrap">
      <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap"><h3>${esc(p.when)}</h3>${pill(stLabel, stCls)}</div>
      ${p.reason ? `<span class="small muted">${esc(p.reason)}</span>` : ''}
    </div>
    <div class="msg-body" style="max-width:760px"><p class="muted">${esc(p.body)}</p></div>
    <div style="display:flex;flex-direction:column;gap:6px">${outcomes}</div>
  </article>`;
}

function postsBody() {
  const blockedCount = WEEK_WAITING.length - READY_WEEK_POSTS.length;
  return `
${titleRow('Posts', `<b>${WEEK_WAITING.length} posts for the week of Mon 7 Dec are waiting for you.</b> ${READY_WEEK_POSTS.length} are ready to approve; ${blockedCount} need an edit or rejection first.`, '<a class="btn outline" href="connections.html">Publishing settings</a>')}
<div class="scope-row">${seg([`Waiting ${WEEK_WAITING.length}`, `To come ${UPCOMING_POSTS.length}`, `Past ${PAST_POSTS.length}`], `Waiting ${WEEK_WAITING.length}`)}<span class="stamp">Posts always wait for you and never mention anyone.</span></div>
<div class="stack">
  <section class="card">
    <div class="card-h" style="padding-bottom:12px;align-items:center;flex-wrap:wrap">
      <div><h2>Week of Mon 7 Dec</h2><p class="muted">Approving the week approves the ${READY_WEEK_POSTS.length} ready posts and leaves the ${blockedCount} with a problem or missing fact waiting for you.</p></div>
      <button class="btn primary">Approve the week</button>
    </div>
    <div style="border-top:1px solid var(--border)">${WEEK_WAITING.map(renderWaitingPost).join('')}</div>
  </section>
  <section class="card">
    <div class="card-h" style="padding-bottom:12px">
      <div><h2>Approved posts to come</h2><p class="muted">Each post is handed to the publisher only when its scheduled time arrives, inside your working hours. Pausing the bot or stopping a network holds everything not yet handed over.</p></div>
      <span class="small muted" style="white-space:nowrap;flex:none">Week of Mon 30 Nov</span>
    </div>
    <div style="border-top:1px solid var(--border)">${UPCOMING_POSTS.map(renderUpcomingPost).join('')}</div>
  </section>
  <section class="card">
    <div class="card-h" style="padding-bottom:12px">
      <div><h2>Published, failed and cancelled</h2><p class="muted">Live links come from the publisher once each network confirms the post. A failed post stops that network on Channels until you resume it.</p></div>
      <span class="small muted" style="white-space:nowrap;flex:none">Recent weeks</span>
    </div>
    <div style="border-top:1px solid var(--border)">${PAST_POSTS.map(renderPastPost).join('')}</div>
  </section>
</div>`;
}

const PUBLISHING_SERVICES = [
  { part: 'The publisher (Postiz)', role: 'Web screen for connecting accounts, and the workspace API bots hand posts to', state: 'Running', cpu: 0.6, mem: 420 },
  { part: 'Workflow engine', role: 'Runs and tracks publishing hand-offs', state: 'Running', cpu: 0.4, mem: 340 },
  { part: 'Publisher database', role: 'Stores workspaces and connected accounts', state: 'Running', cpu: 0.1, mem: 95 },
  { part: 'Workflow database', role: 'Stores workflow history and schedules', state: 'Running', cpu: 0.1, mem: 85 },
  { part: 'Publisher cache', role: 'Keeps sessions and rate limits', state: 'Running', cpu: 0.1, mem: 32 },
];
const PUBLISHING_MEM = sum(PUBLISHING_SERVICES, 'mem');
const PUBLISHING_CPU = Math.round(sum(PUBLISHING_SERVICES, 'cpu') * 10) / 10;
assert.equal(PUBLISHING_MEM, 972);

const NETWORK_REQUIREMENTS = [
  ['Bluesky', pill('Offered', 'pos'), 'Free. Needs a Bluesky app password, typed straight into the publisher when you connect the account. Nothing to set up on this page.'],
  ['Mastodon', pill('Offered', 'pos'), 'Free. Needs the server address above. The publisher takes one Mastodon server for the whole installation, so every bot\'s Mastodon account must be on that one server.'],
  ['LinkedIn', pill('Optional'), 'Free in money, but needs your own LinkedIn developer app, a LinkedIn Page tied to that app, and LinkedIn\'s approval for Advertising API access (requested by form).'],
  ['Facebook, Instagram and Threads', pill('Not offered'), 'Not offered. Meta requires app review before an app can publish, Facebook posts only to Pages, and Instagram only from professional accounts.'],
  ['X', pill('Not offered'), 'Not offered. X charges for API access to publish posts.'],
];

function fleetPublishingBody() {
  const TYPICAL_MAX_MB = 1200;
  const svcRows = PUBLISHING_SERVICES.map((s) => ({
    cells: [
      `${esc(s.part)}<span class="m-sub">${esc(s.role)} · ${s.mem} MB</span>`,
      `<span class="muted">${esc(s.role)}</span>`,
      pill(s.state, 'pos'),
      `${s.cpu.toFixed(1)}%`,
      `${s.mem} MB`,
    ],
  }));
  const netRows = NETWORK_REQUIREMENTS.map(([name, statusPill, req]) => ({
    cells: [
      `${esc(name)}<span class="m-sub">${esc(req)}</span>`,
      statusPill,
      `<div style="white-space:normal;padding-block:8px" class="muted">${esc(req)}</div>`,
    ],
  }));
  return `
${titleRow('Publishing', `<b>Publishing is on.</b> The publisher (Postiz) is running on this machine and using ${PUBLISHING_MEM} MB of memory across its ${PUBLISHING_SERVICES.length} background services.`, '<button class="btn secondary">Turn off</button><a class="btn primary" href="http://127.0.0.1:7809/">Open the publisher</a>')}
<div style="margin-top:20px" class="stack">
  ${kpis([
    { lead: true, k: 'Publishing', v: 'On', c: 'off by default; uses 0 MB when turned off' },
    { k: 'Memory used now', v: `${PUBLISHING_MEM} MB`, c: `expect about 1 to 1.2 GB while on (${PUBLISHING_CPU}% CPU)` },
    { k: 'Networks ready here', v: 3, c: 'Bluesky ready; Mastodon and LinkedIn set up' },
    { k: 'Bots publishing', v: '2<small>of 4</small>', c: 'each bot uses its own workspace key' },
  ])}
  ${card(
    'What publishing costs in memory',
    `<div style="padding:12px var(--card-pad) 16px">
      <div style="display:flex;justify-content:space-between;gap:12px;flex-wrap:wrap"><span>Memory used by the publishing services right now</span><span class="num"><b style="font-weight:500">${PUBLISHING_MEM} MB</b> <span class="muted">of ~${TYPICAL_MAX_MB} MB typical</span></span></div>
      <div class="track" style="margin-top:8px"><i style="width:${Math.round((PUBLISHING_MEM / TYPICAL_MAX_MB) * 100)}%"></i></div>
      <p class="small muted" style="margin-top:8px">The publisher brings its own databases and workflow engine, so it is the heaviest optional part of Outreach. Turn it off above whenever no bot is publishing to free all ${PUBLISHING_MEM} MB.</p>
    </div>
    ${table(
      [{ t: 'Service' }, { t: 'What it does', cls: 'opt' }, { t: 'State' }, { t: 'CPU', cls: 'num opt' }, { t: 'Memory', cls: 'num' }],
      svcRows,
      { foot: `<tr><td class="muted">All publishing services</td><td class="opt"></td><td></td><td class="num opt">${PUBLISHING_CPU.toFixed(1)}%</td><td class="num">${PUBLISHING_MEM} MB</td></tr>` },
    )}`,
    { flush: true, right: '<span class="small muted">Measured every 15 seconds</span>' },
  )}
  <div>
    <section class="set"><div><h2>The publisher (Postiz)</h2><p class="desc">Create your one login inside the publisher, then make one workspace for each bot that will post. Connect that bot's social accounts inside its workspace and copy the workspace's API key into that bot's Connections screen.</p><p class="desc">The publisher holds nothing for later: a bot hands a post over only when its scheduled time arrives.</p></div>
      <div class="panel">
        <dl class="kv">
          <dt>Address</dt><dd class="mono">http://127.0.0.1:7809/</dd>
          <dt>Access</dt><dd>This machine only, protected by your Outreach owner key</dd>
          <dt>Workspaces</dt><dd>One workspace per bot, so one bot's key never sees another bot's accounts</dd>
        </dl>
        <div style="display:flex;justify-content:space-between;align-items:center;gap:12px;padding-top:8px;border-top:1px solid var(--rule);flex-wrap:wrap"><span class="small muted">Sign in to Bluesky, Mastodon or LinkedIn accounts inside each bot's workspace.</span><a class="btn outline" href="http://127.0.0.1:7809/">Open the publisher</a></div>
      </div></section>
    <section class="set"><div><h2>Mastodon</h2><p class="desc">Enter the address of your Mastodon server. Outreach registers an app on that server for the publisher automatically and restarts the publisher when publishing is on.</p><p class="desc"><b style="color:var(--text);font-weight:500">One server for every bot.</b> The publisher supports one Mastodon server per installation, so every bot's Mastodon account must be on this server.</p></div>
      <div class="panel">
        <div style="display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap"><span class="lbl">Server registration</span>${pill('Set on 1 Dec', 'pos')}</div>
        ${field('Mastodon server address', 'https://social.northlane.example', { mono: true })}
        <div style="display:flex;justify-content:space-between;align-items:center;gap:12px;flex-wrap:wrap"><span class="small muted">Must be a public https address. The generated app secret is write-only and never shown.</span><button class="btn secondary">Save Mastodon server</button></div>
      </div></section>
    <section class="set"><div><h2>LinkedIn</h2><p class="desc">Optional. LinkedIn needs your own LinkedIn developer app, associated with a LinkedIn Page, with LinkedIn's Advertising API access approved.</p><p class="desc">Paste your app's client ID and client secret below. Both are write-only and never shown again.</p></div>
      <div class="panel">
        <div style="display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap"><span class="lbl">Developer app credentials</span>${pill('Set on 2 Dec', 'pos')}</div>
        <div class="grid2">${secretField('Client ID', 'Set on 2 Dec')}${secretField('Client secret', 'Set on 2 Dec')}</div>
        <div style="display:flex;justify-content:space-between;align-items:center;gap:12px;flex-wrap:wrap"><span class="small muted">Saving keeps your Mastodon setup untouched and restarts the publisher if it is on.</span><button class="btn secondary">Save LinkedIn app</button></div>
      </div></section>
  </div>
  ${card('What each network needs', table([{ t: 'Network' }, { t: 'In Outreach' }, { t: 'What it needs, in plain words', cls: 'opt' }], netRows), { flush: true })}
  <div class="stack" style="margin-top:4px">
    <div class="rail-h"><h2 style="font-size:16px">Other states on this screen</h2><p class="small muted">How this page looks while publishing is turned off (the default after installing), and when publishing is not installed.</p></div>
    <div class="grid2">
      ${card('Publishing is off', `<div style="display:flex;align-items:center;gap:8px;margin-bottom:8px">${pill('Off')}<span class="small muted">0 MB used · all ${PUBLISHING_SERVICES.length} publishing services stopped</span></div><p class="muted">Publishing starts turned off so it uses no memory until you want social posts. Saved Mastodon and LinkedIn settings stay ready for the next time you turn it on.</p><div style="display:flex;justify-content:flex-end;margin-top:12px"><button class="btn outline sm">Turn on</button></div>`)}
      ${card('Publishing is not installed', `<p class="empty">Social publishing is not included in this installation. Run the Outreach install command again to create the publishing services; your bots, leads and emails stay untouched.</p>`)}
    </div>
  </div>
</div>`;
}

// ------------------------------------------------------------------ R6: Browser environments, remote sign-in and social work
const MAX_ENVIRONMENTS = 5;
const BROWSER_BOT_CAPS = { comment: 10, connect: 10, message: 15 };
const ACCOUNT_FULL_CAPS = { comment: 10, connect: 10, message: 15 };
const ACCOUNT_READ_LIMITS = { search: 10, inbox: 48 };
// Account ramp (architecture-fleet §16.5): starts at 2 of each a day on dayIdx 0, rising in a straight line over 14 days.
const accountRampCap = (action, dayIdx) => {
  const full = ACCOUNT_FULL_CAPS[action];
  return dayIdx >= 14 ? full : Math.round(2 + ((full - 2) * dayIdx) / 14);
};
assert.equal(accountRampCap('comment', 7), 6);
assert.equal(accountRampCap('connect', 7), 6);
assert.equal(accountRampCap('message', 7), 9);

const ACCOUNT_STATE_UI = {
  signed_out: ['Signed out', ''],
  read_only: ['Reading only', 'data'],
  live: ['Live', 'pos'],
  stopped: ['Stopped', 'neg'],
};

const ACCOUNT_STOP_REASONS = {
  login: {
    short: 'asked to sign in again',
    title: 'Asked to sign in again',
    what: 'LinkedIn showed a sign-in page instead of the signed-in feed because the session expired or was signed out elsewhere.',
  },
  verification: {
    short: 'asked for a verification step',
    title: 'Asked for a verification step',
    what: 'LinkedIn asked for a verification code, puzzle or security check. Outreach never tries to solve or bypass one; it stops at once.',
  },
  warning: {
    short: 'showed an unusual-activity warning',
    title: 'Showed an unusual-activity warning',
    what: 'LinkedIn showed a notice warning about automated or unusual activity on the account.',
  },
  page_changed: {
    short: 'page layout was not recognised',
    title: 'Page layout was not recognised',
    what: 'LinkedIn changed a page so Outreach could not recognise where to read or click safely.',
  },
};

const accountStateLabel = (acc) =>
  acc.state === 'stopped'
    ? `Stopped: ${ACCOUNT_STOP_REASONS[acc.stopReason].short}`
    : ACCOUNT_STATE_UI[acc.state][0];

const accountStatePill = (acc) => pill(accountStateLabel(acc), ACCOUNT_STATE_UI[acc.state][1]);

const SIGNAL_KIND_UI = {
  intent_post: ['Matching post', 'data', 'Allows a comment on that post, or a connection request'],
  comment_reply: ['Replied to your comment', 'data', 'Allows a connection request whose note names the reply'],
  connection_accepted: ['Accepted your connection request', 'pos', 'Allows a LinkedIn message'],
  message: ['Sent you a message', 'pos', 'Allows an answer message'],
};

const BOT1_SOCIAL_TODAY = { comments: 3, connects: 1, messages: 2 };
const BOT2_SOCIAL_TODAY = { comments: 2, connects: 1, messages: 2 };
const BOT3_SOCIAL_TODAY = { comments: 1, connects: 0, messages: 0 };
const BOT4_SOCIAL_TODAY = { comments: 0, connects: 0, messages: 0 };

const ENVIRONMENTS = [
  {
    slot: 1,
    name: 'Studio browser',
    running: true,
    cpu: 0.9,
    mem: 310,
    netIn: 24,
    netOut: 7,
    upSince: '08:02',
    bots: [1, 2],
    shared: true,
    turn: "Bot 2's turn",
    turnKind: 'bot',
    turnNote: 'Accounting firm leads · lease ends at 11:44 (up to 2 min per turn)',
    accounts: [
      {
        network: 'linkedin',
        label: 'LinkedIn',
        state: 'live',
        stopReason: '',
        termsAcceptedAt: 'Wed 25 Nov, 16:10',
        signedInAt: 'Wed 25 Nov, 16:18',
        liveAt: 'Thu 26 Nov, 09:05',
        rampDayIdx: 7,
        today: {
          comment: BOT1_SOCIAL_TODAY.comments + BOT2_SOCIAL_TODAY.comments,
          connect: BOT1_SOCIAL_TODAY.connects + BOT2_SOCIAL_TODAY.connects,
          message: BOT1_SOCIAL_TODAY.messages + BOT2_SOCIAL_TODAY.messages,
        },
        readsToday: { search: 4, inbox: 14 },
      },
    ],
  },
  {
    slot: 2,
    name: 'Founder browser',
    running: true,
    cpu: 0.2,
    mem: 285,
    netIn: 8,
    netOut: 2,
    upSince: '08:02',
    bots: [3],
    shared: false,
    turn: 'Free',
    turnKind: 'free',
    turnNote: 'No bot holds a turn; LinkedIn is paused until you sign in again',
    accounts: [
      {
        network: 'linkedin',
        label: 'LinkedIn',
        state: 'stopped',
        stopReason: 'login',
        stoppedAt: 'Today, 10:48',
        termsAcceptedAt: 'Fri 27 Nov, 11:00',
        signedInAt: 'Fri 27 Nov, 11:06',
        liveAt: 'Sat 28 Nov, 09:30',
        rampDayIdx: 5,
        today: {
          comment: BOT3_SOCIAL_TODAY.comments,
          connect: BOT3_SOCIAL_TODAY.connects,
          message: BOT3_SOCIAL_TODAY.messages,
        },
        readsToday: { search: 2, inbox: 6 },
      },
    ],
  },
  {
    slot: 3,
    name: 'Clinic browser',
    running: true,
    cpu: 0.4,
    mem: 290,
    netIn: 5,
    netOut: 1,
    upSince: '09:15',
    bots: [4],
    shared: false,
    turn: "You're in the view",
    turnKind: 'owner',
    turnNote: 'Bots wait while you have the browser view open',
    accounts: [
      {
        network: 'linkedin',
        label: 'LinkedIn',
        state: 'read_only',
        stopReason: '',
        termsAcceptedAt: 'Today, 09:16',
        signedInAt: 'Today, 09:22',
        liveAt: '',
        rampDayIdx: null,
        today: { comment: 0, connect: 0, message: 0 },
        readsToday: { search: 1, inbox: 2 },
      },
    ],
  },
  {
    slot: 4,
    name: 'Agency browser',
    running: false,
    cpu: 0,
    mem: 0,
    netIn: 0,
    netOut: 0,
    upSince: '',
    bots: [],
    shared: false,
    turn: 'Free',
    turnKind: 'free',
    turnNote: 'Browser is stopped',
    accounts: [
      {
        network: 'linkedin',
        label: 'LinkedIn',
        state: 'signed_out',
        stopReason: '',
        termsAcceptedAt: 'Wed 2 Dec, 17:20',
        signedInAt: '',
        liveAt: '',
        rampDayIdx: null,
        today: { comment: 0, connect: 0, message: 0 },
        readsToday: { search: 0, inbox: 0 },
      },
    ],
  },
];

const SOCIAL_APPROVALS = [
  {
    id: 401,
    person: 'Maya Lin',
    role: 'Owner, Creekside Family Dental · Austin, US',
    action: 'comment',
    actionLabel: 'Comment on post',
    queuedAt: '11:18',
    campaign: 'Austin clinic owners on LinkedIn',
    phrase: 'patients calling to book because online form',
    signal: {
      kind: 'intent_post',
      at: 'Today, 11:02',
      url: 'https://linkedin.example/posts/maya-lin-booking-7269',
      quote: 'Three patients told our front desk this week that they tried to book a hygiene visit from their phone and gave up when the calendar stopped scrolling. Has any other small practice fixed mobile booking without changing practice software?',
    },
    draft: 'Keeping the existing practice scheduler and rebuilding only the mobile screen in front of it is usually enough. When we rebuilt the booking step for Bluebird Dental, cutting the first screen down to appointment type and open times stopped mobile visitors having to pinch or scroll sideways.',
  },
  {
    id: 402,
    person: 'Devon Brooks',
    role: 'Practice Manager, Southpark Physical Therapy · Austin, US',
    action: 'connect',
    actionLabel: 'Connection request',
    queuedAt: '10:54',
    campaign: 'Austin clinic owners on LinkedIn',
    signal: {
      kind: 'comment_reply',
      at: 'Today, 10:40',
      url: 'https://linkedin.example/posts/devon-brooks-intake-7264',
      context: 'Answered the comment you approved yesterday on his post about mobile intake forms:',
      quote: 'Good point on keeping the first screen to visit type and time slot. Our intake page asks 14 questions before showing open times. Did Bluebird Dental keep their existing scheduler behind the new page?',
    },
    draft: 'Hi Devon, following up on your question on my comment: yes, Bluebird Dental kept their existing scheduler and we rebuilt only the mobile booking screen in front of it. Glad to connect here.',
  },
  {
    id: 403,
    person: 'Priya Nair',
    role: 'Co-owner, Barton Springs Optometry · Austin, US',
    action: 'message',
    actionLabel: 'Message',
    queuedAt: '10:12',
    campaign: 'Austin clinic owners on LinkedIn',
    signal: {
      kind: 'connection_accepted',
      at: 'Today, 09:58',
      url: '',
      quote: 'Accepted the connection request you approved on Wed 2 Dec after her post about phone exam requests.',
    },
    draft: `Thanks for connecting, Priya. Since you mentioned patients abandoning the exam request page on phones, I can record a short two-minute walkthrough of what happens on a narrow screen, or if you would rather talk live my calendar is at ${OWNER.booking}.`,
  },
  {
    id: 404,
    person: 'Carlos Mendez',
    role: 'Owner, Redbud Veterinary Care · Round Rock, US',
    action: 'message',
    actionLabel: 'Message (answer)',
    queuedAt: '09:46',
    campaign: 'Austin clinic owners on LinkedIn',
    replyClass: 'Question',
    signal: {
      kind: 'message',
      at: 'Today, 09:41',
      url: '',
      quote: 'Hi Sam, thanks for the note. Rough ballpark, what does fixing just the phone appointment page cost if the rest of our WordPress site stays as it is?',
    },
    draft: `Hi Carlos, a standalone phone-layout and booking-page fix on an existing WordPress site runs $400 to $900 and usually takes under two weeks. Happy to look at the appointment page first if you want to pick a time at ${OWNER.booking}.`,
  },
];

// Every account state, stop reason and signal kind in architecture-fleet §16 is covered.
assert.deepEqual(
  new Set(ENVIRONMENTS.flatMap((e) => e.accounts.map((a) => a.state))),
  new Set(Object.keys(ACCOUNT_STATE_UI)),
);
assert.deepEqual(
  new Set(SOCIAL_APPROVALS.map((it) => it.signal.kind)),
  new Set(Object.keys(SIGNAL_KIND_UI)),
);
assert.deepEqual(
  new Set(ENVIRONMENTS.map((e) => e.turn)),
  new Set(["Bot 2's turn", 'Free', "You're in the view"]),
);
// Comments and connection notes carry no links; messages may carry only the identity's booking link (§16.7).
for (const it of SOCIAL_APPROVALS) {
  const urls = it.draft.match(/[a-z0-9.-]+\.example(?:\/[^\s.,;)]*)?/gi) ?? [];
  if (it.action === 'comment' || it.action === 'connect') {
    assert.deepEqual(urls, [], `${it.action} draft must carry no links`);
  } else {
    for (const u of urls) assert.equal(u, OWNER.booking);
  }
}

const FLEET_BOTS_R6 = [
  {
    ...FLEET_BOTS_R5[0],
    envSlot: 1,
    socialToday: BOT1_SOCIAL_TODAY,
    socialNote: 'Ready to turn on',
    needs: waiting + SOCIAL_APPROVALS.length + POSTS_PER_WEEK,
  },
  {
    ...FLEET_BOTS_R5[1],
    envSlot: 1,
    socialToday: BOT2_SOCIAL_TODAY,
    socialNote: 'Live, shared',
  },
  {
    ...FLEET_BOTS_R5[2],
    envSlot: 2,
    socialToday: BOT3_SOCIAL_TODAY,
    socialNote: 'Stopped 10:48',
  },
  {
    ...FLEET_BOTS_R5[3],
    envSlot: 3,
    socialToday: BOT4_SOCIAL_TODAY,
    socialNote: 'Reading only',
  },
];

const stoppedAccountsInUse = ENVIRONMENTS.filter((e) => e.bots.length > 0)
  .flatMap((e) => e.accounts)
  .filter((a) => a.state === 'stopped').length;
assert.equal(stoppedAccountsInUse, 1);
const fleetTotalNeedsR6 = (bots) => sum(bots, 'needs') + stoppedAccountsInUse;
assert.equal(fleetTotalNeedsR6(FLEET_BOTS_R6), 34);

const NAV_R6 = [
  ['overview', 'Overview', 'overview.html'],
  ['approvals', 'Approvals', 'approvals.html', waiting + SOCIAL_APPROVALS.length],
  ['posts', 'Posts', 'posts.html', POSTS_PER_WEEK],
  ['inbox', 'Inbox', 'inbox.html', approvals.replies],
  ['leads', 'Leads', 'leads.html'],
  ['campaigns', 'Campaigns', 'campaign.html'],
];

const botSideR6 = (current) => `
    <a class="brand" href="fleet.html">${mark()}<b>Outreach</b></a>
    <p class="scope small muted">${esc(BOT_NAME)}</p>
    <nav class="nav" aria-label="Fleet" style="margin-bottom:12px">${navLink(current)(['fleet', 'All bots', 'fleet.html'])}</nav>
    <nav class="nav" aria-label="Main">${NAV_R6.map(navLink(current)).join('')}</nav>
    <p class="nav-label">The bot</p>
    <nav class="nav" aria-label="The bot">${NAV_BOT_R4.map(navLink(current)).join('')}</nav>
    <div class="side-foot">
      <nav class="nav" aria-label="Settings">${navLink(current)(['settings', 'Settings', 'settings.html'])}</nav>
      <p class="status-row small muted"><span class="dot"></span>Running since 08:02</p>
    </div>`;

const fleetSideR6 = (current, bots = FLEET_BOTS_R6) => {
  const needsTotal = bots.length ? fleetTotalNeedsR6(bots) : 0;
  return `
    <a class="brand" href="fleet.html">${mark()}<b>Outreach</b></a>
    <p class="scope small muted">${esc(OWNER.name)}'s bots</p>
    <nav class="nav" aria-label="Fleet">${[
      ['fleet', 'Fleet', 'fleet.html'],
      ['approvals', 'Needs you', '#', needsTotal],
      ['environments', 'Environments', 'environments.html'],
      ['publishing', 'Publishing', 'fleet-publishing.html'],
      ['resources', 'Resources', '#'],
    ].map(navLink(current)).join('')}</nav>
    <p class="nav-label">Bots, ${bots.length} of ${MAX_BOTS}</p>
    <nav class="nav" aria-label="Bots">${bots.map((b) => `<a href="${b.href}" ${current === b.slug ? 'aria-current="page"' : ''}><span class="dot ${b.state === 'Running' ? '' : 'idle'}" style="margin:0 5px"></span><span class="clip">${esc(b.name)}</span>${b.needs ? `<span class="count">${b.needs}</span>` : ''}</a>`).join('')}<a href="fleet-new-bot.html" ${current === 'new' ? 'aria-current="page"' : ''}>${icon('plus')}<span>Add a bot</span></a></nav>
    <div class="side-foot">
      <nav class="nav" aria-label="Settings">${navLink(current)(['settings', 'Fleet settings', '#'])}</nav>
      <p class="status-row small muted"><span class="dot ${bots.length ? '' : 'idle'}"></span>${bots.length ? `${bots.filter((b) => b.state === 'Running').length} of ${bots.length} bots running` : 'No bots yet'}</p>
    </div>`;
};

// LinkedIn browser panel on a bot's Channels screen (architecture-fleet §16.7, §16.9; CO-127).
// Note: invariant 11 — a bot never learns which other bot shares its environment.
function linkedinBrowserChannelCard() {
  const s = BOT1_SOCIAL_TODAY;
  const actionRows = [
    ['Comments', s.comments, BROWSER_BOT_CAPS.comment, 'On matching posts after your approval'],
    ['Connection requests', s.connects, BROWSER_BOT_CAPS.connect, 'With a plain-text note naming the post or reply'],
    ['Messages', s.messages, BROWSER_BOT_CAPS.message, 'Only after an accepted request or a message to you'],
  ].map(([label, used, lim, note]) => ({
    cells: [
      `<div style="white-space:normal;padding-block:6px">${label}<span class="two" style="white-space:normal">${note}</span></div>`,
      `${used} <span class="muted">of ${lim}</span>${miniTrack(used, lim)}`,
      `<span class="muted">${lim} a day on this bot</span>`,
    ],
  }));
  const otherStates = [
    ['Channel is Working (account Live)', pill('Working', 'pos'), 'Sends approved drafts within the caps; no Turn on button is needed.'],
    ['Account is Reading only', pill('Reading only', 'data'), 'Searches posts and reads replies only; Turn on is hidden until you press Go live on the fleet screen.'],
    ['Account is Signed out', pill('Signed out'), 'Turn on is hidden until you sign in and run the check on the fleet screen.'],
    ['Account is Stopped', pill('Stopped: asked to sign in again', 'neg'), 'Turn on is hidden until you sign in again through the browser view on the fleet screen.'],
    ['No browser chosen', pill('No browser'), 'Turn on is hidden until this bot is given a browser on the fleet screen.'],
  ];
  return `<section class="card">
    <div class="card-h" style="align-items:center;flex-wrap:wrap">
      <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
        <h2>LinkedIn</h2>
        ${pill('Account: Live', 'pos')}
        ${pill('Paused on this bot')}
        ${pill('Shared with another bot')}
      </div>
      <button class="btn outline sm">Turn on</button>
    </div>
    <div class="card-b" style="padding-bottom:12px">
      <p class="muted">The LinkedIn account in this bot's browser is live, so you can turn this channel on. Because the browser is shared with another bot, they take turns one action at a time and share the account's daily ramp on the fleet, on top of this bot's own caps below.</p>
      <dl class="kv" style="margin-top:12px">
        <dt>Account state</dt><dd>${pill('Live', 'pos')} <span class="small muted">reported by the fleet · last inbox check today at 11:30</span></dd>
        <dt>Sharing</dt><dd>Shared with another bot <span class="small muted">each bot sees only people it contacted</span></dd>
        <dt>Waiting for you</dt><dd><a href="approvals-social.html" style="text-decoration:underline">${SOCIAL_APPROVALS.length} LinkedIn drafts on Approvals</a></dd>
      </dl>
    </div>
    ${table([{ t: 'Action' }, { t: 'Today' }, { t: 'Bot cap', cls: 'opt' }], actionRows)}
    <div class="rows" style="border-top:1px solid var(--rule);background:var(--raised)">
      <div style="padding-block:8px"><span class="small muted"><b style="color:var(--text);font-weight:500">Other states of this panel:</b> "Turn on" is offered only while the fleet reports the account is Live.</span></div>
      ${otherStates.map(([title, badge, desc]) => `<div style="padding-block:8px;flex-direction:column;align-items:flex-start;gap:4px"><span style="display:inline-flex;align-items:center;gap:8px;flex-wrap:wrap">${badge}<span class="small" style="font-weight:500">${esc(title)}</span></span><span class="small muted">${esc(desc)}</span></div>`).join('')}
    </div>
  </section>`;
}

// Person found on LinkedIn, with all four signal kinds from architecture-fleet §16.7 (lead.html, CO-127).
const LINKEDIN_LEAD_SIGNALS = [
  {
    kind: 'intent_post',
    at: 'Tue 1 Dec, 09:12',
    url: 'https://linkedin.example/posts/priya-nair-exams-7251',
    note: 'Matched phrase "patients abandoning exam request on phone" in Austin clinic owners on LinkedIn',
    quote: 'We added evening eye-exam slots last month, and patients still call the desk because our online exam request page cuts off on iPhones.',
  },
  {
    kind: 'comment_reply',
    at: 'Tue 1 Dec, 15:40',
    url: 'https://linkedin.example/posts/priya-nair-exams-7251',
    note: 'Answered your approved comment on her post',
    quote: 'Thanks Sam, that makes sense. Keeping our optical system and fixing just the phone request form would be much easier for staff.',
  },
  {
    kind: 'connection_accepted',
    at: 'Today, 09:58',
    url: '',
    note: 'Accepted the connection request you approved on Wed 2 Dec',
    quote: '',
  },
  {
    kind: 'message',
    at: 'Today, 10:34',
    url: '',
    replyClass: 'Interested',
    note: 'Read from LinkedIn inbox; message answer is waiting on Approvals',
    quote: 'Hi Sam, I grabbed the link from your message. Could we look at our exam form on Tuesday morning before clinic opens?',
  },
];
assert.deepEqual(
  new Set(LINKEDIN_LEAD_SIGNALS.map((s) => s.kind)),
  new Set(Object.keys(SIGNAL_KIND_UI)),
);

function linkedinLeadSection(dot) {
  const tl = [
    ['Today 10:36', 'sent', '<b>LinkedIn answer drafted</b>', 'Waiting for your approval on Approvals.'],
    ['Today 10:34', 'reply', '<b>Signal recorded: sent you a message</b>', 'Classified as interested; asks to talk Tuesday morning.'],
    ['Today 10:15', 'sent', '<b>LinkedIn message sent</b>', 'Approved by you after her connection acceptance.'],
    ['Today 09:58', 'reply', '<b>Signal recorded: accepted your connection request</b>', 'Allows a LinkedIn message.'],
    ['Wed 2 Dec 11:05', 'sent', '<b>Connection request sent</b>', 'Approved by you, with a note naming her comment reply.'],
    ['Tue 1 Dec 15:40', 'reply', '<b>Signal recorded: replied to your comment</b>', 'Allows a connection request.'],
    ['Tue 1 Dec 11:20', 'sent', '<b>Comment posted on LinkedIn</b>', 'Approved by you on her exam-slots post.'],
    ['Tue 1 Dec 09:12', 'sent', '<b>Person found on LinkedIn · signal recorded</b>', 'Post matched campaign phrase in Austin clinic owners on LinkedIn.'],
  ];
  const sigRows = LINKEDIN_LEAD_SIGNALS.map((s) => {
    const [label, cls, allows] = SIGNAL_KIND_UI[s.kind];
    const shortUrl = s.url ? s.url.replace(/^https:\/\//, '') : '';
    return `<div style="flex-direction:column;align-items:stretch;gap:6px;padding-block:12px">
      <div style="display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap">
        <span style="display:inline-flex;align-items:center;gap:6px;flex-wrap:wrap">${pill(label, cls)}${s.replyClass ? pill(s.replyClass, CLASS_PILL[s.replyClass]) : ''}</span>
        <span class="small muted num">${esc(s.at)}</span>
      </div>
      <p class="small muted">${esc(s.note)} · ${esc(allows)}</p>
      ${s.quote ? `<p>"${esc(s.quote)}"</p>` : ''}
      ${shortUrl ? `<a class="small muted" href="${esc(s.url)}" target="_blank" rel="noopener noreferrer" style="text-decoration:underline">${esc(shortUrl)}</a>` : ''}
    </div>`;
  }).join('');
  return `
<div style="margin-top:28px;padding-top:24px;border-top:1px solid var(--border)">
  <p class="rail-h small muted">A person found on LinkedIn (same route, lead kind: person)</p>
  ${titleRow('Priya Nair', '<b>Asked to talk on LinkedIn 68 minutes ago.</b> Co-owner, Barton Springs Optometry · Austin, US.', `<span style="width:170px">${select('Stage: Positive')}</span><a class="btn secondary" href="approvals-social.html">Review drafted answer</a>`)}
  <div class="cols" style="grid-template-columns:minmax(0,1fr) 384px;margin-top:20px">
    <div class="stack">
      ${card('Signals', `<div class="rows">${sigRows}</div><p class="small muted" style="padding:10px var(--card-pad) 12px;border-top:1px solid var(--rule)">Quoted word for word from LinkedIn. Every browser action checks that a recorded signal allows it.</p>`, { flush: true, right: `<span class="small muted">${LINKEDIN_LEAD_SIGNALS.length} signals on LinkedIn</span>` })}
      ${card('Everything that happened', `<div class="tl">${tl.map(([when, kind, what, note]) => `<span class="when">${when}</span><span class="mk">${dot(kind)}</span><span class="what">${what} <span class="muted">${note}</span></span>`).join('')}</div>`)}
    </div>
    <div class="stack">
      ${card('LinkedIn profile', `<dl class="kv" style="grid-template-columns:132px minmax(0,1fr)"><dt>Kind</dt><dd>Person</dd><dt>Network</dt><dd>LinkedIn <span class="small muted">published profile</span></dd><dt>Campaign</dt><dd>Austin clinic owners on LinkedIn</dd><dt>Contacted</dt><dd>Comment, connection request, then 1 message</dd><dt>Shared register</dt><dd>Held by this bot across your fleet</dd></dl>`)}
      ${card('What signals allow', `<div class="rows">${Object.values(SIGNAL_KIND_UI).map(([label, cls, allows]) => `<div style="flex-direction:column;align-items:flex-start;gap:4px;padding-block:10px">${pill(label, cls)}<span class="small muted">${esc(allows)}</span></div>`).join('')}</div>`, { flush: true, right: '<span class="small muted">Always checked</span>' })}
    </div>
  </div>
</div>`;
}

// Social drafts on Approvals (approvals-social.html; architecture-fleet §16.7, §16.9; CO-127).
// R6-5: approved one at a time, with Approve, Edit, Reject and Snooze, and zero trust wording.
function renderSocialApprovalCard(it, primary) {
  const [sigLabel, sigCls, sigAllows] = SIGNAL_KIND_UI[it.signal.kind];
  const shortUrl = it.signal.url ? it.signal.url.replace(/^https:\/\//, '') : '';
  const draftHeading = it.action === 'connect'
    ? 'Connection request · Note'
    : it.action === 'comment'
      ? 'Drafted comment'
      : 'Drafted message';
  const draftRule = it.action === 'connect'
    ? `${it.draft.length} of 300 characters · plain text, no links`
    : it.action === 'comment'
      ? `${words(it.draft)} words (${it.draft.length} characters) · plain text, no links`
      : `${words(it.draft)} words · plain text; may include your booking link`;
  return `<section class="card">
    <div class="card-h" style="align-items:flex-start;flex-wrap:wrap">
      <div>
        <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
          <h2>${esc(it.person)}</h2>
          ${pill(`LinkedIn · ${it.actionLabel}`)}
          ${it.replyClass ? pill(it.replyClass, CLASS_PILL[it.replyClass]) : ''}
        </div>
        <p class="muted">${esc(it.role)}</p>
      </div>
      <div class="actions">
        <button class="btn text danger">Reject</button>
        <button class="btn outline">Snooze</button>
        <button class="btn outline">Edit</button>
        <button class="btn ${primary ? 'primary' : 'secondary'}">Approve</button>
      </div>
    </div>
    <div class="card-b" style="display:flex;flex-direction:column;gap:14px">
      <div style="background:var(--raised);border:1px solid var(--border);border-radius:var(--radius-control);padding:12px 14px;display:flex;flex-direction:column;gap:8px">
        <div style="display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap">
          <span style="display:inline-flex;align-items:center;gap:8px;flex-wrap:wrap"><span class="small muted">Signal that allows this action</span>${pill(sigLabel, sigCls)}</span>
          <span class="small muted num">${esc(it.signal.at)}</span>
        </div>
        ${it.phrase ? `<p class="small muted">Matched campaign phrase "${esc(it.phrase)}" in ${esc(it.campaign)}</p>` : ''}
        ${it.signal.context ? `<p class="small muted">${esc(it.signal.context)}</p>` : ''}
        <p>"${esc(it.signal.quote)}"</p>
        <div style="display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap">
          <span class="small muted">${esc(sigAllows)}</span>
          ${shortUrl ? `<a class="small" href="${esc(it.signal.url)}" target="_blank" rel="noopener noreferrer" style="text-decoration:underline">${esc(shortUrl)}</a>` : ''}
        </div>
      </div>
      <div>
        <div class="msg-h" style="margin-bottom:6px"><h3>${draftHeading}</h3><span class="small muted num">${draftRule}</span></div>
        <div class="msg-body">${paras(it.draft)}</div>
      </div>
    </div>
  </section>`;
}

function approvalsSocialBody() {
  const totalWaiting = waiting + SOCIAL_APPROVALS.length;
  const queue = [
    ...SOCIAL_APPROVALS.map((it, idx) => [
      it.person,
      `LinkedIn ${it.actionLabel.toLowerCase()}: ${SIGNAL_KIND_UI[it.signal.kind][0].toLowerCase()}`,
      it.queuedAt,
      pill('Social'),
      'approvals-social.html',
      idx === 0,
    ]),
    ['Harbour Dental Studio', 'Reply: proposes a call on Friday morning', '11:06', pill('Urgent', 'warn'), 'approvals.html', false],
    ['Mesa Verde Landscaping', 'Reply: answers a question about price', '10:41', pill('Urgent', 'warn'), 'approvals.html', false],
    ['Brightside Physio', '3 emails, first one goes today', '08:32', '', 'approvals.html', false],
    ['Kestrel Accounting', '3 emails, first one goes today', '08:32', '', 'approvals.html', false],
  ];
  return `
${titleRow('Approvals', `<b>${SOCIAL_APPROVALS.length} LinkedIn actions are waiting for your decision,</b> alongside ${approvals.sequences} email sequences and ${approvals.replies} replies.`)}
<div class="scope-row">${seg([`All ${totalWaiting}`, `Social ${SOCIAL_APPROVALS.length}`, `Sequences ${approvals.sequences}`, `Replies ${approvals.replies}`], `Social ${SOCIAL_APPROVALS.length}`)}<span class="stamp">Every comment, connection request and message waits for you one at a time, beside the signal that allows it.</span></div>
<div class="panes">
  <nav class="card queue" aria-label="Waiting for a decision">${queue
    .map(([name, line, at, tag, href, on]) => `<a href="${href}" ${on ? 'aria-current="true"' : ''}><span class="l1"><b>${esc(name)}</b>${tag}<span class="when num">${at}</span></span><span class="l2">${esc(line)}</span></a>`)
    .join('')}<a href="approvals.html" class="muted">Show 4 more email sequences</a></nav>
  <div class="stack">
    ${renderSocialApprovalCard(SOCIAL_APPROVALS[0], true)}
    <p class="rail-h small muted">Other LinkedIn items in this queue (connection request with note, message after accepted request, and message answer)</p>
    ${SOCIAL_APPROVALS.slice(1).map((it) => renderSocialApprovalCard(it, false)).join('')}
  </div>
</div>`;
}

// Fleet: all environments (environments.html; architecture-fleet §16.3, §16.4, §16.9; CO-125).
function environmentsBody() {
  const running = ENVIRONMENTS.filter((e) => e.running);
  const totalMem = sum(running, 'mem');
  const totalCpu = Math.round(sum(running, 'cpu') * 10) / 10;
  const freePlaces = MAX_ENVIRONMENTS - ENVIRONMENTS.length;
  const turnBadge = (e) => {
    if (e.turnKind === 'owner') return pill(e.turn, 'warn');
    if (e.turnKind === 'bot') return pill(e.turn, 'data');
    return pill(e.turn);
  };
  const lowerLead = (s) => s.replace(/^Today/, 'today');
  const envRows = ENVIRONMENTS.map((e) => {
    const acc = e.accounts[0];
    const usedBy = e.bots.length
      ? e.bots.map((sl) => FLEET_BOTS_R6[sl - 1].name).join(' and ')
      : 'Not used by a bot yet';
    const accDetail = acc.state === 'live'
      ? `${acc.today.comment} of ${accountRampCap('comment', acc.rampDayIdx)} comments, ${acc.today.connect} of ${accountRampCap('connect', acc.rampDayIdx)} requests, ${acc.today.message} of ${accountRampCap('message', acc.rampDayIdx)} messages today · ramp day ${acc.rampDayIdx + 1} of 14`
      : acc.state === 'stopped'
        ? `Stopped ${lowerLead(acc.stoppedAt)} · sign in through the browser view, then press "I've signed in"`
        : acc.state === 'read_only'
          ? `Sign-in checked ${lowerLead(acc.signedInAt)} · reading posts and inbox only`
          : `Terms accepted ${acc.termsAcceptedAt} · sign in to begin`;
    const actHref = acc.state === 'stopped' || acc.state === 'signed_out' ? 'environment-view.html' : 'environment.html';
    const actLabel = acc.state === 'stopped' || acc.state === 'signed_out' ? 'Sign in' : 'Open';
    return {
      cells: [
        `<a href="environment.html">${esc(e.name)}</a>${e.shared ? ` ${pill('Shared')}` : ''}<span class="two">${e.bots.length ? `${e.bots.length} ${e.bots.length === 1 ? 'bot' : 'bots'}` : 'Unused'}</span><span class="m-sub">${e.running ? `Running · ${e.mem} MB` : 'Stopped · 0 MB'} · ${esc(usedBy)} · ${esc(e.turn)}</span>`,
        `${e.running ? pill('Running', 'pos') : pill('Stopped')}<span class="two">${e.running ? `${e.mem} MB · ${e.cpu.toFixed(1)}% CPU` : '0 MB · stopped'}</span>`,
        `<div style="white-space:normal;padding-block:8px">${esc(usedBy)}</div>`,
        `<div style="white-space:normal;padding-block:8px"><span style="display:inline-flex;align-items:center;gap:6px;flex-wrap:wrap"><span style="font-weight:500">${esc(acc.label)}</span>${accountStatePill(acc)}</span><span class="two" style="white-space:normal;margin-top:2px">${esc(accDetail)}</span></div>`,
        `<div>${turnBadge(e)}<span class="two" style="white-space:normal;margin-top:2px">${esc(e.turnNote)}</span></div>`,
        `<a class="btn outline sm" href="${actHref}">${actLabel}</a>`,
      ],
    };
  });
  return `
${titleRow('Environments', `<b>${ENVIRONMENTS.length} of ${MAX_ENVIRONMENTS} browsers set up; ${running.length} are running and using ${totalMem} MB of memory.</b> LinkedIn is stopped on ${ENVIRONMENTS[1].name} and waiting for you to sign in again.`, '<a class="btn primary" href="#new-environment">New environment</a>')}
<div style="margin-top:20px" class="stack">
  ${kpis([
    { lead: true, k: 'Browsers running', v: `${running.length}<small>of ${ENVIRONMENTS.length}</small>`, c: `${freePlaces} place free of ${MAX_ENVIRONMENTS}` },
    { k: 'Memory used now', v: `${totalMem} MB`, c: `${totalCpu.toFixed(1)}% CPU across running browsers` },
    { k: 'Accounts', v: '1 live', c: '1 reading only, 1 signed out, 1 stopped' },
    { k: 'Who is in a browser', v: '2 active', c: "Bot 2's turn · you're in Clinic browser" },
  ])}
  <section class="card"><div class="card-h"><h2>All environments</h2><span class="small muted">One operation at a time per browser · shared caps counted together</span></div><div class="card-b flush tight" style="overflow-x:auto">${table(
    [
      { t: 'Environment' },
      { t: 'Running & memory', cls: 'opt' },
      { t: 'Bots that use it', cls: 'opt' },
      { t: 'Accounts' },
      { t: 'Using it now', cls: 'opt' },
      { t: '', cls: 'num' },
    ],
    envRows,
  )}</div></section>
  <section class="set" id="new-environment">
    <div>
      <h2>New environment</h2>
      <p class="desc">An environment is one isolated browser running in the background on this machine, with its own saved sign-ins and daily caps. Nothing opens on your desktop.</p>
      <p class="desc">Give a bot its own environment to keep its accounts separate, or share one across bots so they take turns one action at a time. Each running browser uses about 280 to 320 MB of memory.</p>
    </div>
    <div class="panel">
      <div class="grid2">
        ${field('Environment name', 'Texas clinics browser')}
        <div class="field"><label>Place</label><span class="input muted" style="background:var(--raised)">Place ${ENVIRONMENTS.length + 1} of ${MAX_ENVIRONMENTS} free</span></div>
      </div>
      <div style="display:flex;justify-content:space-between;align-items:center;gap:12px;flex-wrap:wrap">
        <span class="small muted">Starts with no accounts; accept a network's terms and sign in next.</span>
        <button class="btn secondary">New environment</button>
      </div>
    </div>
  </section>
</div>`;
}

// Fleet: one environment (environment.html; architecture-fleet §16.3, §16.5, §16.9, §16.10; CO-125).
// Terms statement verified against LinkedIn's User Agreement (effective 3 November 2025, sections 3.4 and 8.2), read 2026-12-01.
function environmentBody() {
  const env = ENVIRONMENTS[0];
  const acc = env.accounts[0];
  const stoppedEnv = ENVIRONMENTS[1];
  const stoppedAcc = stoppedEnv.accounts[0];
  const readOnlyEnv = ENVIRONMENTS[2];
  const readOnlyAcc = readOnlyEnv.accounts[0];
  const signedOutEnv = ENVIRONMENTS[3];
  const signedOutAcc = signedOutEnv.accounts[0];

  const capRows = [
    ['Comments', 'comment', acc.today.comment, `${BOT_NAME}: ${BOT1_SOCIAL_TODAY.comments}, ${FLEET_BOTS_R6[1].name}: ${BOT2_SOCIAL_TODAY.comments}`],
    ['Connection requests', 'connect', acc.today.connect, `${BOT_NAME}: ${BOT1_SOCIAL_TODAY.connects}, ${FLEET_BOTS_R6[1].name}: ${BOT2_SOCIAL_TODAY.connects}`],
    ['Messages', 'message', acc.today.message, `${BOT_NAME}: ${BOT1_SOCIAL_TODAY.messages}, ${FLEET_BOTS_R6[1].name}: ${BOT2_SOCIAL_TODAY.messages}`],
  ].map(([label, action, used, split]) => {
    const todayCap = accountRampCap(action, acc.rampDayIdx);
    const fullCap = ACCOUNT_FULL_CAPS[action];
    return {
      cells: [
        `<div style="white-space:normal;padding-block:6px">${label}<span class="two" style="white-space:normal">${split}</span></div>`,
        `${used} <span class="muted">of ${todayCap}</span>${miniTrack(used, todayCap)}`,
        `<span class="muted">Ramp day ${acc.rampDayIdx + 1} of 14 · starts at 2, reaches ${fullCap} a day on 10 Dec</span>`,
      ],
    };
  });

  const stopReasonRows = Object.values(ACCOUNT_STOP_REASONS)
    .map((r) => `<div style="padding-block:8px;flex-direction:column;align-items:flex-start;gap:2px"><span class="small" style="font-weight:500">${esc(r.title)}</span><span class="small muted">${esc(r.what)}</span></div>`)
    .join('');

  return `
<p class="small muted" style="margin-bottom:8px"><a href="environments.html">Environments</a> / ${esc(env.name)}</p>
${titleRow(esc(env.name), `<b>Running since ${env.upSince} and shared by 2 bots.</b> LinkedIn is live on ramp day ${acc.rampDayIdx + 1} of 14; right now it is ${env.turn}.`, '<a class="btn outline" href="environment-view.html">Open browser view</a>')}
<div style="margin-top:20px" class="stack">
  ${kpis([
    { lead: true, k: 'Browser', v: 'Running', c: `up since ${env.upSince} · ${env.turn}` },
    { k: 'Memory and CPU', v: `${env.mem} MB<small>${env.cpu.toFixed(1)}%</small>`, c: `${env.netIn} MB in, ${env.netOut} MB out today` },
    { k: 'Bots sharing it', v: env.bots.length, c: `${BOT_NAME} and ${FLEET_BOTS_R6[1].name}` },
    { k: 'LinkedIn today', v: `${acc.today.comment + acc.today.connect + acc.today.message}<small>actions</small>`, c: `${acc.readsToday.search} of ${ACCOUNT_READ_LIMITS.search} searches, ${acc.readsToday.inbox} of ${ACCOUNT_READ_LIMITS.inbox} inbox checks` },
  ])}

  <section class="card">
    <div class="card-h" style="align-items:center;flex-wrap:wrap">
      <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
        <h2>${esc(acc.label)}</h2>
        ${accountStatePill(acc)}
        ${pill('Shared by 2 bots')}
      </div>
      <div class="actions">
        <a class="btn outline sm" href="environment-view.html">Sign in</a>
        <button class="btn outline sm">I've signed in</button>
      </div>
    </div>
    <div class="card-b" style="padding-bottom:12px">
      <dl class="kv">
        <dt>State</dt><dd>Live since ${esc(acc.liveAt)} <span class="small muted">("Go live" appears only while an account is in Reading only)</span></dd>
        <dt>Sign-in checked</dt><dd>${esc(acc.signedInAt)} <span class="small muted">checked in a fresh tab; Outreach reads only whether LinkedIn is signed in</span></dd>
        <dt>Terms accepted</dt><dd>${esc(acc.termsAcceptedAt)} <span class="small muted">recorded for this account</span></dd>
        <dt>Turn right now</dt><dd>${pill(env.turn, 'data')} <span class="small muted">${esc(env.turnNote)}</span></dd>
      </dl>
    </div>
    ${table([{ t: 'Today\'s actions' }, { t: 'Used today' }, { t: '14-day account ramp', cls: 'opt' }], capRows)}
    <div class="bar-actions"><span class="small muted">Reads today: ${acc.readsToday.search} of ${ACCOUNT_READ_LIMITS.search} post searches and ${acc.readsToday.inbox} of ${ACCOUNT_READ_LIMITS.inbox} inbox checks. From the inbox, each bot receives only people it holds in the contact register; your personal conversations stay unread by bots.</span></div>
  </section>

  <div>
    <section class="set">
      <div>
        <h2>Add a network</h2>
        <p class="desc">Adding a network creates an account in <b style="color:var(--text);font-weight:500">Signed out</b> state. You then sign in yourself through the browser view, run the sign-in check to start in <b style="color:var(--text);font-weight:500">Reading only</b>, and press <b style="color:var(--text);font-weight:500">Go live</b> only after you have seen what the bot reads.</p>
        <p class="desc">Outreach refuses to add the account unless you tick the acceptance box.</p>
      </div>
      <div class="panel">
        <div class="field" style="max-width:280px"><label>Network</label>${select('LinkedIn')}</div>
        <div style="background:var(--raised);border:1px solid var(--border);border-radius:var(--radius-control);padding:14px 16px;display:flex;flex-direction:column;gap:10px">
          <b style="font-weight:500">Platform terms and account risk</b>
          <p class="muted">LinkedIn's User Agreement (effective 3 November 2025, sections 3.4 and 8.2) forbids using bots, scripts or other automated software to access LinkedIn, scrape or copy posts and profiles, add contacts, comment on posts, or send messages. Using a LinkedIn account through Outreach breaks those terms, and LinkedIn may restrict, suspend or close the account.</p>
          <p class="muted">Outreach keeps daily limits low, sends nothing until you approve each item one by one, and stops the account at once on any sign-in prompt, verification check, warning or unrecognised page. That lowers the chance of restriction without removing it. Whether to use an account here is your decision. This is not legal advice.</p>
        </div>
        <label style="display:flex;align-items:flex-start;gap:10px;cursor:pointer">
          <span style="width:18px;height:18px;border:1.5px solid var(--control);border-radius:4px;background:var(--surface);flex:none;margin-top:1px"></span>
          <span><b style="font-weight:500">I accept this risk:</b> LinkedIn's terms forbid automated use, and this account may be restricted, suspended or closed.</span>
        </label>
        <div style="display:flex;justify-content:space-between;align-items:center;gap:12px;padding-top:8px;border-top:1px solid var(--rule);flex-wrap:wrap">
          <span class="small muted">The time you accept is recorded with this account. Adding is refused if the box is unticked.</span>
          <button class="btn secondary">Add network</button>
        </div>
      </div>
    </section>

    <section class="set">
      <div>
        <h2>Archive environment</h2>
        <p class="desc">Archiving stops this browser and frees its place for a new environment. An environment cannot be archived while any active bot uses it.</p>
      </div>
      <div class="panel" style="flex-direction:row;align-items:center;justify-content:space-between;gap:16px;flex-wrap:wrap">
        <div style="flex:1;min-width:240px">
          <b style="font-weight:500">${esc(env.name)} is in use by 2 active bots</b>
          <p class="small muted" style="margin-top:2px">Switch ${esc(BOT_NAME)} and ${esc(FLEET_BOTS_R6[1].name)} to another browser or None on their bot screens before archiving.</p>
        </div>
        <button class="btn outline" disabled style="opacity:0.45;cursor:not-allowed">Archive</button>
      </div>
    </section>
  </div>

  <div class="stack" style="margin-top:8px">
    <div class="rail-h">
      <h2 style="font-size:16px">Other account states and stop reasons on this screen</h2>
      <p class="small muted">Every move follows one order: Signed out, then Reading only (when "I've signed in" passes), then Live (when you press "Go live"), and Stopped on any check or warning, returning through Reading only.</p>
    </div>
    <div class="grid2">
      <section class="card">
        <div class="card-h" style="align-items:center;flex-wrap:wrap">
          <div style="display:flex;align-items:center;gap:8px"><h2>LinkedIn</h2>${accountStatePill(signedOutAcc)}</div>
          <div class="actions"><a class="btn outline sm" href="environment-view.html">Sign in</a><button class="btn outline sm">I've signed in</button></div>
        </div>
        <div class="card-b">
          <p class="muted">Terms accepted ${esc(signedOutAcc.termsAcceptedAt)} on ${esc(signedOutEnv.name)}. Neither reading nor sending runs yet. Open <b style="font-weight:500">Sign in</b>, sign in to LinkedIn yourself in the browser view, then press <b style="font-weight:500">I've signed in</b>.</p>
        </div>
      </section>
      <section class="card">
        <div class="card-h" style="align-items:center;flex-wrap:wrap">
          <div style="display:flex;align-items:center;gap:8px"><h2>LinkedIn</h2>${accountStatePill(readOnlyAcc)}</div>
          <div class="actions"><a class="btn outline sm" href="environment-view.html">Sign in</a><button class="btn outline sm">I've signed in</button><button class="btn primary sm">Go live</button></div>
        </div>
        <div class="card-b">
          <p class="muted">Sign-in checked ${esc(readOnlyAcc.signedInAt.toLowerCase())} on ${esc(readOnlyEnv.name)}. Bots may search posts and read the inbox so you can inspect what they find first, while comments, connection requests and messages stay off until you press <b style="font-weight:500">Go live</b>.</p>
        </div>
      </section>
    </div>

    <section class="card">
      <div class="card-h" style="align-items:center;flex-wrap:wrap">
        <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
          <h2>LinkedIn</h2>
          ${accountStatePill(stoppedAcc)}
          <span class="small muted">on ${esc(stoppedEnv.name)} · stopped ${esc(stoppedAcc.stoppedAt.toLowerCase())}</span>
        </div>
        <div class="actions">
          <a class="btn outline sm" href="environment-view.html">Sign in</a>
          <button class="btn outline sm">I've signed in</button>
        </div>
      </div>
      <div class="card-b" style="display:flex;flex-direction:column;gap:12px">
        <div class="notice" style="background:var(--pill-negative-bg);color:var(--pill-negative-ink);border-color:transparent;flex-direction:column;align-items:flex-start;gap:6px">
          <b style="font-weight:500">What happened: LinkedIn asked to sign in again at 10:48.</b>
          <span>When ${esc(FLEET_BOTS_R6[2].name)} opened LinkedIn to check for replies, LinkedIn showed a sign-in page instead of the feed. Outreach stopped this account at once for every bot using it, without retrying.</span>
        </div>
        <div>
          <p class="lbl" style="margin-bottom:6px">Two steps to bring this account back</p>
          <ol class="muted" style="padding-left:18px;display:flex;flex-direction:column;gap:4px">
            <li>Press <b style="color:var(--text);font-weight:500">Sign in</b> to open the browser view, and sign in to LinkedIn yourself (or complete any check LinkedIn asks for).</li>
            <li>Come back here and press <b style="color:var(--text);font-weight:500">I've signed in</b>. Outreach checks the session in a fresh tab and returns the account to <b style="color:var(--text);font-weight:500">Reading only</b>; pressing <b style="color:var(--text);font-weight:500">Go live</b> again is then a separate choice.</li>
          </ol>
        </div>
      </div>
      <div class="rows" style="border-top:1px solid var(--rule);background:var(--raised)">
        <div style="padding-block:8px"><span class="small muted"><b style="color:var(--text);font-weight:500">All stop reasons Outreach watches for:</b> any of these stops the account immediately.</span></div>
        ${stopReasonRows}
      </div>
    </section>

    <section class="card">
      <div class="card-h" style="align-items:center;flex-wrap:wrap">
        <div style="display:flex;align-items:center;gap:8px"><h2>Archive when no bot uses the environment</h2>${pill('Other state')}</div>
        <button class="btn outline sm danger">Archive</button>
      </div>
      <div class="card-b"><p class="muted">${esc(signedOutEnv.name)} is not used by any active bot, so <b style="font-weight:500">Archive</b> is enabled.</p></div>
    </section>
  </div>
</div>`;
}

// Fleet: remote browser view for signing in by hand (environment-view.html; architecture-fleet §16.6, §16.9; CO-128).
function environmentViewBody() {
  const env = ENVIRONMENTS[1];
  return `
<p class="small muted" style="margin-bottom:8px"><a href="environments.html">Environments</a> / <a href="environment.html">${esc(env.name)}</a> / Sign in to LinkedIn</p>
${titleRow(
  `Sign in to LinkedIn · ${esc(env.name)}`,
  '<b>Bots wait while this view is open, and your password goes only to the site.</b> Outreach passes this browser screen straight through and never sees, logs or stores what you type.',
  '<a class="btn primary" href="environment.html">Done</a>',
)}
<div style="margin-top:20px" class="stack">
  <section class="card">
    <div class="card-h" style="padding-bottom:12px;align-items:center;flex-wrap:wrap">
      <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
        ${pill("You're in the view", 'warn')}
        <span>Account: <b style="font-weight:500">LinkedIn</b> on <b style="font-weight:500">${esc(env.name)}</b></span>
        <span class="small muted">· ${esc(FLEET_BOTS_R6[2].name)} waits until you press Done</span>
      </div>
      <span class="small muted">After signing in on LinkedIn below, press Done, then press "I've signed in"</span>
    </div>
    <div style="border-top:1px solid var(--border);background:var(--raised);padding:16px">
      <div style="border:1px solid var(--control);border-radius:var(--radius-card);overflow:hidden;background:var(--surface);max-width:980px;margin:0 auto">
        <div style="display:flex;align-items:center;gap:10px;padding:8px 14px;background:var(--raised);border-bottom:1px solid var(--border);flex-wrap:wrap">
          <span style="display:inline-flex;gap:6px" aria-hidden="true"><span class="dot idle"></span><span class="dot idle"></span><span class="dot idle"></span></span>
          <span style="background:var(--surface);border:1px solid var(--border);border-radius:4px;padding:3px 10px" class="small">LinkedIn · Sign in</span>
          <span style="flex:1;min-width:200px;background:var(--surface);border:1px solid var(--border);border-radius:4px;padding:3px 10px" class="small muted">https://www.linkedin.com/login</span>
          <span class="small muted">Live browser screen</span>
        </div>
        <div style="padding:44px 20px 52px;background:var(--ground)">
          <div style="max-width:360px;margin:0 auto;background:var(--surface);border:1px solid var(--border);border-radius:var(--radius-card);padding:24px;display:flex;flex-direction:column;gap:14px">
            <div>
              <p style="font-size:18px;font-weight:500;letter-spacing:-0.01em">Sign in</p>
              <p class="small muted" style="margin-top:2px">Sign in to your LinkedIn account inside ${esc(env.name)}</p>
            </div>
            <div class="field">
              <label class="small">Email or phone</label>
              <span class="input">sam.rivera@example.com</span>
            </div>
            <div class="field">
              <label class="small">Password</label>
              <span class="input" style="display:flex;justify-content:space-between;align-items:center"><span>••••••••••••••</span><span class="small muted">Typed straight into LinkedIn</span></span>
            </div>
            <span style="display:flex;align-items:center;justify-content:center;height:38px;border-radius:999px;background:var(--data);color:#ffffff;font-weight:500">Sign in</span>
          </div>
        </div>
      </div>
    </div>
    <div class="bar-actions">
      <span class="small muted">Closing this page or pressing Done releases your hold on ${esc(env.name)} so bots can take turns again.</span>
      <span class="spacer"></span>
      <a class="btn outline" href="environment.html">Done, back to ${esc(env.name)}</a>
    </div>
  </section>

  <section class="card">
    <div class="card-h" style="align-items:center;flex-wrap:wrap">
      <div style="display:flex;align-items:center;gap:8px"><h2>When the browser is not running</h2>${pill('Other state')}</div>
      <a class="btn outline sm" href="environments.html">Back to Environments</a>
    </div>
    <div class="card-b"><p class="empty">This browser is stopped.</p></div>
  </section>
</div>`;
}

// ------------------------------------------------------------------ R7: Improvement tools (architecture-fleet §17; CO-131)
const SETTLE_DAYS = 14;
const MIN_COUNTED = 100;
const MIN_POSITIVE = 10;
const SHOW_RATE_FROM = 20;
const MIN_DECIDED = 20;
const QUIET_DAYS = 28;
const WILSON_Z = 1.959963984540054; // 95% two-sided normal quantile

function rangeOf(count, of) {
  assert.ok(count >= 0 && of >= 0 && count <= of, `invalid range ${count}/${of}`);
  if (of === 0) return { count, of, low: 0, high: 1 };
  const p = count / of;
  const z2 = WILSON_Z * WILSON_Z;
  const denom = 1 + z2 / of;
  const centre = (p + z2 / (2 * of)) / denom;
  const half = (WILSON_Z * Math.sqrt((p * (1 - p)) / of + z2 / (4 * of * of))) / denom;
  return { count, of, low: Math.max(0, centre - half), high: Math.min(1, centre + half) };
}

function rangeWords(r) {
  if (r.of < SHOW_RATE_FROM) return `${n(r.count)} of ${n(r.of)}: too few to say`;
  return `${Math.round((r.count / r.of) * 100)} per 100 (likely ${Math.round(r.low * 100)} to ${Math.round(r.high * 100)})`;
}

function rateWithCount(count, of, noun = '') {
  const r = rangeOf(count, of);
  if (of < SHOW_RATE_FROM) return `${n(count)} of ${n(of)}${noun ? ` ${noun}` : ''}: too few to say`;
  const per100 = Math.round((count / of) * 100);
  const low100 = Math.round(r.low * 100);
  const high100 = Math.round(r.high * 100);
  return `${per100}${noun ? ` ${noun}` : ''} per 100 (likely ${low100} to ${high100}, ${n(count)} of ${n(of)})`;
}

function rateCell(count, of, { bar = false, maxPer100 = 25 } = {}) {
  if (of < SHOW_RATE_FROM) {
    return `<div style="padding-block:6px"><span class="muted">${n(count)} of ${n(of)}:</span><span class="two">too few to say</span></div>`;
  }
  const r = rangeOf(count, of);
  const per100 = Math.round((count / of) * 100);
  const low100 = Math.round(r.low * 100);
  const high100 = Math.round(r.high * 100);
  const barHtml = bar
    ? `<span class="track" style="display:block;width:76px;height:6px;margin-top:4px"><i style="width:${Math.min((per100 / maxPer100) * 100, 100)}%"></i></span>`
    : '';
  return `<div style="padding-block:6px"><span>${per100} per 100</span><span class="two">likely ${low100} to ${high100}</span><span class="two">${n(count)} of ${n(of)}</span>${barHtml}</div>`;
}

// architecture-fleet §17.2: Compare judges two or more arms on positive replies per 100, first match wins.
function compareArms(arms) {
  const missingParts = [];
  for (const a of arms) {
    if (a.counted < MIN_COUNTED) {
      missingParts.push(`"${a.name}" has ${n(a.counted)} of the ${MIN_COUNTED} counted contacts needed`);
    }
  }
  const totalPos = sum(arms, 'positive');
  if (totalPos < MIN_POSITIVE) {
    missingParts.push(`together they have ${totalPos} of the ${MIN_POSITIVE} positive replies needed`);
  }
  if (missingParts.length > 0) {
    return {
      state: 'too_early',
      better: -1,
      worse: -1,
      words: `Too early to compare: ${missingParts.join('; ')}.`,
    };
  }
  let bestIdx = 0;
  let worstIdx = 0;
  for (let i = 1; i < arms.length; i++) {
    if (arms[i].positive / arms[i].counted > arms[bestIdx].positive / arms[bestIdx].counted) bestIdx = i;
    if (arms[i].positive / arms[i].counted < arms[worstIdx].positive / arms[worstIdx].counted) worstIdx = i;
  }
  const best = arms[bestIdx];
  const worst = arms[worstIdx];
  const bestPos = rangeOf(best.positive, best.counted);
  const worstPos = rangeOf(worst.positive, worst.counted);
  if (bestPos.low <= worstPos.high) {
    return {
      state: 'no_clear_difference',
      better: -1,
      worse: -1,
      words: `No clear difference: "${best.name}" is at ${rateWithCount(best.positive, best.counted, 'positive replies')} and "${worst.name}" is at ${rateWithCount(worst.positive, worst.counted)}. Their likely ranges overlap, so the gap could be chance.`,
    };
  }
  const bestStop = rangeOf(best.stops, best.counted);
  const worstStop = rangeOf(worst.stops, worst.counted);
  if (bestStop.low > worstStop.high) {
    return {
      state: 'mixed',
      better: -1,
      worse: -1,
      words: `Mixed: "${best.name}" got more positive replies (${rateWithCount(best.positive, best.counted)}) than "${worst.name}" (${rateWithCount(worst.positive, worst.counted)}), and more people asked to stop (${rateWithCount(best.stops, best.counted, 'stop requests')} against ${rateWithCount(worst.stops, worst.counted)}).`,
    };
  }
  return {
    state: 'clear',
    better: bestIdx,
    worse: worstIdx,
    words: `Clear difference: "${best.name}" outperformed "${worst.name}" — ${rateWithCount(best.positive, best.counted, 'positive replies')} against ${rateWithCount(worst.positive, worst.counted)}, with stop requests at ${rangeWords(bestStop)} and ${rangeWords(worstStop)}.`,
  };
}

assert.equal(rangeWords(rangeOf(10, 160)), '6 per 100 (likely 3 to 11)');
assert.equal(rangeWords(rangeOf(2, 14)), '2 of 14: too few to say');

// Sample 90-day R7 dataset: six campaigns across Email and LinkedIn, internally cross-checked across all four R7 screens.
const R7_CAMPAIGNS = [
  {
    id: 1,
    name: 'Austin clinics',
    where: 'Dentists, physios and vets · Austin, US',
    href: 'campaign.html',
    channel: 'Email',
    status: 'Active',
    trust: 'Review all',
    activeAngles: 2,
    enrolled: 312,
    contacted: 288,
    counted: 254,
    replied: 32,
    positive: 18,
    stops: 4,
    costCents: 940,
  },
  {
    id: 2,
    name: 'Austin home services',
    where: 'Roofers, plumbers and HVAC · Austin, US',
    href: 'campaign-trusted.html',
    channel: 'Email',
    status: 'Active',
    trust: 'Trusted',
    activeAngles: 2,
    enrolled: 268,
    contacted: 249,
    counted: 220,
    replied: 22,
    positive: 10,
    stops: 5,
    costCents: 785,
  },
  {
    id: 3,
    name: 'Dallas dental & ortho',
    where: 'Dental and orthodontic practices · Dallas, US',
    href: 'campaign.html',
    channel: 'Email',
    status: 'Active',
    trust: 'Review all',
    activeAngles: 2,
    enrolled: 284,
    contacted: 271,
    counted: 255,
    replied: 34,
    positive: 17,
    stops: 15,
    costCents: 860,
  },
  {
    id: 4,
    name: 'Round Rock clinics',
    where: 'Family clinics and opticians · Round Rock, US',
    href: 'campaign.html',
    channel: 'Email',
    status: 'Active',
    trust: 'Review all',
    activeAngles: 1,
    enrolled: 142,
    contacted: 131,
    counted: 118,
    replied: 14,
    positive: 6,
    stops: 2,
    costCents: 410,
  },
  {
    id: 5,
    name: 'Austin clinic owners on LinkedIn',
    where: 'Posts asking about mobile booking · US',
    href: 'campaign.html',
    channel: 'LinkedIn',
    status: 'Active',
    trust: 'Always reviewed',
    activeAngles: 2,
    enrolled: 52,
    contacted: 46,
    counted: 38,
    replied: 9,
    positive: 5,
    stops: 0,
    costCents: 215,
  },
  {
    id: 6,
    name: 'Toronto clinics',
    where: 'Published addresses only · Toronto, Canada',
    href: 'campaign.html',
    channel: 'Email',
    status: 'Paused',
    trust: 'Review all',
    activeAngles: 2,
    enrolled: 19,
    contacted: 16,
    counted: 14,
    replied: 2,
    positive: 0,
    stops: 0,
    costCents: 64,
  },
];

for (const c of R7_CAMPAIGNS) {
  assert.ok(c.enrolled >= c.contacted && c.contacted >= c.counted);
}
assert.ok(R7_CAMPAIGNS.some((c) => c.counted < SHOW_RATE_FROM));
assert.ok(R7_CAMPAIGNS.some((c) => c.positive === 0));

const VERDICT_UI = {
  too_early: ['Too early', ''],
  no_clear_difference: ['No clear difference', ''],
  mixed: ['Mixed', 'warn'],
  clear: ['Clear difference', 'pos'],
};

const RUNNING_EXPERIMENTS = [
  {
    id: 11,
    campaign: R7_CAMPAIGNS[0],
    startedAt: 'Mon 14 Sep',
    daysToGo: 0,
    enrolled14d: [24, 22],
    arms: [
      { name: 'Lead with the phone layout', brief: 'Open with what the booking page looks like on a phone.', enrolled: 162, contacted: 151, counted: 138, replied: 24, positive: 16, stops: 2 },
      { name: 'Lead with footer year', brief: 'Open with the outdated copyright year in the site footer.', enrolled: 150, contacted: 137, counted: 116, replied: 8, positive: 2, stops: 2 },
    ],
    suggestionHref: 'suggestions.html',
  },
  {
    id: 12,
    campaign: R7_CAMPAIGNS[1],
    startedAt: 'Mon 28 Sep',
    daysToGo: 0,
    enrolled14d: [20, 19],
    arms: [
      { name: 'Lead with the broken quote form', brief: 'Open with a quote form or button on the site that fails.', enrolled: 136, contacted: 126, counted: 112, replied: 12, positive: 6, stops: 2 },
      { name: 'Lead with page speed', brief: 'Open with how long the home page takes to load on mobile data.', enrolled: 132, contacted: 123, counted: 108, replied: 10, positive: 4, stops: 3 },
    ],
  },
  {
    id: 13,
    campaign: R7_CAMPAIGNS[2],
    startedAt: 'Mon 7 Sep',
    daysToGo: 0,
    enrolled14d: [18, 18],
    arms: [
      { name: 'Direct rebuild price in opener', brief: 'Quote the $1,500 to $4,000 rebuild range in the first email.', enrolled: 144, contacted: 138, counted: 130, replied: 25, positive: 15, stops: 14 },
      { name: 'Ask before sending walkthrough', brief: 'Describe the phone problem and ask before sending a recording or price.', enrolled: 140, contacted: 133, counted: 125, replied: 9, positive: 2, stops: 1 },
    ],
  },
  {
    id: 14,
    campaign: R7_CAMPAIGNS[4],
    startedAt: 'Mon 26 Oct',
    daysToGo: 21,
    daysWords: 'About 3 more weeks at this pace (21 days, including 14 days for replies to arrive)',
    enrolled14d: [9, 8],
    arms: [
      { name: 'Answer with the Bluebird case note', brief: 'Describe how keeping the existing scheduler fixed mobile booking.', enrolled: 28, contacted: 25, counted: 21, replied: 5, positive: 3, stops: 0 },
      { name: 'Offer a two-minute phone walkthrough', brief: 'Offer to record what happens on a narrow screen.', enrolled: 24, contacted: 21, counted: 17, replied: 4, positive: 2, stops: 0 },
    ],
  },
  {
    id: 15,
    campaign: R7_CAMPAIGNS[5],
    startedAt: 'Mon 2 Nov',
    daysToGo: -1,
    daysWords: 'No new leads in the last two weeks (campaign is paused, so days to go cannot be estimated)',
    enrolled14d: [0, 0],
    arms: [
      { name: 'Lead with the phone layout', brief: 'Open with what the site looks like on a phone.', enrolled: 10, contacted: 9, counted: 8, replied: 1, positive: 0, stops: 0 },
      { name: 'Lead with page speed', brief: 'Open with how long the page takes to load.', enrolled: 9, contacted: 7, counted: 6, replied: 1, positive: 0, stops: 0 },
    ],
  },
];

const ENDED_EXPERIMENTS = [
  {
    id: 7,
    campaignName: 'Austin clinics',
    startedAt: 'Fri 24 Jul',
    endedAt: 'Mon 14 Sep',
    endReason: 'Angles changed',
    endNote: 'Ended when "Generic studio introduction" was retired and "Lead with footer year" was added.',
    arms: [
      { name: 'Lead with the phone layout', enrolled: 128, contacted: 120, counted: 114, replied: 21, positive: 14, stops: 1 },
      { name: 'Generic studio introduction', enrolled: 122, contacted: 115, counted: 109, replied: 6, positive: 1, stops: 3 },
    ],
  },
  {
    id: 8,
    campaignName: 'Austin home services',
    startedAt: 'Mon 10 Aug',
    endedAt: 'Mon 28 Sep',
    endReason: 'Angles changed',
    endNote: 'Ended when you replaced both opening angles on the campaign page before either reached 100 counted contacts.',
    arms: [
      { name: 'Lead with missing HTTPS', enrolled: 71, contacted: 66, counted: 64, replied: 6, positive: 3, stops: 1 },
      { name: 'Lead with slow mobile load', enrolled: 68, contacted: 62, counted: 59, replied: 5, positive: 2, stops: 1 },
    ],
  },
];

for (const ex of RUNNING_EXPERIMENTS) {
  assert.equal(sum(ex.arms, 'enrolled'), ex.campaign.enrolled, ex.campaign.name);
  assert.equal(sum(ex.arms, 'contacted'), ex.campaign.contacted, ex.campaign.name);
  assert.equal(sum(ex.arms, 'counted'), ex.campaign.counted, ex.campaign.name);
  assert.equal(sum(ex.arms, 'replied'), ex.campaign.replied, ex.campaign.name);
  assert.equal(sum(ex.arms, 'positive'), ex.campaign.positive, ex.campaign.name);
  assert.equal(sum(ex.arms, 'stops'), ex.campaign.stops, ex.campaign.name);
  ex.verdict = compareArms(ex.arms);
}
for (const ex of ENDED_EXPERIMENTS) {
  ex.verdict = compareArms(ex.arms);
}
assert.equal(RUNNING_EXPERIMENTS[0].verdict.state, 'clear');
assert.equal(RUNNING_EXPERIMENTS[1].verdict.state, 'no_clear_difference');
assert.equal(RUNNING_EXPERIMENTS[2].verdict.state, 'mixed');
assert.equal(RUNNING_EXPERIMENTS[3].verdict.state, 'too_early');
assert.equal(RUNNING_EXPERIMENTS[4].verdict.state, 'too_early');
assert.deepEqual(
  new Set(RUNNING_EXPERIMENTS.map((e) => e.verdict.state)),
  new Set(Object.keys(VERDICT_UI)),
);

// Draft quality (30-day window; architecture-fleet §17.2, §17.4; CO-136).
const QUALITY_ROWS = [
  { kind: 'Email sequences', prompt: 'Sequence writer, version 2', unchanged: 46, edited: 14, rejected: 4, trusted: 52, trustNote: 'on Austin home services' },
  { kind: 'Email sequences', prompt: 'Sequence writer, version 1', unchanged: 18, edited: 11, rejected: 6, trusted: 0, trustNote: 'none trusted' },
  { kind: 'Email replies', prompt: 'Reply writer, version 1', unchanged: 16, edited: 5, rejected: 1, trusted: 0, trustNote: 'always waits for you' },
  { kind: 'Weekly social posts', prompt: 'Weekly post writer, version 1', unchanged: 14, edited: 4, rejected: 2, trusted: 0, trustNote: 'always waits for you' },
  { kind: 'LinkedIn actions', prompt: 'Social writer, version 1', unchanged: 11, edited: 3, rejected: 1, trusted: 0, trustNote: 'always waits for you' },
];
for (const q of QUALITY_ROWS) {
  q.decided = q.unchanged + q.edited + q.rejected;
}
assert.ok(QUALITY_ROWS.some((q) => q.decided < SHOW_RATE_FROM));

const REJECTION_REASONS = [
  { text: 'sounded too much like a template', count: 5 },
  { text: 'opening was too long for a cold email', count: 3 },
  { text: 'pointed to a minor issue when booking was fine', count: 2 },
  { text: 'mentioned speed on a site that loaded fast for me', count: 2 },
  { text: "too close to tuesday's post", count: 1 },
  { text: 'asked for a call before showing what was broken', count: 1 },
];
assert.equal(sum(REJECTION_REASONS, 'count'), sum(QUALITY_ROWS, 'rejected'));

const QUALITY_CHECKS = { factChecked: 84, factPassed: 79, missingFacts: 7 };

const STEP_EDITS = [
  {
    campaign: 'Austin clinics',
    decided: 36,
    steps: [
      { stepNo: 1, day: 0, edited: 15 },
      { stepNo: 2, day: 4, edited: 5 },
      { stepNo: 3, day: 10, edited: 1 },
    ],
  },
  {
    campaign: 'Austin home services',
    decided: 24,
    steps: [
      { stepNo: 1, day: 0, edited: 4 },
      { stepNo: 2, day: 4, edited: 2 },
      { stepNo: 3, day: 10, edited: 0 },
    ],
  },
  {
    campaign: 'Dallas dental & ortho',
    decided: 30,
    steps: [
      { stepNo: 1, day: 0, edited: 6 },
      { stepNo: 2, day: 4, edited: 3 },
      { stepNo: 3, day: 10, edited: 1 },
    ],
  },
  {
    campaign: 'Toronto clinics',
    decided: 9,
    steps: [
      { stepNo: 1, day: 0, edited: 2 },
      { stepNo: 2, day: 4, edited: 1 },
      { stepNo: 3, day: 10, edited: 0 },
    ],
  },
];

// Weekly review and suggestions (architecture-fleet §17.4–§17.6; CO-138, CO-141, CO-142).
const SUGGESTION_STATUS_UI = {
  open: ['Open', 'data'],
  applied: ['Applied', 'pos'],
  dismissed: ['Dismissed', ''],
  stale: ['Stale', 'warn'],
};

const SUGGESTION_KIND_UI = {
  retire_variant: 'Stop using an angle',
  rewrite_step: "Rewrite a step's brief",
  try_variant: 'Try a second angle',
};

const WEEKLY_REVIEW = {
  weekLabel: 'Mon 23 Nov to Sun 29 Nov',
  writtenAt: 'Mon 30 Nov, 08:05',
  campaigns: [
    {
      name: 'Austin clinics',
      activity: { firstContacts: 26, replies: 5, positive: 3, stops: 0 },
      recent: { name: 'Recent 28 days', counted: 114, positive: 15, stops: 1 },
      earlier: { name: 'Earlier 28 days', counted: 108, positive: 3, stops: 2 },
    },
    {
      name: 'Austin home services',
      activity: { firstContacts: 24, replies: 3, positive: 1, stops: 1 },
      recent: { name: 'Recent 28 days', counted: 104, positive: 6, stops: 2 },
      earlier: { name: 'Earlier 28 days', counted: 102, positive: 4, stops: 2 },
    },
    {
      name: 'Dallas dental & ortho',
      activity: { firstContacts: 21, replies: 4, positive: 1, stops: 2 },
      recent: { name: 'Recent 28 days', counted: 105, positive: 2, stops: 6 },
      earlier: { name: 'Earlier 28 days', counted: 108, positive: 13, stops: 5 },
    },
    {
      name: 'Round Rock clinics',
      activity: { firstContacts: 14, replies: 2, positive: 1, stops: 0 },
      recent: { name: 'Recent 28 days', counted: 64, positive: 4, stops: 1 },
      earlier: { name: 'Earlier 28 days', counted: 54, positive: 2, stops: 1 },
    },
    {
      name: 'Austin clinic owners on LinkedIn',
      activity: { firstContacts: 9, replies: 2, positive: 1, stops: 0 },
      recent: { name: 'Recent 28 days', counted: 38, positive: 5, stops: 0 },
      earlier: { name: 'Earlier 28 days', counted: 0, positive: 0, stops: 0 },
    },
    {
      name: 'Toronto clinics',
      activity: { firstContacts: 0, replies: 0, positive: 0, stops: 0 },
      recent: { name: 'Recent 28 days', counted: 6, positive: 0, stops: 0 },
      earlier: { name: 'Earlier 28 days', counted: 8, positive: 0, stops: 0 },
    },
  ],
  quality: [
    { kind: 'Email sequences', prompt: 'Sequence writer, version 2', unchanged: 16, edited: 7, rejected: 2, trusted: 18 },
    { kind: 'Email replies', prompt: 'Reply writer, version 1', unchanged: 5, edited: 2, rejected: 0, trusted: 0 },
    { kind: 'Weekly social posts', prompt: 'Weekly post writer, version 1', unchanged: 4, edited: 1, rejected: 0, trusted: 0 },
    { kind: 'LinkedIn actions', prompt: 'Social writer, version 1', unchanged: 4, edited: 2, rejected: 1, trusted: 0 },
  ],
  notes: [
    'Dallas dental & ortho had a mixed experiment result: "Direct rebuild price in opener" brought more positive replies and also clearly more stop requests, so the bot did not suggest retiring the other angle.',
    'Skipped rewriting Step 2 on Austin home services: the writer reported a missing fact (typical turnaround time for an HTTPS-only fix) that is not on your profile or brief.',
    'Skipped proposing a second angle for a fourth campaign after two model-written suggestions reached the $1.00 daily model budget; nothing else waited on it.',
  ],
};

for (const cw of WEEKLY_REVIEW.campaigns) {
  cw.trend = compareArms([cw.recent, cw.earlier]);
}
assert.equal(WEEKLY_REVIEW.campaigns[0].trend.state, 'clear');
assert.equal(WEEKLY_REVIEW.campaigns[0].trend.better, 0); // Improved
assert.equal(WEEKLY_REVIEW.campaigns[1].trend.state, 'no_clear_difference');
assert.equal(WEEKLY_REVIEW.campaigns[2].trend.state, 'clear');
assert.equal(WEEKLY_REVIEW.campaigns[2].trend.better, 1); // Declined
assert.equal(WEEKLY_REVIEW.campaigns[3].trend.state, 'too_early');

function trendSummary(cw) {
  const { recent, earlier, trend } = cw;
  if (trend.state === 'clear' && trend.better === 0) {
    return {
      badge: pill('Improved', 'pos'),
      words: `${rateWithCount(recent.positive, recent.counted, 'positive replies')} in the recent 28 days, up from ${rateWithCount(earlier.positive, earlier.counted)} in the 28 days before.`,
    };
  }
  if (trend.state === 'clear' && trend.better === 1) {
    return {
      badge: pill('Declined', 'neg'),
      words: `${rateWithCount(recent.positive, recent.counted, 'positive replies')} in the recent 28 days, down from ${rateWithCount(earlier.positive, earlier.counted)} in the 28 days before.`,
    };
  }
  if (trend.state === 'no_clear_difference') {
    return {
      badge: pill('No clear difference'),
      words: `${rateWithCount(recent.positive, recent.counted)} recent against ${rateWithCount(earlier.positive, earlier.counted)} earlier; ranges overlap.`,
    };
  }
  return {
    badge: pill('Too early'),
    words: `Recent window has ${n(recent.counted)} of ${MIN_COUNTED} counted contacts needed (${n(earlier.counted)} earlier), so it is too early to call a trend.`,
  };
}

const OPEN_SUGGESTIONS = [
  {
    id: 31,
    kind: 'retire_variant',
    status: 'open',
    campaign: 'Austin clinics',
    campaignHref: 'campaign.html',
    through: 'Updates strategy version 4 as your edit and approves version 5',
    createdAt: 'Mon 30 Nov, 08:05',
    window: 'Leads enrolled Mon 14 Sep to Mon 30 Nov (counted contacts at least 14 days old)',
    retireName: 'Lead with footer year',
    keepName: 'Lead with the phone layout',
    arms: RUNNING_EXPERIMENTS[0].arms,
    verdict: RUNNING_EXPERIMENTS[0].verdict,
  },
  {
    id: 32,
    kind: 'rewrite_step',
    status: 'open',
    campaign: 'Austin clinics',
    campaignHref: 'campaign.html',
    through: 'Updates strategy version 4 as your edit and approves version 5',
    createdAt: 'Mon 30 Nov, 08:05',
    window: '36 sequences decided by you from Mon 2 Nov to Mon 30 Nov (28 days)',
    stepNo: 1,
    stepDay: 0,
    beforeBrief: 'One specific problem found on their site, why it costs them customers, and a one-line offer. Under 90 words.',
    newBrief: 'Name the one phone-booking or intake-form problem visible on their site in the first sentence, skip general praise, and offer a two-minute screen recording before mentioning a full rebuild. Under 70 words.',
    stepEdit: { decided: 36, edited: 15 },
    reasons: [
      { text: 'sounded too much like a template', count: 4 },
      { text: 'opening was too long for a cold email', count: 3 },
      { text: 'pointed to a minor issue when booking was fine', count: 2 },
    ],
  },
  {
    id: 33,
    kind: 'try_variant',
    status: 'open',
    campaign: 'Round Rock clinics',
    campaignHref: 'campaign.html',
    through: 'Saves Round Rock clinics with two active angles; the next hourly check starts an experiment',
    createdAt: 'Mon 30 Nov, 08:05',
    window: 'Leads enrolled Wed 2 Sep to Mon 30 Nov (90 days; no experiment in the last 28 days)',
    currentName: 'Lead with the phone layout',
    currentBrief: 'Open with what the site looks like on a phone.',
    newName: 'Offer a two-minute booking walkthrough',
    newBrief: 'Point to the exact step where a phone visitor gets stuck booking an appointment, and offer a short two-minute video walkthrough with no obligation.',
    arm: { counted: 118, replied: 14, positive: 6, stops: 2 },
    reasons: [
      { text: 'sounded too much like a template', count: 2 },
      { text: 'asked for a call before showing what was broken', count: 1 },
    ],
  },
];

const PAST_SUGGESTIONS = [
  {
    id: 28,
    kind: 'rewrite_step',
    status: 'stale',
    campaign: 'Austin home services',
    what: 'Rewrite Step 1 (Day 0) brief',
    createdAt: 'Mon 23 Nov',
    decidedAt: 'Tue 1 Dec, 14:20',
    outcome: 'This campaign changed after the suggestion was made, so it wasn\'t applied. You edited Step 1 on the campaign page on Mon 30 Nov.',
  },
  {
    id: 24,
    kind: 'retire_variant',
    status: 'applied',
    campaign: 'Austin clinics',
    what: 'Stop using angle "Generic studio introduction" (kept "Lead with the phone layout")',
    createdAt: 'Mon 14 Sep',
    decidedAt: 'Tue 15 Sep, 09:12',
    outcome: 'Applied through strategy · returned Austin clinics to review all; 14 of 114 positive (12 per 100, likely 7 to 20) vs 1 of 109 (1 per 100, likely 0 to 5).',
  },
  {
    id: 25,
    kind: 'rewrite_step',
    status: 'dismissed',
    campaign: 'Dallas dental & ortho',
    what: 'Rewrite Step 2 (Day 4) brief',
    createdAt: 'Mon 16 Nov',
    decidedAt: 'Wed 18 Nov, 10:05',
    outcome: `Dismissed by you · same suggestion is held back for ${QUIET_DAYS} days (until Wed 16 Dec).`,
  },
];

assert.deepEqual(
  new Set(OPEN_SUGGESTIONS.map((s) => s.kind)),
  new Set(Object.keys(SUGGESTION_KIND_UI)),
);
assert.deepEqual(
  new Set([...OPEN_SUGGESTIONS, ...PAST_SUGGESTIONS].map((s) => s.status)),
  new Set(Object.keys(SUGGESTION_STATUS_UI)),
);
assert.ok(OPEN_SUGGESTIONS[1].stepEdit.decided >= MIN_DECIDED);
assert.ok(OPEN_SUGGESTIONS[1].stepEdit.edited * 3 >= OPEN_SUGGESTIONS[1].stepEdit.decided);
assert.ok(OPEN_SUGGESTIONS[2].arm.counted >= MIN_COUNTED);

const NAV_R7 = [
  ['overview', 'Overview', 'overview.html'],
  ['approvals', 'Approvals', 'approvals.html', waiting + SOCIAL_APPROVALS.length],
  ['posts', 'Posts', 'posts.html', POSTS_PER_WEEK],
  ['inbox', 'Inbox', 'inbox.html', approvals.replies],
  ['leads', 'Leads', 'leads.html'],
  ['campaigns', 'Campaigns', 'campaigns.html'],
  ['suggestions', 'Suggestions', 'suggestions.html', OPEN_SUGGESTIONS.length],
  ['experiments', 'Experiments', 'experiments.html'],
  ['quality', 'Quality', 'quality.html'],
];

const botSideR7 = (current) => `
    <a class="brand" href="fleet.html">${mark()}<b>Outreach</b></a>
    <p class="scope small muted">${esc(BOT_NAME)}</p>
    <nav class="nav" aria-label="Fleet" style="margin-bottom:12px">${navLink(current)(['fleet', 'All bots', 'fleet.html'])}</nav>
    <nav class="nav" aria-label="Main">${NAV_R7.map(navLink(current)).join('')}</nav>
    <p class="nav-label">The bot</p>
    <nav class="nav" aria-label="The bot">${NAV_BOT_R4.map(navLink(current)).join('')}</nav>
    <div class="side-foot">
      <nav class="nav" aria-label="Settings">${navLink(current)(['settings', 'Settings', 'settings.html'])}</nav>
      <p class="status-row small muted"><span class="dot"></span>Running since 08:02</p>
    </div>`;

// 1. campaigns.html (GET /campaigns; architecture-fleet §17.2, §17.5; CO-131, CO-135)
function campaignsCompareBody() {
  const totalEnrolled = sum(R7_CAMPAIGNS, 'enrolled');
  const totalContacted = sum(R7_CAMPAIGNS, 'contacted');
  const totalCounted = sum(R7_CAMPAIGNS, 'counted');
  const totalWaiting = totalContacted - totalCounted;
  const totalPositive = sum(R7_CAMPAIGNS, 'positive');
  const totalCost = sum(R7_CAMPAIGNS, 'costCents');

  const rows = R7_CAMPAIGNS.map((c) => {
    const waitingReplies = c.contacted - c.counted;
    const statusBadge = c.status === 'Active' ? pill('Active', 'pos') : pill(c.status);
    const perPos = c.positive > 0
      ? `<span class="money">${money(Math.round(c.costCents / c.positive))}</span><span class="two">${c.positive} positive</span>`
      : '<span class="muted">–</span><span class="two">0 positive yet</span>';
    const mobileSummary = c.counted >= SHOW_RATE_FROM
      ? `${c.channel} · ${c.status} · ${c.counted} counted (${waitingReplies} waiting) · ${rangeWords(rangeOf(c.positive, c.counted))} positive · ${money(c.costCents)}`
      : `${c.channel} · ${c.status} · ${c.positive} of ${c.counted}: too few to say (${waitingReplies} waiting) · ${money(c.costCents)}`;
    return {
      cells: [
        `<div style="white-space:normal;min-width:176px;max-width:210px;padding-block:8px"><a href="${c.href}">${esc(c.name)}</a><span class="two" style="white-space:normal">${esc(c.where)}</span><span class="m-sub">${esc(mobileSummary)}</span></div>`,
        esc(c.channel),
        statusBadge,
        n(c.enrolled),
        `${n(c.contacted)}<span class="two">${n(waitingReplies)} waiting</span>`,
        n(c.counted),
        rateCell(c.replied, c.counted),
        rateCell(c.positive, c.counted, { bar: true, maxPer100: 15 }),
        rateCell(c.stops, c.counted),
        `<span class="money">${money(c.costCents)}</span>`,
        perPos,
      ],
    };
  });

  return `
${titleRow(
  'Campaigns',
  `<b>${R7_CAMPAIGNS.length} campaigns compared side by side, last 90 days.</b> ${n(totalCounted)} leads have had at least two weeks for replies to arrive; ${n(totalWaiting)} contacted more recently are still waiting.`,
  '<a class="btn outline" href="campaign.html">New LinkedIn campaign</a><a class="btn primary" href="campaign.html">New campaign</a>',
)}
<div class="scope-row">${seg(['30 days', '90 days', 'All'], '90 days')}<span class="stamp">Leads enrolled in the window · Updated ${NOW}</span></div>
<div class="stack">
  ${kpis([
    { lead: true, k: 'Counted leads, 90 days', v: n(totalCounted), c: `contacted at least ${SETTLE_DAYS} days ago (${n(totalWaiting)} still waiting)` },
    { k: 'Enrolled in window', v: n(totalEnrolled), c: `${n(totalContacted)} contacted across ${R7_CAMPAIGNS.length} campaigns` },
    { k: 'Positive replies (counted)', v: n(totalPositive), c: `across Email and LinkedIn campaigns` },
    { money: true, k: 'Model cost, 90 days', v: money(totalCost), c: 'scoring, evidence, drafting and checks' },
  ])}
  <section class="card">
    <div class="card-h">
      <h2>Side-by-side comparison</h2>
      <span class="small muted">Campaigns reach different audiences and channels, so none is named the winner</span>
    </div>
    <div class="card-b flush tight" style="overflow-x:auto">
      ${table(
        [
          { t: 'Campaign' },
          { t: 'Channel', cls: 'opt' },
          { t: 'Status' },
          { t: 'Enrolled', cls: 'num opt' },
          { t: 'Contacted', cls: 'num opt' },
          { t: 'Counted', cls: 'num' },
          { t: 'Replies / 100', cls: 'opt' },
          { t: 'Positive / 100' },
          { t: 'Stop requests / 100', cls: 'opt' },
          { t: 'Model cost', cls: 'num opt' },
          { t: 'Cost / positive', cls: 'num' },
        ],
        rows,
      )}
    </div>
    <div class="bar-actions" style="flex-direction:column;align-items:flex-start;gap:4px">
      <span class="small"><b style="font-weight:500">What "counted" means:</b> a contacted lead is counted once its first message was sent at least ${SETTLE_DAYS} days ago (the 10-day sequence plus 4 days for replies to arrive). <b style="font-weight:500">${n(totalWaiting)} contacted leads</b> were first reached in the last two weeks and are still waiting for replies.</span>
      <span class="small muted">Every rate is per 100 counted leads with its likely range; below ${SHOW_RATE_FROM} counted leads, only the two counts and "too few to say" are shown. Auto-replies, bounces and spam are not counted as replies.</span>
    </div>
  </section>
  <section class="card">
    <div class="card-h" style="align-items:center;flex-wrap:wrap">
      <div style="display:flex;align-items:center;gap:8px"><h2>When a bot has no campaigns yet</h2>${pill('Empty state')}</div>
      <div class="actions"><a class="btn outline sm" href="campaign.html">New LinkedIn campaign</a><a class="btn secondary sm" href="campaign.html">New campaign</a></div>
    </div>
    <div class="card-b"><p class="empty">No campaigns yet. Start one to tell the bot where to hunt and what to say.</p></div>
  </section>
</div>`;
}

// 2. experiments.html (GET /experiments; architecture-fleet §17.2, §17.5, §17.6; CO-131, CO-139)
function renderExperimentCard(ex) {
  const [vLabel, vCls] = VERDICT_UI[ex.verdict.state];
  const armRows = ex.arms.map((a, idx) => {
    const waitingReplies = a.contacted - a.counted;
    const tag = ex.verdict.state === 'clear' && idx === ex.verdict.better
      ? ` ${pill('Ahead', 'pos')}`
      : ex.verdict.state === 'clear' && idx === ex.verdict.worse
        ? ` ${pill('Behind')}`
        : '';
    const mobileLine = a.counted >= SHOW_RATE_FROM
      ? `${a.counted} counted · ${rangeWords(rangeOf(a.positive, a.counted))} positive · ${rangeWords(rangeOf(a.stops, a.counted))} stops`
      : `${a.positive} of ${a.counted}: too few to say (${waitingReplies} waiting)`;
    return {
      cells: [
        `<div style="white-space:normal;max-width:280px;padding-block:8px">${esc(a.name)}${tag}<span class="two" style="white-space:normal">${esc(a.brief)}</span><span class="m-sub">${esc(mobileLine)}</span></div>`,
        n(a.enrolled),
        `${n(a.counted)}<span class="two">${n(waitingReplies)} waiting</span>`,
        rateCell(a.positive, a.counted, { bar: true, maxPer100: 20 }),
        rateCell(a.replied, a.counted),
        rateCell(a.stops, a.counted),
      ],
    };
  });

  const verdictBannerStyle = ex.verdict.state === 'clear'
    ? 'background:var(--pill-positive-bg);color:var(--pill-positive-ink);border-color:transparent'
    : ex.verdict.state === 'mixed'
      ? ''
      : 'background:var(--raised);color:var(--text);border-color:var(--border)';

  const paceLine = ex.verdict.state === 'too_early'
    ? `<span class="small" style="display:block;margin-top:4px"><b style="font-weight:500">Time to go:</b> ${esc(ex.daysWords)}</span>`
    : '';

  return `<section class="card">
    <div class="card-h" style="align-items:center;flex-wrap:wrap">
      <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
        <h2><a href="${ex.campaign.href}">${esc(ex.campaign.name)}</a></h2>
        ${pill(ex.campaign.channel)}
        ${ex.campaign.status === 'Paused' ? pill('Campaign paused') : ''}
        ${pill(vLabel, vCls)}
      </div>
      <span class="small muted">Running since ${esc(ex.startedAt)} · leads enrolled while both angles were active</span>
    </div>
    <div class="card-b" style="padding-bottom:12px">
      <div class="notice" style="${verdictBannerStyle};justify-content:space-between;align-items:center;flex-wrap:wrap">
        <div style="min-width:0;flex:1">
          <span>${esc(ex.verdict.words)}</span>
          ${paceLine}
        </div>
        ${ex.suggestionHref ? `<a class="btn outline sm" href="${ex.suggestionHref}">See suggestion</a>` : ''}
      </div>
    </div>
    <div class="card-b flush tight" style="padding-top:0;overflow-x:auto">
      ${table(
        [
          { t: 'Angle' },
          { t: 'Enrolled', cls: 'num opt' },
          { t: 'Counted', cls: 'num' },
          { t: 'Positive replies / 100' },
          { t: 'All replies / 100', cls: 'opt' },
          { t: 'Stop requests / 100', cls: 'opt' },
        ],
        armRows,
      )}
    </div>
  </section>`;
}

function renderEndedExperiment(ex) {
  const [vLabel, vCls] = VERDICT_UI[ex.verdict.state];
  const rows = ex.arms.map((a) => ({
    cells: [
      esc(a.name),
      n(a.enrolled),
      n(a.counted),
      rateCell(a.positive, a.counted),
      rateCell(a.replied, a.counted),
      rateCell(a.stops, a.counted),
    ],
  }));
  return `<div style="border-top:1px solid var(--border)">
    <div style="display:flex;align-items:baseline;justify-content:space-between;gap:12px;padding:14px var(--card-pad) 6px;flex-wrap:wrap">
      <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
        <h3>${esc(ex.campaignName)}</h3>
        ${pill(ex.endReason)}
        ${pill(vLabel, vCls)}
      </div>
      <span class="small muted num">${esc(ex.startedAt)} to ${esc(ex.endedAt)}</span>
    </div>
    <p class="small muted" style="padding:0 var(--card-pad) 10px">${esc(ex.verdict.words)} ${esc(ex.endNote)}</p>
    <div class="tight" style="overflow-x:auto">
      ${table(
        [
          { t: 'Angle' },
          { t: 'Enrolled', cls: 'num opt' },
          { t: 'Counted', cls: 'num' },
          { t: 'Positive / 100' },
          { t: 'Replies / 100', cls: 'opt' },
          { t: 'Stops / 100', cls: 'opt' },
        ],
        rows,
      )}
    </div>
  </div>`;
}

function experimentsBody() {
  return `
${titleRow(
  'Experiments',
  `<b>${RUNNING_EXPERIMENTS.length} running experiments and ${ENDED_EXPERIMENTS.length} ended.</b> When a campaign uses two or more active angles, new leads are split between them at random and judged only after each angle reaches ${MIN_COUNTED} counted contacts and ${MIN_POSITIVE} positive replies between them.`,
  '<a class="btn outline" href="campaigns.html">Open Campaigns</a>',
)}
<div class="scope-row">
  <span class="small muted">An experiment never changes who is contacted, how fast, or whether drafts wait for you.</span>
  <span class="stamp">Checked every hour · Updated ${NOW}</span>
</div>
<div class="stack">
  <div class="rail-h">
    <h2 style="font-size:16px">Running (${RUNNING_EXPERIMENTS.length})</h2>
    <p class="small muted">Showing all four verdict states: clear difference, no clear difference, mixed (more positive replies and more stop requests), and too early (with what is missing and days to go).</p>
  </div>
  ${RUNNING_EXPERIMENTS.map(renderExperimentCard).join('')}

  <section class="card">
    <div class="card-h" style="padding-bottom:12px">
      <div>
        <h2>Ended experiments (${ENDED_EXPERIMENTS.length})</h2>
        <p class="muted">An experiment ends automatically when you add, remove or switch off an angle on the campaign. Pausing a campaign does not end its experiment.</p>
      </div>
    </div>
    ${ENDED_EXPERIMENTS.map(renderEndedExperiment).join('')}
  </section>

  <section class="card">
    <div class="card-h" style="align-items:center;flex-wrap:wrap">
      <div style="display:flex;align-items:center;gap:8px"><h2>When a bot has no experiments yet</h2>${pill('Empty state')}</div>
      <a class="btn outline sm" href="campaigns.html">Open Campaigns</a>
    </div>
    <div class="card-b">
      <p class="empty">No experiments yet. Give a campaign a second angle on its campaign page, and the bot will assign each new lead one angle at random and compare them here once both angles have enough counted contacts.</p>
    </div>
  </section>
</div>`;
}

// 3. quality.html (GET /quality; architecture-fleet §17.2, §17.5; CO-131, CO-136)
function qualityBody() {
  const totalDecided = sum(QUALITY_ROWS, 'decided');
  const totalUnchanged = sum(QUALITY_ROWS, 'unchanged');
  const totalEdited = sum(QUALITY_ROWS, 'edited');
  const totalRejected = sum(QUALITY_ROWS, 'rejected');
  const totalTrusted = sum(QUALITY_ROWS, 'trusted');
  const unchangedRange = rangeOf(totalUnchanged, totalDecided);
  const checkRange = rangeOf(QUALITY_CHECKS.factPassed, QUALITY_CHECKS.factChecked);
  const heldOnFactCheck = QUALITY_CHECKS.factChecked - QUALITY_CHECKS.factPassed;

  const qualityTableRows = QUALITY_ROWS.map((q) => {
    const trustedCell = q.trusted > 0
      ? `${n(q.trusted)} sequences<span class="two">${esc(q.trustNote)}</span>`
      : `<span class="muted">0</span><span class="two">${esc(q.trustNote)}</span>`;
    const mobileLine = q.decided >= SHOW_RATE_FROM
      ? `${q.decided} decided · ${rangeWords(rangeOf(q.unchanged, q.decided))} unchanged`
      : `${q.unchanged} of ${q.decided} unchanged: too few to say`;
    return {
      cells: [
        `<div>${esc(q.kind)}<span class="two">${esc(q.prompt)}</span><span class="m-sub">${esc(mobileLine)}</span></div>`,
        n(q.decided),
        rateCell(q.unchanged, q.decided, { bar: true, maxPer100: 100 }),
        rateCell(q.edited, q.decided),
        rateCell(q.rejected, q.decided),
        trustedCell,
      ],
    };
  });

  const reasonRows = REJECTION_REASONS.map((r) => ({
    cells: [
      `<span style="white-space:normal">"${esc(r.text)}"</span>`,
      n(r.count),
    ],
  }));

  const stepEditRows = STEP_EDITS.flatMap((c) =>
    c.steps.map((s, idx) => {
      const flagged = c.decided >= MIN_DECIDED && s.edited * 3 >= c.decided;
      return {
        cells: [
          idx === 0
            ? `${esc(c.campaign)}<span class="two">${n(c.decided)} sequences decided by you</span>`
            : `<span class="muted">${esc(c.campaign)}</span>`,
          `Step ${s.stepNo} <span class="muted">(Day ${s.day})</span>${flagged ? ` ${pill('Often edited', 'warn')}` : ''}`,
          `${n(s.edited)} <span class="muted">of ${n(c.decided)}</span>`,
          rateCell(s.edited, c.decided, { bar: true, maxPer100: 60 }),
        ],
      };
    }),
  );

  return `
${titleRow(
  'Draft quality',
  `<b>${n(totalDecided)} drafts decided by you in the last 30 days:</b> ${n(totalUnchanged)} approved as written, ${n(totalEdited)} edited first, and ${n(totalRejected)} rejected. ${n(totalTrusted)} trusted sequences went out on their own and are counted apart.`,
  '<a class="btn outline" href="approvals.html">Open Approvals</a>',
)}
<div class="scope-row">${seg(['30 days', '90 days', 'All'], '30 days')}<span class="stamp">Decisions made in the window · Updated ${NOW}</span></div>
<div class="stack">
  ${kpis([
    {
      lead: true,
      k: 'Approved as written',
      v: `${Math.round((totalUnchanged / totalDecided) * 100)}<small>per 100</small>`,
      c: `likely ${Math.round(unchangedRange.low * 100)} to ${Math.round(unchangedRange.high * 100)} · ${n(totalUnchanged)} of ${n(totalDecided)} decided by you`,
    },
    {
      k: 'Sent while trusted',
      v: n(totalTrusted),
      c: 'counted apart from your decisions',
    },
    {
      k: 'Fact checks passed',
      v: `${Math.round((QUALITY_CHECKS.factPassed / QUALITY_CHECKS.factChecked) * 100)}<small>per 100</small>`,
      c: `likely ${Math.round(checkRange.low * 100)} to ${Math.round(checkRange.high * 100)} · ${QUALITY_CHECKS.factPassed} of ${QUALITY_CHECKS.factChecked} (${heldOnFactCheck} held for you)`,
    },
    {
      k: 'Stopped for missing facts',
      v: n(QUALITY_CHECKS.missingFacts),
      c: 'held for you instead of guessing',
    },
  ])}

  <section class="card">
    <div class="card-h">
      <h2>By kind of draft and prompt version</h2>
      <span class="small muted">Trusted sends are kept separate so automated sends never inflate your approval rate</span>
    </div>
    <div class="card-b flush tight" style="overflow-x:auto">
      ${table(
        [
          { t: 'Kind of draft & prompt' },
          { t: 'Decided by you', cls: 'num' },
          { t: 'Approved as written' },
          { t: 'Edited, then approved', cls: 'opt' },
          { t: 'Rejected', cls: 'opt' },
          { t: 'Sent while trusted', cls: 'opt' },
        ],
        qualityTableRows,
      )}
    </div>
    <div class="bar-actions">
      <span class="small muted">A sequence becomes trusted only after ${TRUST_RUN} owner-decided sequences in a row on that campaign are approved as written. Replies, weekly social posts and LinkedIn actions always wait for you.</span>
    </div>
  </section>

  <div class="cols" style="grid-template-columns:1fr 1fr">
    <section class="card">
      <div class="card-h">
        <h2>Commonest rejection reasons</h2>
        <span class="small muted">${n(totalRejected)} rejected in 30 days</span>
      </div>
      <div class="card-b flush">
        ${table([{ t: 'Reason you gave (grouped)' }, { t: 'Drafts', cls: 'num' }], reasonRows)}
      </div>
      <div class="bar-actions"><span class="small muted">Trimmed and grouped from your own words when rejecting a draft.</span></div>
    </section>

    <section class="card">
      <div class="card-h">
        <h2>Fact checks and missing facts</h2>
        <span class="small muted">Before any send</span>
      </div>
      <div class="card-b" style="display:flex;flex-direction:column;gap:14px">
        <div style="display:flex;flex-direction:column;gap:6px">
          <div style="display:flex;justify-content:space-between;gap:12px;flex-wrap:wrap">
            <span style="font-weight:500">Fact checks passed</span>
            <span class="num">${QUALITY_CHECKS.factPassed} of ${QUALITY_CHECKS.factChecked} · ${rangeWords(checkRange)}</span>
          </div>
          <div class="track"><i style="width:${Math.round((QUALITY_CHECKS.factPassed / QUALITY_CHECKS.factChecked) * 100)}%"></i></div>
          <p class="small muted">On a trusted campaign, a separate check matches every factual claim in a draft to stored site evidence or your profile. The ${heldOnFactCheck} drafts with an unmatched statement waited on Approvals instead of sending.</p>
        </div>
        <div style="padding-top:12px;border-top:1px solid var(--rule);display:flex;flex-direction:column;gap:4px">
          <div style="display:flex;justify-content:space-between;gap:12px;flex-wrap:wrap">
            <span style="font-weight:500">Drafts stopped for missing facts</span>
            <span class="num"><b style="font-weight:500">${QUALITY_CHECKS.missingFacts}</b> drafts</span>
          </div>
          <p class="small muted">When the writer needed a detail not found on the lead's site or your profile (such as before-and-after load times or turnaround for a partial fix), it stopped and asked you rather than inventing one.</p>
        </div>
      </div>
    </section>
  </div>

  <section class="card">
    <div class="card-h">
      <h2>Edits per step, by campaign</h2>
      <span class="small muted">Edited in at least a third of 20+ decided sequences triggers a weekly brief suggestion</span>
    </div>
    <div class="card-b flush tight" style="overflow-x:auto">
      ${table(
        [
          { t: 'Campaign' },
          { t: 'Step' },
          { t: 'Edited', cls: 'num' },
          { t: 'Share edited' },
        ],
        stepEditRows,
      )}
    </div>
  </section>
</div>`;
}

// 4. suggestions.html (GET /suggestions; architecture-fleet §17.4–§17.8; CO-131, CO-138, CO-141, CO-142)
function renderOpenSuggestion(sg, isPrimary) {
  const [stLabel, stCls] = SUGGESTION_STATUS_UI[sg.status];
  const kindLabel = SUGGESTION_KIND_UI[sg.kind];
  let changeBlock = '';
  let evidenceBlock = '';

  if (sg.kind === 'retire_variant') {
    const keepArm = sg.arms[0];
    const dropArm = sg.arms[1];
    changeBlock = `<div class="grid2">
      <div class="input" style="background:var(--raised);display:flex;flex-direction:column;gap:4px">
        <span class="small muted">Stop using for new leads</span>
        <b style="font-weight:500">${esc(sg.retireName)}</b>
        <span class="small muted">${esc(dropArm.brief)}</span>
      </div>
      <div class="input" style="border-color:var(--text);display:flex;flex-direction:column;gap:4px">
        <span class="small muted">Keep active</span>
        <b style="font-weight:500">${esc(sg.keepName)}</b>
        <span class="small muted">${esc(keepArm.brief)}</span>
      </div>
    </div>`;
    evidenceBlock = `<dl class="kv">
      <dt>Window</dt><dd>${esc(sg.window)}</dd>
      <dt>${esc(keepArm.name)}</dt><dd>${rateWithCount(keepArm.positive, keepArm.counted, 'positive replies')} · all replies ${rangeWords(rangeOf(keepArm.replied, keepArm.counted))} (${keepArm.replied}) · stop requests ${rangeWords(rangeOf(keepArm.stops, keepArm.counted))} (${keepArm.stops})</dd>
      <dt>${esc(dropArm.name)}</dt><dd>${rateWithCount(dropArm.positive, dropArm.counted, 'positive replies')} · all replies ${rangeWords(rangeOf(dropArm.replied, dropArm.counted))} (${dropArm.replied}) · stop requests ${rangeWords(rangeOf(dropArm.stops, dropArm.counted))} (${dropArm.stops})</dd>
      <dt>Verdict</dt><dd>${pill('Clear difference', 'pos')} <span class="muted">${esc(sg.verdict.words)}</span></dd>
    </dl>`;
  } else if (sg.kind === 'rewrite_step') {
    const editR = rangeOf(sg.stepEdit.edited, sg.stepEdit.decided);
    changeBlock = `<div class="grid2">
      <div class="field">
        <label class="small muted">Current brief · Step ${sg.stepNo} (Day ${sg.stepDay})</label>
        <span class="area" style="background:var(--raised)">${esc(sg.beforeBrief)}</span>
      </div>
      <div class="field">
        <label class="small">Proposed new brief · Step ${sg.stepNo} (Day ${sg.stepDay})</label>
        <span class="area" style="border-color:var(--text)">${esc(sg.newBrief)}</span>
      </div>
    </div>`;
    evidenceBlock = `<dl class="kv">
      <dt>Window</dt><dd>${esc(sg.window)}</dd>
      <dt>How often you edited it</dt><dd>Edited in <b style="font-weight:500">${sg.stepEdit.edited} of ${sg.stepEdit.decided}</b> sequences decided by you — ${rangeWords(editR)}</dd>
      <dt>Commonest rejections</dt><dd><span class="chips">${sg.reasons.map((r) => pill(`"${r.text}" · ${r.count}`)).join('')}</span></dd>
      <dt>Written from</dt><dd class="muted">Your brief, your profile, the current sequence briefs, and 3 of your recent edits of Step ${sg.stepNo}</dd>
    </dl>`;
  } else {
    const a = sg.arm;
    changeBlock = `<div class="grid2">
      <div class="input" style="background:var(--raised);display:flex;flex-direction:column;gap:4px">
        <span class="small muted">Current single angle (stays active)</span>
        <b style="font-weight:500">${esc(sg.currentName)}</b>
        <span class="small muted">${esc(sg.currentBrief)}</span>
      </div>
      <div class="input" style="border-color:var(--text);display:flex;flex-direction:column;gap:4px">
        <span class="small">Proposed second angle to test alongside it</span>
        <b style="font-weight:500">${esc(sg.newName)}</b>
        <span class="small muted">${esc(sg.newBrief)}</span>
      </div>
    </div>`;
    evidenceBlock = `<dl class="kv">
      <dt>Window</dt><dd>${esc(sg.window)}</dd>
      <dt>Current angle's results</dt><dd>${rateWithCount(a.positive, a.counted, 'positive replies')} · all replies ${rangeWords(rangeOf(a.replied, a.counted))} (${a.replied}) · stop requests ${rangeWords(rangeOf(a.stops, a.counted))} (${a.stops})</dd>
      <dt>Commonest rejections</dt><dd><span class="chips">${sg.reasons.map((r) => pill(`"${r.text}" · ${r.count}`)).join('')}</span></dd>
      <dt>What happens next</dt><dd class="muted">${esc(sg.through)}</dd>
    </dl>`;
  }

  return `<section class="card">
    <div class="card-h" style="align-items:center;flex-wrap:wrap">
      <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
        <h2>${esc(kindLabel)} · <a href="${sg.campaignHref}">${esc(sg.campaign)}</a></h2>
        ${pill(stLabel, stCls)}
      </div>
      <span class="small muted num">Suggested ${esc(sg.createdAt)}</span>
    </div>
    <div class="card-b" style="display:flex;flex-direction:column;gap:14px">
      ${changeBlock}
      <div style="padding:12px 14px;background:var(--raised);border:1px solid var(--border);border-radius:var(--radius-control)">
        <p class="small" style="font-weight:500;margin-bottom:8px">Evidence behind this suggestion</p>
        ${evidenceBlock}
      </div>
    </div>
    <div class="bar-actions" style="flex-wrap:wrap">
      <span class="small muted">Applying sends <b style="color:var(--text);font-weight:500">${esc(sg.campaign)}</b> back to review all so every new sequence waits for you again; sequences already approved finish as they were approved.</span>
      <span class="spacer"></span>
      <button class="btn outline">Dismiss</button>
      <button class="btn ${isPrimary ? 'primary' : 'secondary'}">Apply</button>
    </div>
  </section>`;
}

function suggestionsBody() {
  const rev = WEEKLY_REVIEW;
  const reviewCampaignRows = rev.campaigns.map((cw) => {
    const t = trendSummary(cw);
    const a = cw.activity;
    const actWords = a.firstContacts === 0 && a.replies === 0
      ? '<span class="muted">Paused · 0 sent, 0 replies</span>'
      : `${a.firstContacts} first contacts · ${a.replies} ${a.replies === 1 ? 'reply' : 'replies'} (${a.positive} positive${a.stops ? `, ${a.stops} stop` : ''})`;
    return {
      cells: [
        `${esc(cw.name)}<span class="m-sub">${a.firstContacts} sent · ${t.words}</span>`,
        `<div style="white-space:normal;padding-block:6px">${actWords}</div>`,
        `<div style="white-space:normal;padding-block:8px"><span style="display:inline-flex;align-items:center;gap:8px;margin-bottom:2px">${t.badge}</span><span class="two" style="white-space:normal">${esc(t.words)}</span></div>`,
      ],
    };
  });

  const wkDecided = rev.quality.reduce((acc, q) => acc + q.unchanged + q.edited + q.rejected, 0);
  const wkUnchanged = sum(rev.quality, 'unchanged');
  const wkEdited = sum(rev.quality, 'edited');
  const wkRejected = sum(rev.quality, 'rejected');
  const wkTrusted = sum(rev.quality, 'trusted');

  const wkQualityRows = rev.quality.map((q) => {
    const dec = q.unchanged + q.edited + q.rejected;
    return {
      cells: [
        `${esc(q.kind)}<span class="two">${esc(q.prompt)}</span>`,
        n(dec),
        rateCell(q.unchanged, dec),
        q.trusted ? `${q.trusted} trusted` : '<span class="muted">0</span>',
      ],
    };
  });

  const pastRows = PAST_SUGGESTIONS.map((p) => {
    const [stLabel, stCls] = SUGGESTION_STATUS_UI[p.status];
    return {
      cells: [
        `${esc(p.campaign)}<span class="two">${esc(SUGGESTION_KIND_UI[p.kind])} · suggested ${esc(p.createdAt)}</span><span class="m-sub">${stLabel} ${esc(p.decidedAt)} · ${esc(p.outcome)}</span>`,
        pill(stLabel, stCls),
        `<div style="white-space:normal;padding-block:8px"><span>${esc(p.what)}</span><span class="two" style="white-space:normal">${esc(p.outcome)}</span></div>`,
        `<span class="muted">${esc(p.decidedAt)}</span>`,
      ],
    };
  });

  return `
${titleRow(
  'Suggestions',
  `<b>${OPEN_SUGGESTIONS.length} open suggestions from the weekly review of ${esc(rev.weekLabel)}.</b> Every suggestion shows the counts and ranges behind it, and nothing changes until you press Apply.`,
  '<a class="btn outline" href="strategy.html">Open Strategy</a>',
)}
<div class="scope-row">
  <span class="small muted">Limits, daily caps, country rules, do-not-contact lists and trust are never changed by a suggestion (an applied change can only return a campaign to review all).</span>
  <span class="stamp">Review written ${esc(rev.writtenAt)}</span>
</div>

<div class="stack">
  <section class="card">
    <div class="card-h" style="padding-bottom:8px">
      <div style="flex:1;min-width:260px">
        <h2>Latest weekly review · ${esc(rev.weekLabel)}</h2>
        <p class="muted" style="margin-top:2px">Compares each campaign's recent 28 days of settled contacts with the 28 days before, checks every running experiment, and summarizes your draft decisions for the week.</p>
      </div>
      <span class="small muted" style="white-space:nowrap;flex:none">One review per full Mon–Sun week</span>
    </div>
    <div class="card-b flush tight" style="overflow-x:auto">
      ${table(
        [
          { t: 'Campaign' },
          { t: 'That week (23–29 Nov)', cls: 'opt' },
          { t: '28-day trend (settled contacts)' },
        ],
        reviewCampaignRows,
      )}
    </div>
    <div style="border-top:1px solid var(--border);padding:16px var(--card-pad)">
      <div class="cols" style="grid-template-columns:1fr 1fr">
        <div style="display:flex;flex-direction:column;gap:8px">
          <div style="display:flex;align-items:baseline;justify-content:space-between;gap:8px">
            <h3>Experiments checked in this review</h3>
            <a class="small muted" href="experiments.html" style="text-decoration:underline">Open Experiments</a>
          </div>
          <div class="rows" style="border:1px solid var(--border);border-radius:var(--radius-control)">
            ${RUNNING_EXPERIMENTS.map((ex) => {
              const [vl, vc] = VERDICT_UI[ex.verdict.state];
              return `<div style="padding:8px 12px;min-height:38px"><span>${esc(ex.campaign.name)}</span><span class="end">${pill(vl, vc)}</span></div>`;
            }).join('')}
          </div>
        </div>
        <div style="display:flex;flex-direction:column;gap:8px">
          <div style="display:flex;align-items:baseline;justify-content:space-between;gap:8px">
            <h3>Draft quality that week (${n(wkDecided)} decided)</h3>
            <a class="small muted" href="quality.html" style="text-decoration:underline">Open Quality</a>
          </div>
          <p class="small muted">Overall: ${rateWithCount(wkUnchanged, wkDecided, 'approved as written')}, ${rateWithCount(wkEdited, wkDecided, 'edited')}, ${rateWithCount(wkRejected, wkDecided, 'rejected')}; ${wkTrusted} trusted sequences sent apart.</p>
          <div style="border:1px solid var(--border);border-radius:var(--radius-control);overflow-x:auto" class="tight">
            ${table(
              [
                { t: 'Kind' },
                { t: 'Decided', cls: 'num' },
                { t: 'Approved as written' },
                { t: 'Trusted', cls: 'num opt' },
              ],
              wkQualityRows,
            )}
          </div>
        </div>
      </div>
      <div style="margin-top:14px;padding-top:12px;border-top:1px solid var(--rule)">
        <p class="small" style="font-weight:500;margin-bottom:6px">Notes from this review</p>
        <ul class="small muted" style="padding-left:18px;display:flex;flex-direction:column;gap:4px">
          ${rev.notes.map((note) => `<li>${esc(note)}</li>`).join('')}
        </ul>
      </div>
    </div>
  </section>

  <div class="rail-h">
    <h2 style="font-size:16px">Open suggestions (${OPEN_SUGGESTIONS.length})</h2>
    <p class="small muted">Dismissing a suggestion holds back the same suggestion on that campaign or step for ${QUIET_DAYS} days.</p>
  </div>
  ${OPEN_SUGGESTIONS.map((sg, idx) => renderOpenSuggestion(sg, idx === 0)).join('')}

  <div class="notice" role="status">
    <span><b style="font-weight:500">When a campaign changed meanwhile (stale suggestion):</b> This campaign changed after the suggestion was made, so it wasn't applied. Outreach marks the suggestion <b style="font-weight:500">Stale</b> instead of overwriting edits you made since the weekly review.</span>
  </div>

  <section class="card">
    <div class="card-h">
      <h2>Past decisions</h2>
      <span class="small muted">Applied, dismissed and stale suggestions are kept permanently</span>
    </div>
    <div class="card-b flush tight" style="overflow-x:auto">
      ${table(
        [
          { t: 'Campaign & kind' },
          { t: 'Status' },
          { t: 'Suggestion & outcome' },
          { t: 'Decided', cls: 'num opt' },
        ],
        pastRows,
      )}
    </div>
  </section>

  <div class="stack" style="margin-top:4px">
    <div class="rail-h">
      <h2 style="font-size:16px">Other states on this screen</h2>
      <p class="small muted">How this page looks right after you apply a suggestion, and during a bot's first days before a full week has finished.</p>
    </div>
    <div class="grid2">
      ${card(
        'After pressing Apply',
        `<div class="notice" style="background:var(--pill-positive-bg);color:var(--pill-positive-ink);border-color:transparent"><span><b style="font-weight:500">Applied to Austin clinics:</b> stopped using "Lead with footer year" for new leads. Austin clinics is back to review all, so its next sequences wait for your approval.</span></div>`,
      )}
      ${card(
        'Before the first weekly review',
        `<p class="empty">No weekly review yet. Outreach writes the first review after this bot finishes its first full Monday-to-Sunday week (next review: Mon 7 Dec). Suggestions appear once leads have had ${SETTLE_DAYS} days for replies to arrive.</p>`,
      )}
    </div>
  </div>
</div>`;
}

const R7_BODIES = [
  ['campaigns.html', campaignsCompareBody()],
  ['experiments.html', experimentsBody()],
  ['quality.html', qualityBody()],
  ['suggestions.html', suggestionsBody()],
];
for (const [name, html] of R7_BODIES) {
  const plainText = html.replace(/<[^>]+>/g, ' ');
  assert.ok(!/\bvariants?\b/i.test(plainText), `${name} must say "angle", never "variant"`);
  assert.ok(!/\b(retire_variant|try_variant|rewrite_step|too_early|no_clear_difference|angles_changed|llm_calls|approval_items|experiment\.watch|improve\.weekly)\b/.test(plainText), `${name} leaked an internal code name`);
}

// ------------------------------------------------------------------ write
page('overview.html', { nav: 'overview', title: 'Overview', body: overviewBody() });
page('overview-dark.html', { nav: 'overview', title: 'Overview', body: overviewBody(), theme: 'dark' });
page('approvals.html', { nav: 'approvals', title: 'Approvals', body: approvalsBody('approvals.html'), side: botSideR5('approvals') });
page('approvals-spot-check.html', { nav: 'approvals', title: 'Approvals', body: approvalsBody('approvals-spot-check.html') });
page('approvals-social.html', { nav: 'approvals', title: 'Approvals', body: approvalsSocialBody(), side: botSideR6('approvals') });
page('posts.html', { nav: 'posts', title: 'Posts', body: postsBody(), side: botSideR5('posts') });
page('inbox.html', { nav: 'inbox', title: 'Inbox', body: inboxBody() });
page('leads.html', { nav: 'leads', title: 'Leads', body: leadsBody() });
page('lead.html', { nav: 'leads', title: 'Harbour Dental Studio', body: leadBody(), side: botSideR6('leads') });
page('brief.html', { nav: 'brief', title: 'Brief', body: briefBody(), side: botSide('brief') });
page('strategy.html', { nav: 'strategy', title: 'Strategy', body: strategyBody(), side: botSide('strategy') });
page('strategy-edit.html', { nav: 'strategy', title: 'Edit version 5', body: strategyEditBody(), side: botSide('strategy') });
page('campaign.html', { nav: 'campaigns', title: campaigns[0].name, body: campaignBody(false) });
page('campaign-trusted.html', { nav: 'campaigns', title: campaigns[1].name, body: campaignBody(true) });
page('channels.html', { nav: 'channels', title: 'Channels', body: channelsBody(), side: botSideR6('channels') });
page('costs.html', { nav: 'costs', title: 'Costs', body: costsBody() });
page('system.html', { nav: 'system', title: 'System', body: systemBody() });
page('settings.html', { nav: 'settings', title: 'Sending', body: settingsBody() });
page('settings-profile.html', { nav: 'settings', title: 'Your profile', body: profileBody() });
page('settings-countries.html', { nav: 'settings', title: 'Countries', body: countriesBody() });
page('foundations.html', { nav: '', title: 'Foundations', body: foundationsBody() });
page('fleet.html', { nav: 'fleet', title: 'Fleet', body: fleetBody(), side: fleetSideR6('fleet', FLEET_BOTS_R6) });
page('environments.html', { nav: 'environments', title: 'Environments', body: environmentsBody(), side: fleetSideR6('environments', FLEET_BOTS_R6) });
page('environment.html', { nav: 'environments', title: ENVIRONMENTS[0].name, body: environmentBody(), side: fleetSideR6('environments', FLEET_BOTS_R6) });
page('environment-view.html', { nav: 'environments', title: `Sign in to LinkedIn · ${ENVIRONMENTS[1].name}`, body: environmentViewBody(), side: fleetSideR6('environments', FLEET_BOTS_R6) });
page('fleet-publishing.html', { nav: 'publishing', title: 'Publishing', body: fleetPublishingBody(), side: fleetSideR5('publishing', FLEET_BOTS_R5) });
page('fleet-bot.html', { nav: 'acct', title: 'Accounting firm leads', body: fleetBotBody(), side: fleetSideR6('acct', FLEET_BOTS_R6) });
page('fleet-new-bot.html', { nav: 'new', title: 'New bot', body: newBotBody(), side: fleetSide('new') });
page('fleet-welcome.html', { nav: 'new', title: 'Set up your first bot', body: welcomeBody(), side: fleetSide('fleet', []) });
page('connections.html', { nav: 'settings', title: 'Connections', body: connectionsBody(), side: botSideR5('settings') });
page('campaigns.html', { nav: 'campaigns', title: 'Campaigns', body: R7_BODIES[0][1], side: botSideR7('campaigns') });
page('experiments.html', { nav: 'experiments', title: 'Experiments', body: R7_BODIES[1][1], side: botSideR7('experiments') });
page('quality.html', { nav: 'quality', title: 'Draft quality', body: R7_BODIES[2][1], side: botSideR7('quality') });
page('suggestions.html', { nav: 'suggestions', title: 'Suggestions', body: R7_BODIES[3][1], side: botSideR7('suggestions') });
console.log(`Built 34 screens into ${OUT}`);
