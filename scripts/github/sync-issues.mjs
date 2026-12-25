#!/usr/bin/env node
// Sync docs/tasks/CO-*.md → GitHub labels, milestones, issues, blocked-by dependencies and milestone epics.
// Dry run by default; pass --apply to write. Idempotent: issues are matched by their "[CO-xxx]" title prefix.
// Labels the PM manages (status:*) and any hand-added labels survive re-syncs.
//
//   node scripts/github/sync-issues.mjs [--apply] [--repo owner/name] [--only CO-001,CO-002] [--no-epics] [--allow-bulk-create]

import { join, posix, relative } from 'node:path';
import { setTimeout as sleep } from 'node:timers/promises';
import { api, listAll, repoSlug } from '../lib/github.mjs';
import {
  loadProfiles,
  loadTasks,
  ROOT,
  TASK_LABEL,
  TASKS_DIR,
  validateTasks,
} from '../lib/tasks.mjs';

const EPIC_LABEL = 'epic';
const WRITE_DELAY_MS = 900; // stay under GitHub's secondary rate limit for content creation
const MANAGED_LABEL = /^(outreach-task|wave:|area:|priority:|size:|agent:|difficulty:)/;
const PM_LABELS = [
  ...['ready', 'in-progress', 'in-review', 'changes-requested', 'needs-human', 'blocked'].map(
    (s) => `status:${s}`,
  ),
  'follow-up',
];

const MILESTONES = {
  R0: {
    title: 'R0 — Foundation',
    description:
      'Binary, database, job runner, action log, model client with cost logging, settings, dashboard shell',
  },
  R1: {
    title: 'R1 — Email outreach',
    description:
      'Segment A hunting and site check, scoring, drafting, approvals, sending, replies, do-not-contact',
  },
  // Version 2 (docs/PRD-v2.md §16) replaced version 1's releases 2 to 4.
  R2: {
    title: 'R2 — The fleet',
    description:
      'One container per bot, the fleet service with shared lists, the fleet screen with tokens, cost and resources',
  },
  R3: {
    title: 'R3 — Email in volume',
    description: 'Sending pool, per-mailbox caps and health, mail-server runbook, trusted campaigns',
  },
  R4: {
    title: 'R4 — Any niche, with a strategy',
    description: 'Brief to strategy, web search and page reading as lead sources, evidence-based drafting',
  },
  R5: { title: 'R5 — Social publishing', description: 'Postiz, weekly post batches, per-network setup' },
  R6: {
    title: 'R6 — Browser channels',
    description: 'Environments in containers with remote sign-in, sharing, LinkedIn first',
  },
  R7: {
    title: 'R7 — Improvement tools',
    description: 'Campaign comparison, experiments, draft quality, weekly strategy suggestions',
  },
  R8: {
    title: 'R8 — The web app',
    description:
      'Rebuild the screens as a React + Tailwind web app over a Go JSON API, runnable on the owner’s computer or a server (sign-in, HTTPS). Agents replace the five fixed bot slots: no cap, each with a unique ID, all run by one service. Planned in architecture-web.md and the R8 task files (CO-151 to CO-171).',
  },
  R9: {
    title: 'R9 — Solid for the first send',
    description:
      'What must hold before the first real email: a person presses send, 20 a day is the ceiling, every lead is verified, every stop is honoured, and a restart or a bad message stalls nothing. Planned in architecture-r9.md and the R9 task files (CO-182 to CO-199).',
  },
  R10: {
    title: 'R10 — Ready for real replies',
    description:
      'What must hold once people answer: a stage change stops follow-ups, the owner can add to the do-not-contact list, follow-ups are threaded, sent mail is copied to Sent, mail that matches no lead raises an alert, and the owner gets replies by step, notes and a leads file. Planned in architecture-r10.md and the R10 task files (CO-203 to CO-211).',
  },
  R11: {
    title: 'R11 — A new look',
    description:
      'The web app restyled: a warm ground and one white sheet, a grouped sidebar with badges, metric cards, panels with key-value rows, one orange accent, the sequence as a numbered timeline and a three-pane inbox. No API change. Planned in architecture-r11.md, the mockups in design/web-r11/ and the R11 task files (CO-213 to CO-221).',
  },
};

const LABEL_COLORS = {
  wave: 'c5def5',
  area: 'fbca04',
  size: 'ededed',
  agent: '0e8a16',
  difficulty: '5319e7',
  status: 'bfd4f2',
  'follow-up': 'd4c5f9',
  'priority:P0': 'b60205',
  'priority:P1': 'd93f0b',
  'priority:P2': 'fef2c0',
  [EPIC_LABEL]: '8250df',
};

const args = process.argv.slice(2);
const option = (name) => (args.includes(name) ? args[args.indexOf(name) + 1] : undefined);
const APPLY = args.includes('--apply');
const EPICS = !args.includes('--no-epics');
const ONLY = option('--only')
  ?.split(',')
  .map((s) => s.trim());

const tasks = loadTasks();
const profiles = loadProfiles();
const { errors, warnings } = validateTasks(tasks, profiles);
console.log(`Tasks: ${tasks.length}  |  milestones: ${Object.keys(MILESTONES).join(', ')}`);
for (const w of warnings) {
  console.warn(`WARN  ${w}`);
}
for (const e of errors) {
  console.error(`ERROR ${e}`);
}
if (errors.length) {
  process.exit(1);
}

const REPO = repoSlug(option('--repo'));
const BLOB = `https://github.com/${REPO}/blob/main`;

function managedLabels(task) {
  const { agent } = profiles.profiles[task.profile];
  return [
    TASK_LABEL,
    `wave:${task.wave}`,
    `area:${task.area}`,
    `priority:${task.priority}`,
    `size:${task.size}`,
    `agent:${agent}`,
    `difficulty:${task.difficulty}`,
  ];
}

function labelsKeepingUnmanaged(task, existing = []) {
  const kept = existing.map((l) => l.name).filter((name) => !MANAGED_LABEL.test(name));
  return [...new Set([...managedLabels(task), ...kept])];
}

// Relative links in task files would resolve against the issue URL; make them absolute.
function absolutizeLinks(markdown) {
  return markdown.replace(/\]\((\.{1,2}\/[^)\s]+)\)/g, (_, rel) => {
    const [path, hash] = rel.split('#');
    const repoPath = posix.normalize(posix.join('docs/tasks', path));
    return `](${BLOB}/${repoPath}${hash ? `#${hash}` : ''})`;
  });
}

function routingLine(task) {
  const route = profiles.profiles[task.profile];
  const effort = route.effort ? ` @ ${route.effort}` : '';
  return `**Routing** ${task.difficulty} → \`${task.profile}\` (${route.agent} · ${route.model}${effort}) · **Reviewers** ${task.reviewers.map((r) => `\`${r}\``).join(', ')}`;
}

function renderBody(task, issueNumbers) {
  const deps = task.depends_on.length
    ? task.depends_on
        .map((d) => (issueNumbers.get(d) ? `#${issueNumbers.get(d)} (${d})` : d))
        .join(', ')
    : 'none';
  const source = relative(ROOT, join(TASKS_DIR, task.file));
  return [
    absolutizeLinks(task.body),
    '',
    '---',
    `**Milestone** ${task.milestone} · **Wave** ${task.wave} · **Priority** ${task.priority} · **Size** ${task.size} · **Depends on** ${deps}`,
    routingLine(task),
    `**Owns** ${task.owns.map((p) => `\`${p}\``).join(', ')}`,
    `_Source of truth: [${source}](${BLOB}/${source}). Edit the file and re-run \`scripts/github/sync-issues.mjs --apply\`; do not edit this issue body by hand._`,
    `<!-- outreach-task:${task.id} -->`,
  ].join('\n');
}

const selected = ONLY ? tasks.filter((t) => ONLY.includes(t.id)) : tasks;
const allLabels = new Set([
  ...tasks.flatMap(managedLabels),
  ...PM_LABELS,
  ...(EPICS ? [EPIC_LABEL] : []),
]);

if (!APPLY) {
  console.log(
    `\nDry run against ${REPO}. Would ensure ${allLabels.size} labels, ${Object.keys(MILESTONES).length} milestones and ${selected.length} issues:`,
  );
  for (const t of selected) {
    const route = profiles.profiles[t.profile];
    console.log(
      `  [${t.id}] ${t.title.slice(0, 54).padEnd(54)} ${t.milestone} w${t.wave} ${t.priority} ${t.difficulty} ${route.agent.padEnd(11)} ← ${t.depends_on.join(', ') || '—'}`,
    );
  }
  console.log('\nRe-run with --apply to write to GitHub.');
  process.exit(0);
}

// GitHub intermittently answers large issue-body PATCHes with "malformed request" (HTTP 400) or 499; the same body succeeds on retry (2026-11-06).
const TRANSIENT =
  /rate limit|HTTP 429|HTTP 5\d\d|timed out|ECONNRESET|malformed request|status code: 499/i;

// GitHub's secondary rate limit rejects bursts of writes now and then; back off and retry those, fail loudly on anything else.
async function write(method, path, body) {
  for (let attempt = 1; ; attempt++) {
    try {
      const response = api(method, path, body);
      await sleep(WRITE_DELAY_MS);
      return response;
    } catch (e) {
      const message = String(e.stderr || e.message).trim();
      if (attempt >= 4 || !TRANSIENT.test(message)) {
        throw new Error(`${method} ${path} failed: ${message}`);
      }
      console.warn(
        `  … ${method} ${path} hit "${message.split('\n')[0]}", retrying in ${15 * attempt}s`,
      );
      await sleep(15_000 * attempt);
    }
  }
}

async function ensureLabels() {
  const existing = new Set(listAll(`repos/${REPO}/labels`).map((l) => l.name));
  for (const name of allLabels) {
    if (existing.has(name)) {
      continue;
    }
    const color = LABEL_COLORS[name] ?? LABEL_COLORS[name.split(':')[0]] ?? '1f6feb';
    await write('POST', `repos/${REPO}/labels`, { name, color });
    console.log(`  + label ${name}`);
  }
}

async function ensureMilestones() {
  const numbers = new Map();
  const existing = listAll(`repos/${REPO}/milestones?state=all`);
  for (const [key, milestone] of Object.entries(MILESTONES)) {
    const found =
      existing.find((m) => m.title === milestone.title) ??
      (await write('POST', `repos/${REPO}/milestones`, milestone));
    numbers.set(key, found.number);
  }
  return numbers;
}

// Creating more than this many issues in one run needs --allow-bulk-create: a run that finds no
// existing issues would otherwise duplicate every task, as happened on 2026-11-06 (#336–#405).
const MAX_CREATES = 5;

async function upsertIssues(milestoneNumbers) {
  // Match by title over all issues, not GitHub's `labels=` filter: that index lagged a label
  // rename on 2026-11-06 and hid every existing task issue.
  const issues = listAll(`repos/${REPO}/issues?state=all`).filter((i) => !i.pull_request);
  const issueOf = new Map();
  for (const t of tasks) {
    const hit = issues.find((i) => i.title.startsWith(`[${t.id}]`));
    if (hit) {
      issueOf.set(t.id, hit);
    }
  }
  const missing = selected.filter((task) => !issueOf.has(task.id));
  if (missing.length > MAX_CREATES && !args.includes('--allow-bulk-create')) {
    throw new Error(
      `would create ${missing.length} issues (${missing.map((t) => t.id).join(', ')}); re-run with --allow-bulk-create if that is intended`,
    );
  }
  // Pass 1: create missing issues so every dependency has a number.
  for (const t of missing) {
    const created = await write('POST', `repos/${REPO}/issues`, {
      title: `[${t.id}] ${t.title}`,
      body: renderBody(t, new Map()),
      labels: managedLabels(t),
      milestone: milestoneNumbers.get(t.milestone),
    });
    issueOf.set(t.id, created);
    console.log(`  + #${created.number} [${t.id}] ${t.title}`);
  }
  // Pass 2: final bodies with dependency numbers; managed labels replaced, others kept.
  const numbers = new Map([...issueOf].map(([id, issue]) => [id, issue.number]));
  for (const t of selected) {
    const issue = issueOf.get(t.id);
    const body = renderBody(t, numbers);
    const labels = labelsKeepingUnmanaged(t, issue.labels);
    const sameLabels =
      labels.length === issue.labels.length && issue.labels.every((l) => labels.includes(l.name));
    if (issue.body === body && sameLabels) {
      continue;
    }
    await write('PATCH', `repos/${REPO}/issues/${issue.number}`, {
      title: `[${t.id}] ${t.title}`,
      body,
      labels,
      milestone: milestoneNumbers.get(t.milestone),
    });
    console.log(`  ~ #${issue.number} [${t.id}] updated`);
  }
  return issueOf;
}

// Native "blocked by" links take the blocking issue's database id, not its number.
async function linkDependencies(issueOf) {
  for (const t of selected) {
    const issue = issueOf.get(t.id);
    const deps = t.depends_on.filter((d) => issueOf.has(d));
    if (!deps.length) {
      continue;
    }
    let current;
    try {
      current = listAll(`repos/${REPO}/issues/${issue.number}/dependencies/blocked_by`).map(
        (i) => i.id,
      );
    } catch (e) {
      console.warn(`  ! cannot read dependencies of #${issue.number}: ${e.stderr || e.message}`);
      continue;
    }
    for (const dep of deps.map((d) => issueOf.get(d)).filter((d) => !current.includes(d.id))) {
      try {
        await write('POST', `repos/${REPO}/issues/${issue.number}/dependencies/blocked_by`, {
          issue_id: dep.id,
        });
        console.log(`  ⛓ #${issue.number} blocked by #${dep.number}`);
      } catch (e) {
        console.warn(`  ! #${issue.number} ← #${dep.number} failed: ${e.stderr || e.message}`);
      }
    }
  }
}

// biome-ignore lint/complexity/noExcessiveCognitiveComplexity: --apply-only path with no tests or dry run to prove a split (#292)
async function syncEpics(issueOf, milestoneNumbers) {
  const issues = listAll(`repos/${REPO}/issues?state=all&labels=${EPIC_LABEL}`);
  for (const [key, milestone] of Object.entries(MILESTONES)) {
    const members = tasks.filter((t) => t.milestone === key && issueOf.has(t.id));
    if (!members.length) {
      continue;
    }
    const title = `[Epic] ${milestone.title}`;
    const body = [
      milestone.description,
      '',
      ...members.map((t) => `- #${issueOf.get(t.id).number} ${t.id} ${t.title}`),
      '',
      `Plan: ${BLOB}/docs/tasks/README.md`,
    ].join('\n');
    let epic = issues.find((i) => i.title === title);
    if (!epic) {
      epic = await write('POST', `repos/${REPO}/issues`, {
        title,
        body,
        labels: [EPIC_LABEL],
        milestone: milestoneNumbers.get(key),
      });
      console.log(`  + epic #${epic.number} ${title}`);
    } else if (epic.body !== body) {
      await write('PATCH', `repos/${REPO}/issues/${epic.number}`, { body });
    }
    let subIssueIds;
    try {
      subIssueIds = listAll(`repos/${REPO}/issues/${epic.number}/sub_issues`).map((i) => i.id);
    } catch (e) {
      console.warn(`  ! cannot read sub-issues of #${epic.number}: ${e.stderr || e.message}`);
      continue;
    }
    for (const issue of members
      .map((t) => issueOf.get(t.id))
      .filter((i) => !subIssueIds.includes(i.id))) {
      try {
        await write('POST', `repos/${REPO}/issues/${epic.number}/sub_issues`, {
          sub_issue_id: issue.id,
        });
      } catch (e) {
        console.warn(
          `  ! sub-issue #${issue.number} → epic #${epic.number} failed: ${e.stderr || e.message}`,
        );
      }
    }
  }
}

console.log(`\nApplying to ${REPO} …`);
await ensureLabels();
const milestoneNumbers = await ensureMilestones();
const issueOf = await upsertIssues(milestoneNumbers);
await linkDependencies(issueOf);
if (EPICS) {
  await syncEpics(issueOf, milestoneNumbers);
}

console.log(`\nDone. ${issueOf.size} task issues in sync.`);
