// Sample data for the Outreach mockups. Every total on screen is computed from these rows.
// Now is Thursday 10 December 2026, 11:44, in the owner's time zone.
const NOW = { day: 'Thu 10 Dec', time: '11:44', minutes: 11 * 60 + 44 };

const BOTS = [
  { slot: 1, name: 'Web clients, Austin', goal: 'Book calls', state: 'running', sent: 9, cap: 14, ready: 37, replies: 2, spend: 0.14, budget: 1.0,
    needs: { replies: 2, sequences: 6, spot: 1, posts: 5, comments: 3 } },
  { slot: 2, name: 'Accounting firm leads', goal: 'Book calls', state: 'running', sent: 22, cap: 45, ready: 18, replies: 1, spend: 0.31, budget: 1.5,
    needs: { replies: 1, sequences: 9, spot: 0, posts: 0, comments: 2 } },
  { slot: 3, name: 'Invoicing app launch', goal: 'Get sign-ups', state: 'running', sent: 12, cap: 30, ready: 64, replies: 0, spend: 0.09, budget: 1.0,
    needs: { replies: 0, sequences: 1, spot: 0, posts: 2, comments: 0 } },
  { slot: 4, name: 'Clients for the pet clinic', goal: 'Book calls', state: 'planning', sent: 0, cap: 0, ready: null, replies: 0, spend: 0.02, budget: 1.0,
    needs: { strategy: 1 } },
];
const BROWSER_ITEMS = 1; // LinkedIn asked the founder browser to sign in again
const sum = (xs) => xs.reduce((a, b) => a + b, 0);
const needsOf = (b) => sum(Object.values(b.needs));
const FLEET = {
  sent: sum(BOTS.map((b) => b.sent)),
  cap: sum(BOTS.map((b) => b.cap)),
  replies: sum(BOTS.map((b) => b.replies)),
  spend: Math.round(sum(BOTS.map((b) => b.spend)) * 100) / 100,
  budget: sum(BOTS.map((b) => b.budget)),
  needs: sum(BOTS.map(needsOf)) + BROWSER_ITEMS,
};
console.assert(FLEET.sent === 43 && FLEET.cap === 89, 'sends add up', FLEET);
console.assert(FLEET.replies === 3, 'replies add up');
console.assert(FLEET.spend === 0.56 && FLEET.budget === 4.5, 'spend adds up', FLEET);
console.assert(FLEET.needs === 34, 'needs-you adds up', FLEET.needs);

// Emails sent per day across the fleet, the last 14 days. Weekends send nothing (country rules).
const DAYS = ['27 Nov', '28', '29', '30', '1 Dec', '2', '3', '4', '5', '6', '7', '8', '9', 'Today'];
const SENT_PER_DAY = [31, 0, 0, 52, 58, 61, 66, 70, 0, 0, 78, 81, 86, FLEET.sent];
console.assert(SENT_PER_DAY.at(-1) === 43, 'today is the KPI');

// Most urgent first. 'mins' is how long it has waited.
const NEEDS = [
  { what: 'Harbour Dental Studio asked for a call', where: 'Reply · Web clients, Austin', at: '11:06', act: 'Answer' },
  { what: 'LinkedIn asked to sign in again', where: 'Founder browser · Invoicing app launch', at: 'Stopped 10:48', act: 'Sign in', stop: true },
  { what: 'Mesa Verde Landscaping asked about price', where: 'Reply · Web clients, Austin', at: '10:41', act: 'Answer' },
  { what: 'Kestrel & Lowe CPAs asked to talk in January', where: 'Reply · Accounting firm leads', at: '09:52', act: 'Answer' },
  { what: 'A strategy is ready to read', where: 'Clients for the pet clinic', at: '09:30', act: 'Read' },
];

// Approvals for bot 1, Web clients, Austin.
const QUEUE = [
  { co: 'Harbour Dental Studio', kind: 'reply', at: '11:06', s: 'Proposes a call on Friday morning', urgent: true },
  { co: 'Mesa Verde Landscaping', kind: 'reply', at: '10:41', s: 'Asks what a redesign costs', urgent: true },
  { co: 'Barton Creek Roofing', kind: 'spot', at: '09:14', s: 'Spot check: first email already sent' },
  { co: 'Brightside Physio', kind: 'sequence', at: '08:32', s: '3 emails, the first goes today', selected: true },
  { co: 'Kestrel Accounting', kind: 'sequence', at: '08:32', s: '3 emails, the first goes today' },
  { co: 'Pinecrest Plumbing', kind: 'sequence', at: '08:33', s: '3 emails, the first goes today' },
  { co: 'Calloway & Finch Bakery', kind: 'sequence', at: '08:34', s: '3 emails, the first goes tomorrow' },
  { co: 'Northgate Chiropractic', kind: 'sequence', at: '08:35', s: '3 emails, the first goes tomorrow' },
  { co: 'Elm Street Optometry', kind: 'sequence', at: '08:35', s: '3 emails, the first goes tomorrow' },
];
const bot1 = BOTS[0].needs;
console.assert(QUEUE.filter((q) => q.kind === 'reply').length === bot1.replies, 'queue replies match the bot');
console.assert(QUEUE.filter((q) => q.kind === 'sequence').length === bot1.sequences, 'queue sequences match the bot');
console.assert(QUEUE.filter((q) => q.kind === 'spot').length === bot1.spot, 'spot checks match the bot');
const toClock = (m) => `${Math.floor(m / 60)} h ${String(m % 60).padStart(2, '0')} m`;
const OLDEST = toClock(NOW.minutes - (8 * 60 + 32)); // the oldest item, 08:32
console.assert(OLDEST === '3 h 12 m', OLDEST);

// ---------- shared pieces ----------
const I = {
  overview: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"><path d="M2 6.5 8 2l6 4.5V14H10v-4H6v4H2z"/></svg>',
  inbox: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"><path d="M2 9.5 3.6 3h8.8L14 9.5V13H2z"/><path d="M2 9.5h3.5l1 1.5h3l1-1.5H14"/></svg>',
  check: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="2" width="12" height="12" rx="2.5"/><path d="m5.5 8 1.8 1.8L10.8 6"/></svg>',
  users: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><circle cx="6" cy="5.5" r="2.5"/><path d="M1.8 13.5c.6-2.3 2.2-3.5 4.2-3.5s3.6 1.2 4.2 3.5"/><path d="M10.5 3.3a2.3 2.3 0 0 1 0 4.4M12 10.2c1.1.5 1.9 1.6 2.2 3.3"/></svg>',
  target: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"><circle cx="8" cy="8" r="6"/><circle cx="8" cy="8" r="2.5"/></svg>',
  posts: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"><rect x="2.5" y="2" width="11" height="12" rx="1.5"/><path d="M5 5.5h6M5 8h6M5 10.5h3.5"/></svg>',
  compass: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"><circle cx="8" cy="8" r="6"/><path d="m10.5 5.5-1.6 3.4-3.4 1.6 1.6-3.4z"/></svg>',
  plug: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M6 2v3M10 2v3M4 5h8v2.5a4 4 0 0 1-8 0zM8 11.5V14"/></svg>',
  coins: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"><ellipse cx="8" cy="4.5" rx="5" ry="2"/><path d="M3 4.5v7c0 1.1 2.2 2 5 2s5-.9 5-2v-7M3 8c0 1.1 2.2 2 5 2s5-.9 5-2"/></svg>',
  gear: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"><circle cx="8" cy="8" r="2.2"/><path d="M8 1.8v1.6M8 12.6v1.6M14.2 8h-1.6M3.4 8H1.8M12.4 3.6l-1.1 1.1M4.7 11.3l-1.1 1.1M12.4 12.4l-1.1-1.1M4.7 4.7 3.6 3.6"/></svg>',
  globe: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"><circle cx="8" cy="8" r="6"/><path d="M2 8h12M8 2c1.8 1.7 2.6 3.7 2.6 6S9.8 12.3 8 14M8 2C6.2 3.7 5.4 5.7 5.4 8s.8 4.3 2.6 6"/></svg>',
  share: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"><circle cx="4" cy="8" r="1.8"/><circle cx="12" cy="4" r="1.8"/><circle cx="12" cy="12" r="1.8"/><path d="m5.6 7.2 4.8-2.4M5.6 8.8l4.8 2.4"/></svg>',
  cpu: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"><rect x="3.5" y="3.5" width="9" height="9" rx="1.5"/><path d="M6 1.5v2M10 1.5v2M6 12.5v2M10 12.5v2M1.5 6h2M1.5 10h2M12.5 6h2M12.5 10h2"/></svg>',
  search: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><circle cx="7" cy="7" r="4.5"/><path d="m10.5 10.5 3 3"/></svg>',
  help: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><circle cx="8" cy="8" r="6"/><path d="M6.3 6.2a1.8 1.8 0 0 1 3.5.5c0 1.2-1.8 1.5-1.8 2.6M8 11.4v.1"/></svg>',
  chev: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="m5 6.5 3 3 3-3"/></svg>',
  tick: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m3.5 8.5 3 3 6-7"/></svg>',
  cross: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="m4.5 4.5 7 7M11.5 4.5l-7 7"/></svg>',
  link: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M9 3h4v4M13 3 7.5 8.5M11 9.5V13H3V5h3.5"/></svg>',
  pause: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M6 4v8M10 4v8"/></svg>',
  menu: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M2.5 4.5h11M2.5 8h11M2.5 11.5h11"/></svg>',
  plus: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M8 3v10M3 8h10"/></svg>',
};
// The mark: a sequence strip in small, two sends and a reply.
const MARK = '<svg viewBox="0 0 24 24" aria-hidden="true"><rect width="24" height="24" rx="6" fill="#1b6c80"/><path d="M4.5 12h15" stroke="#fff" stroke-opacity=".45" stroke-width="1.5"/><circle cx="7" cy="12" r="2.2" fill="#fff"/><circle cx="12" cy="12" r="2.2" fill="#fff"/><rect x="15.4" y="9.9" width="4.2" height="4.2" rx=".6" transform="rotate(45 17.5 12)" fill="#fff"/></svg>';

const esc = (v) => String(v).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]);
const money = (v) => `$${v.toFixed(2)}`;

// Sidebar for either scope: the whole fleet, or one bot.
function sidebar(scope, current) {
  const item = (key, label, icon, extra = '') => `<a class="nav-item" href="${key}.html"${key === current ? ' aria-current="page"' : ''}>${I[icon]}<span>${label}</span>${extra}</a>`;
  const fleet = scope === 'fleet';
  const head = `
    <div class="brand">${MARK}<span>Outreach</span></div>
    <button class="scope" aria-label="Switch bot">${fleet
      ? `<span class="who"><b>All bots</b><span>${BOTS.length} of 5 in use</span></span>`
      : `<span class="who"><b>${esc(BOTS[0].name)}</b><span>Bot ${BOTS[0].slot} · running</span></span>`}${I.chev}</button>`;
  const nav = fleet ? `
    ${item('fleet', 'Overview', 'overview')}
    ${item('needs', 'Needs you', 'check', `<span class="count" aria-label="${FLEET.needs} items">${FLEET.needs}</span>`)}
    <div class="group-label">Bots</div>
    ${BOTS.map((b) => `<a class="nav-item" href="approvals.html"><span class="dot ${b.state === 'running' ? 'on' : 'off'}" aria-hidden="true"></span><span class="truncate">${esc(b.name)}</span></a>`).join('')}
    <a class="nav-item" href="#">${I.plus}<span>Add a bot</span></a>
    <div class="group-label">Shared</div>
    ${item('environments', 'Browsers', 'globe')}
    ${item('publishing', 'Publishing', 'share')}
    ${item('resources', 'Resources', 'cpu')}` : `
    ${item('bot', 'Overview', 'overview')}
    ${item('approvals', 'Approvals', 'check', `<span class="count" aria-label="${QUEUE.length} to decide">${QUEUE.length}</span>`)}
    ${item('inbox', 'Inbox', 'inbox')}
    ${item('lead', 'Leads', 'users')}
    ${item('campaigns', 'Campaigns', 'target')}
    ${item('posts', 'Posts', 'posts', `<span class="count" aria-label="${bot1.posts} to review">${bot1.posts}</span>`)}
    <div class="group-label">Setup</div>
    ${item('strategy', 'Strategy', 'compass')}
    ${item('channels', 'Channels', 'plug')}
    ${item('costs', 'Costs', 'coins')}`;
  return `${head}<nav aria-label="Main">${nav}</nav>
    <div class="bottom">${item('settings', 'Settings', 'gear')}
      <a class="nav-item" href="signin.html"><span class="avatar" style="width:20px;height:20px;font-size:10px">SR</span><span>Sam Rivera</span></a></div>`;
}

function topbar(title) {
  return `<button class="icon-btn menu-toggle only-sm" aria-label="Open menu" onclick="document.querySelector('.sidebar').classList.toggle('open')">${I.menu}</button>
    <span class="title-sm only-sm">${esc(title)}</span>
    <div class="search" role="search">${I.search}<span>Search leads, companies and replies</span><kbd>⌘K</kbd></div>
    <div class="tools"><button class="icon-btn" aria-label="Help">${I.help}</button><span class="avatar" aria-label="Sam Rivera">SR</span></div>`;
}

// The sequence strip: one line of days, a mark per step. Sent: filled dot. Planned: hollow dot.
// Reply: a diamond in the brand hue. Cancelled: a cross. Today: a 1px line in the brand hue.
function strip(el, { days, steps, today }) {
  const w = 300, pad = 8, y = 16, x = (d) => pad + (d / days) * (w - 2 * pad);
  const marks = steps.map((s) => {
    const cx = x(s.day);
    if (s.kind === 'sent') return `<circle cx="${cx}" cy="${y}" r="5" fill="var(--text)"><title>${esc(s.label)}</title></circle>`;
    if (s.kind === 'planned') return `<circle cx="${cx}" cy="${y}" r="4.5" fill="var(--surface)" stroke="var(--text)" stroke-width="1.5"><title>${esc(s.label)}</title></circle>`;
    if (s.kind === 'reply') return `<rect x="${cx - 5}" y="${y - 5}" width="10" height="10" rx="1.2" transform="rotate(45 ${cx} ${y})" fill="var(--chart-1)"><title>${esc(s.label)}</title></rect>`;
    return `<path d="M${cx - 4} ${y - 4}l8 8M${cx + 4} ${y - 4}l-8 8" stroke="var(--muted)" stroke-width="1.5" stroke-linecap="round"><title>${esc(s.label)}</title></path>`;
  }).join('');
  const labels = steps.filter((s) => s.tag).map((s) => `<text x="${x(s.day)}" y="${y + 24}" text-anchor="${s.day === 0 ? 'start' : s.day === days ? 'end' : 'middle'}" font-size="11" fill="var(--muted)">${esc(s.tag)}</text>`).join('');
  const t = today == null ? '' : `<line x1="${x(today)}" x2="${x(today)}" y1="${y - 11}" y2="${y + 9}" stroke="var(--chart-1)" stroke-width="1"/>`;
  el.innerHTML = `<svg viewBox="0 0 ${w} 44" role="img" aria-label="${esc(steps.map((s) => s.label).join('; '))}">
    <line x1="${pad}" x2="${w - pad}" y1="${y}" y2="${y}" stroke="var(--border)" stroke-width="2"/>${t}${marks}${labels}</svg>`;
}

// Font trial: ?font=figtree|manrope|inter swaps the face on any mockup, and links keep the choice.
const FONTS = { plex: 'IBM Plex Sans', figtree: 'Figtree', manrope: 'Manrope', inter: 'Inter' };
(() => {
  const key = new URLSearchParams(location.search).get('font');
  if (!FONTS[key]) return;
  const fam = FONTS[key];
  const l = document.createElement('link');
  l.rel = 'stylesheet';
  l.href = `https://fonts.googleapis.com/css2?family=${fam.replace(/ /g, '+')}:wght@400;500;600&display=swap`;
  document.head.appendChild(l);
  document.documentElement.style.setProperty('--font', `"${fam}", system-ui, sans-serif`);
  addEventListener('load', () => document.querySelectorAll('a[href$=".html"]').forEach((a) => { a.href += `?font=${key}`; }));
})();
