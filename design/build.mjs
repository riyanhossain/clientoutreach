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
</div>`;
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
  const later = [['LinkedIn comments and messages', 'Release 6'], ['Shared browser sign-in', 'Release 6']];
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
  return `
${titleRow('Channels', `<b>Email and Bluesky are working; Mastodon and LinkedIn are stopped.</b> ${sentToday} of ${capToday} first contacts and ${BOT1_POSTS_TODAY} social posts went out today.`, '<button class="btn outline">Test email connection</button>')}
<div class="notice" style="margin:20px 0 12px;align-items:flex-start;flex-direction:column;gap:8px">
  <div><b style="font-weight:500">2 sends may or may not have gone out.</b> Check your Sent folder or the social network first, then say which. The bot never retries these on its own.</div>
  <div class="rows" style="width:100%;margin:0;border-top:1px solid var(--pill-warning-line)">
    <div style="padding:10px 0 6px;border-top:0;flex-wrap:wrap"><span><b style="font-weight:500">Email</b> · Step 1 to Pinecrest Plumbing, "Your booking page on phones", lost its connection at 10:47</span><span class="end" style="display:flex;gap:8px;flex:none"><button class="btn outline sm">It was sent</button><button class="btn outline sm">It was not sent</button></span></div>
    <div style="padding:10px 0 2px;border-top:1px solid var(--pill-warning-line);flex-wrap:wrap"><span><b style="font-weight:500">Mastodon post</b> · "Most clinic websites lose phone visitors on the booking step…", connection to the publisher dropped at 11:12<span class="small" style="display:block;opacity:0.85">"It went out" marks the post handed over so the bot checks for its link; "It did not" puts it back in line to publish.</span></span><span class="end" style="display:flex;gap:8px;flex:none"><button class="btn outline sm">It went out</button><button class="btn outline sm">It did not</button></span></div>
  </div>
</div>
<div class="cols" style="grid-template-columns:minmax(0,1fr) 384px">
  <div class="stack">
    ${card(
      'Social publishing',
      `${table([{ t: 'Network' }, { t: 'State and stop reason' }, { t: 'Today\'s posts', cls: 'num opt' }, { t: '', cls: 'num' }], netRows)}${stopGuide}`,
      { flush: true, right: '<a class="btn text sm" href="connections.html">Choose networks</a>' },
    )}
    ${card('First contacts a day during ramp-up', rampChart(), { right: `<div class="legend"><span><svg width="10" height="10"><rect width="10" height="10" style="fill:var(--data)"/></svg>Sent</span><span><svg width="16" height="10"><path d="M0 5h16" style="stroke:var(--text);stroke-width:1.5;stroke-dasharray:4 3"/></svg>Daily cap</span></div>` })}
    ${card(
      'Bounces and stop requests, last 14 days',
      `<table><thead><tr><th></th>${days.map((d) => `<th class="num" style="padding:0 6px">${d}</th>`).join('')}<th class="num">Total</th></tr></thead><tbody>
        <tr><td class="id">Bounces</td>${bounces.map(cell).join('')}<td class="num">${bounces.reduce((a, b) => a + b, 0)}</td></tr>
        <tr><td class="id">Stop requests</td>${stops.map(cell).join('')}<td class="num">${stops.reduce((a, b) => a + b, 0)}</td></tr></tbody></table>`,
      { flush: true, right: '<span class="small muted">These are the only early warnings the mailbox gives</span>' },
    )}
  </div>
  <div class="stack">
    ${card(
      'Email',
      `<dl class="kv" style="grid-template-columns:132px minmax(0,1fr)"><dt>Status</dt><dd>${pill('Working', 'pos')}</dd><dt>Sends from</dt><dd>${OWNER.alias}</dd><dt>Last send</dt><dd class="num">Today 11:31</dd><dt>Mailbox read</dt><dd class="num">Today 11:40</dd><dt>Today's cap</dt><dd class="num">${capToday} <span class="muted">ramp day 14 of 21</span></dd><dt>Working hours</dt><dd class="num">09:00 to 17:00, Mon to Fri</dd></dl>
       <p class="small muted" style="margin-top:14px">Passwords are kept in this bot's own store and are never shown.</p>`,
    )}
    ${card('Coming later', `<div class="rows">${later.map(([name, rel]) => `<div><span class="muted">${name}</span><span class="end small muted">${rel}</span></div>`).join('')}</div>`, { flush: true })}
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
  const W = 700, H = 276, L = 52, R = 12, T = 14, B = 28, MAX = 300;
  // Stack memory in MB, one point per hour for 24 hours; the last point is now.
  const pts = [181, 181, 180, 180, 181, 180, 181, 182, 205, 214, 219, 221, 220, 222, 224, 221, 219, 222, 225, 223, 220, 219, 221, nowMem];
  const x = (i) => L + (i * (W - L - R)) / (pts.length - 1);
  const y = (v) => T + (H - T - B) * (1 - v / MAX);
  const grid = [0, 100, 200, 300].map((v) => `<path d="M${L} ${y(v)}H${W - R}" style="stroke:var(--grid);stroke-width:1"/><text x="${L - 8}" y="${y(v) + 4}" text-anchor="end" style="fill:var(--faint);font-size:12px">${v} MB</text>`).join('');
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

function fleetBody() {
  const bots = FLEET_BOTS_R5;
  const fNeeds = sum(bots, 'needs');
  const fSent = sum(bots, 'sent');
  const fCap = sum(bots, 'cap');
  const fPosts = sum(bots, 'postsToday');
  const fCents = sum(bots, 'cents');
  const fBudget = sum(bots, 'budget');
  const fTokIn = sum(bots, 'tokIn');
  const fTokOut = sum(bots, 'tokOut');
  const fMem = sum(bots, 'mem') + FLEET_SVC.mem;
  const fCpu = Math.round((sum(bots, 'cpu') + FLEET_SVC.cpu) * 10) / 10;
  const short = bots.find((b) => b.ready !== null && b.ready < b.capTomorrow);
  const rows = bots.map(fleetRowR5);
  const needs = [
    ['Strategy to approve', 'Clients for the pet clinic', 'Version 1 is waiting; nothing runs until you approve it', 'Review', 'strategy.html'],
    ['2 replies to answer', BOT_NAME, '1 asks for a call, 1 asks about price', 'Open', '#'],
    ['12 sequences to approve', 'Accounting firm leads', 'Oldest has waited 2 h 5 m', 'Review', '#'],
    [`${approvals.sequences} sequences to approve`, BOT_NAME, 'Oldest has waited 3 h 10 m', 'Review', '#'],
    [`${POSTS_PER_WEEK} posts to approve`, BOT_NAME, 'Week of Mon 7 Dec; posts always wait for you', 'Review', 'posts.html'],
    ['3 spot checks', 'Invoicing app launch', 'Sent without waiting; 1 in 10 shown to you', 'Check', '#'],
  ];
  assert.equal(fNeeds, 1 + 2 + 12 + approvals.sequences + POSTS_PER_WEEK + 3);
  const containers = [['fleet', 'Main screen and shared lists', FLEET_SVC.cpu, FLEET_SVC.mem, 1, 1], ...bots.map((b, i) => [`bot-${i + 1}`, b.name, b.cpu, b.mem, b.netIn, b.netOut])];
  return `
${titleRow('Fleet', `<b>${fNeeds} items are waiting on you across ${bots.filter((b) => b.needs).length} bots.</b> ${short.name} has ${short.ready} leads ready and room to send ${short.capTomorrow} tomorrow.`, `<a class="btn secondary" href="#">Pause all sending</a><a class="btn primary" href="#">Review ${fNeeds} items</a>`)}
<div class="scope-row">${seg(['Today', '7 days', '30 days'], 'Today')}<span class="stamp">Updated ${NOW}</span></div>
<div class="stack">
  ${kpis([
    { lead: true, k: 'Waiting on you', v: fNeeds, c: `across ${bots.filter((b) => b.needs).length} bots` },
    { k: 'Emails sent today', v: `${fSent}<small>of ${fCap}</small>`, c: `${bots.filter((b) => b.cap).length} bots sending · ${fPosts} posts today` },
    { k: 'Replies today', v: sum(bots, 'replies'), c: '1 asks for a call' },
    { money: true, k: 'Model spend today', v: `${money(fCents)}<small>of ${money(fBudget)}</small>`, c: 'all budgets together' },
    { k: 'Tokens today', v: kTok(fTokIn + fTokOut), c: `${kTok(fTokIn)} in, ${kTok(fTokOut)} out` },
  ])}
  <section class="card"><div class="card-h"><h2>Bots</h2><span class="small muted">${bots.length} of ${MAX_BOTS} in use · stopped bots show –</span></div><div class="card-b flush tight">${table(
    [{ t: 'Bot' }, { t: 'Sent today' }, { t: 'Posts', cls: 'num opt' }, { t: 'Leads ready', cls: 'opt' }, { t: 'Replies', cls: 'num' }, { t: 'Needs you', cls: 'num' }, { t: 'Tokens today', cls: 'num opt' }, { t: 'Cost today', cls: 'opt' }, { t: 'CPU', cls: 'num opt' }, { t: 'Memory', cls: 'num opt' }],
    rows,
    { foot: `<tr><td colspan="10"><a href="fleet-new-bot.html" class="muted" style="display:inline-flex;align-items:center;gap:8px">${icon('plus')}Add a bot. 1 place is free.</a></td></tr>` },
  )}</div></section>
  <!-- 1136 = 562 + 12 + 562 -->
  <div class="cols" style="grid-template-columns:1fr 1fr">
    <section class="card"><div class="card-h"><h2>Needs you</h2><span class="small muted">Most urgent first</span></div><div class="card-b flush"><div class="rows">${needs.map(([what, bot, note, act, href]) => `<a href="${href}"><span><b style="font-weight:500">${what}</b> <span class="muted">${esc(bot)}</span><br><span class="small muted">${note}</span></span><span class="end btn outline sm">${act}</span></a>`).join('')}</div></div></section>
    ${card('Memory used by the whole stack', memChart(fMem), { right: `<span class="small muted">${fMem} MB now, ${fCpu}% CPU</span>` })}
  </div>
  ${card('Containers', table(
    [{ t: 'Container' }, { t: 'Runs', cls: 'opt' }, { t: 'CPU', cls: 'num' }, { t: 'Memory', cls: 'num' }, { t: 'Received today', cls: 'num opt' }, { t: 'Sent today', cls: 'num opt' }, { t: 'Up since', cls: 'num opt' }],
    containers.map(([n, runs, cpu, mem, i, o]) => ({ cells: [`<span class="mono">${n}</span>`, `<span class="muted">${esc(runs)}</span>`, `${cpu.toFixed(1)}%`, `${mem} MB`, `${i} MB`, `${o} MB`, '08:02'] })),
    { foot: `<tr><td class="muted">Whole stack</td><td class="opt"></td><td class="num">${fCpu.toFixed(1)}%</td><td class="num">${fMem} MB</td><td class="num opt">${sum(bots, 'netIn') + 1} MB</td><td class="num opt">${sum(bots, 'netOut') + 1} MB</td><td class="opt"></td></tr>` },
  ), { flush: true, right: '<span class="small muted">Measured every 15 seconds</span>' })}
</div>`;
}

function fleetBotBody() {
  const b = BOTS[1];
  const senders = [['ana@ledgerline.example', 'Healthy', 30, 14, 1, 0], ['ben@ledgerline.example', 'Ramping, day 6 of 21', 12, 6, 0, 0], ['cara@ledgerline.example', 'Ramping, day 2 of 21', 6, 2, 0, 0]];
  assert.equal(senders.reduce((a, r) => a + r[3], 0), b.sent);
  return `
<p class="small muted" style="margin-bottom:8px"><a href="fleet.html">Fleet</a> / ${esc(b.name)}</p>
${titleRow(esc(b.name), `<b>Running since 08:02.</b> ${b.ready} leads are ready and ${b.capTomorrow} emails can go tomorrow, so it will run short.`, `<button class="btn secondary">Pause bot</button><a class="btn primary" href="#">Open its dashboard</a>`)}
<div style="margin-top:20px" class="stack">
  ${kpis([
    { lead: true, k: 'Needs you', v: b.needs, c: '12 sequences to approve' },
    { k: 'Emails sent today', v: `${b.sent}<small>of ${b.cap}</small>`, c: 'across 3 mailboxes' },
    { money: true, k: 'Cost today', v: `${money(b.cents)}<small>of ${money(b.budget)}</small>`, c: `${kTok(b.tokIn)} tokens in, ${kTok(b.tokOut)} out` },
    { k: 'CPU and memory', v: `${b.cpu.toFixed(1)}%<small>${b.mem} MB</small>`, c: 'its own container' },
  ])}
  <div class="cols" style="grid-template-columns:minmax(0,1fr) 384px">
    <div class="stack">
      ${card('Mailboxes', table(
        [{ t: 'Mailbox' }, { t: 'State' }, { t: 'Sent today', cls: 'num' }, { t: 'Bounces, 7 days', cls: 'num opt' }, { t: 'Stop requests, 7 days', cls: 'num opt' }],
        senders.map(([a, st, cap, sent, bo, stp]) => ({ cells: [a, pill(st, st === 'Healthy' ? 'pos' : ''), `${sent} <span class="muted">of ${cap}</span>`, bo || '<span class="muted">0</span>', stp || '<span class="muted">0</span>'] })),
      ), { flush: true, right: '<span class="small muted">ledgerline.example, DNS checked today</span>' })}
      ${card('The job', `<dl class="kv"><dt>Goal</dt><dd>${b.goal}</dd><dt>Brief</dt><dd>Find owner-run businesses in Texas with 5 to 30 staff that do their own bookkeeping, and offer a fixed-price monthly accounting service.</dd><dt>Speaks as</dt><dd>Ana Ortiz, Ledgerline Accounting</dd><dt>Strategy</dt><dd>Version 2, approved Mon 30 Nov <a class="btn text sm" href="#">Open</a></dd></dl>`)}
    </div>
    <div class="stack">
      ${card('Limits', `<dl class="kv" style="grid-template-columns:132px minmax(0,1fr)"><dt>Daily budget</dt><dd class="num">${money(b.budget)}</dd><dt>Countries</dt><dd>United States</dd><dt>Approval</dt><dd>Review all <span class="small muted">14 of 20 approved unedited</span></dd><dt>Working hours</dt><dd class="num">09:00 to 17:00</dd></dl>`)}
      ${card('Environment', `<p class="empty">No browser yet. Social channels arrive in a later release.</p>`)}
      ${card('Container', `<dl class="kv" style="grid-template-columns:132px minmax(0,1fr)"><dt>Name</dt><dd class="mono">bot-2</dd><dt>CPU</dt><dd class="num">${b.cpu.toFixed(1)}%</dd><dt>Memory</dt><dd class="num">${b.mem} MB</dd><dt>Network today</dt><dd class="num">${b.netIn} MB in, ${b.netOut} MB out</dd><dt>Database</dt><dd class="num">14 MB, backed up 03:00</dd></dl>`)}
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

// ------------------------------------------------------------------ write
page('overview.html', { nav: 'overview', title: 'Overview', body: overviewBody() });
page('overview-dark.html', { nav: 'overview', title: 'Overview', body: overviewBody(), theme: 'dark' });
page('approvals.html', { nav: 'approvals', title: 'Approvals', body: approvalsBody('approvals.html'), side: botSideR5('approvals') });
page('approvals-spot-check.html', { nav: 'approvals', title: 'Approvals', body: approvalsBody('approvals-spot-check.html') });
page('posts.html', { nav: 'posts', title: 'Posts', body: postsBody(), side: botSideR5('posts') });
page('inbox.html', { nav: 'inbox', title: 'Inbox', body: inboxBody() });
page('leads.html', { nav: 'leads', title: 'Leads', body: leadsBody() });
page('lead.html', { nav: 'leads', title: 'Harbour Dental Studio', body: leadBody(), side: botSide('leads') });
page('brief.html', { nav: 'brief', title: 'Brief', body: briefBody(), side: botSide('brief') });
page('strategy.html', { nav: 'strategy', title: 'Strategy', body: strategyBody(), side: botSide('strategy') });
page('strategy-edit.html', { nav: 'strategy', title: 'Edit version 5', body: strategyEditBody(), side: botSide('strategy') });
page('campaign.html', { nav: 'campaigns', title: campaigns[0].name, body: campaignBody(false) });
page('campaign-trusted.html', { nav: 'campaigns', title: campaigns[1].name, body: campaignBody(true) });
page('channels.html', { nav: 'channels', title: 'Channels', body: channelsBody(), side: botSideR5('channels') });
page('costs.html', { nav: 'costs', title: 'Costs', body: costsBody() });
page('system.html', { nav: 'system', title: 'System', body: systemBody() });
page('settings.html', { nav: 'settings', title: 'Sending', body: settingsBody() });
page('settings-profile.html', { nav: 'settings', title: 'Your profile', body: profileBody() });
page('settings-countries.html', { nav: 'settings', title: 'Countries', body: countriesBody() });
page('foundations.html', { nav: '', title: 'Foundations', body: foundationsBody() });
page('fleet.html', { nav: 'fleet', title: 'Fleet', body: fleetBody(), side: fleetSideR5('fleet', FLEET_BOTS_R5) });
page('fleet-publishing.html', { nav: 'publishing', title: 'Publishing', body: fleetPublishingBody(), side: fleetSideR5('publishing', FLEET_BOTS_R5) });
page('fleet-bot.html', { nav: 'acct', title: 'Accounting firm leads', body: fleetBotBody(), side: fleetSide('acct') });
page('fleet-new-bot.html', { nav: 'new', title: 'New bot', body: newBotBody(), side: fleetSide('new') });
page('fleet-welcome.html', { nav: 'new', title: 'Set up your first bot', body: welcomeBody(), side: fleetSide('fleet', []) });
page('connections.html', { nav: 'settings', title: 'Connections', body: connectionsBody(), side: botSideR5('settings') });
console.log(`Built 26 screens into ${OUT}`);
