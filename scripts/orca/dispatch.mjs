#!/usr/bin/env node
// PM dispatcher: turns a task's routing (docs/tasks frontmatter + scripts/orca/profiles.json) into Orca commands.
// Dry run by default (prints the commands and writes the rendered brief); --exec runs them. See docs/agents/pm-playbook.md.
//
//   node scripts/orca/dispatch.mjs --start-pm [R0|R1]              launch the Claude PM session in Orca (runs immediately)
//   node scripts/orca/dispatch.mjs --ready [--milestone M1]
//   node scripts/orca/dispatch.mjs CO-014 [--profile <name>] [--run <runId>] [--allow-unmerged] [--ignore-caps] [--redispatch] [--note <file>] [--exec]
//   node scripts/orca/dispatch.mjs CO-014 --review --pr <n> [--reviewer <profile>] [--rereview] [--note <file>] [--exec]
//   node scripts/orca/dispatch.mjs CO-014 --gate --pr <n> [--follow-up] [--skip-ci] [--merge]   --follow-up waives reviews for a PR labelled follow-up; --skip-ci waives a missing `verify` check
//   node scripts/orca/dispatch.mjs CO-014 --cleanup [--exec]       remove the task's worktrees after its workers are released
//   node scripts/orca/dispatch.mjs --docs-gate --pr <n> [--skip-ci] [--merge]   gate a non-task PR (docs, decision records, PM tooling)
//   node scripts/orca/dispatch.mjs --docs-cleanup --pr <n> [--exec]  remove a docs PR's review worktree after its reviewer is released
// Options: --repo <orca repo selector> (default path:<repo root>), --repo-slug owner/name (default: the current GitHub repo).

import { execFileSync } from 'node:child_process';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { basename, join } from 'node:path';
import { api, ghJson, ghText, listAll, listTaskIssues, repoSlug } from '../lib/github.mjs';
import { loadProfiles, loadTasks, ownsPath, ROOT, TASK_LABEL, taskSlug } from '../lib/tasks.mjs';

const CODING_STATUSES = new Set(['status:in-progress', 'status:changes-requested']);
const ACTIVE_STATUSES = new Set([
  ...CODING_STATUSES,
  'status:in-review',
  'status:needs-human',
  'status:blocked',
]);
const PRIORITY_RANK = { P0: 0, P1: 1, P2: 2 };
const PASSING_CHECKS = new Set(['SUCCESS', 'NEUTRAL', 'SKIPPED']);
// Must open the review body. The dispatch id ties the verdict to a real Orca review worker (all agents share one GitHub account).
const REVIEW_MARKER =
  /^\s*<!--\s*outreach-review\s+profile=([\w-]+)\s+verdict=(approve|changes)\s+dispatch=(ctx_\w+)\s*-->/;
const BASE_REF = 'origin/main';
// Shared files any task may touch: the module files and the append-only registries
// (docs/tasks/README.md, conflict rule 2; docs/architecture.md §3).
const SHARED_PATHS = [
  /^go\.mod$/,
  /^go\.sum$/,
  /^internal\/app\/wire\.go$/,
  /^internal\/web\/routes\.go$/,
  /^internal\/web\/nav\.go$/,
  // R2 (docs/tasks/README.md): settings keys, and the fleet's own registries once CO-036/CO-037 create them.
  /^internal\/settings\/defaults\.go$/,
  /^internal\/fleet\/web\/routes\.go$/,
  /^internal\/fleet\/app\/wire\.go$/,
  // R8 (docs/tasks/README.md "R8: the web app"): append-only registries, and shadcn/ui components and npm manifests that any slice may add to after an ask.
  /^cmd\/outreach\/main\.go$/,
  /^internal\/api\/routes\.go$/,
  /^web\/src\/routes\.tsx$/,
  /^web\/src\/nav\.ts$/,
  /^web\/src\/components\/ui\//,
  /^web\/package(-lock)?\.json$/,
];

const args = process.argv.slice(2);
const flag = (name) => args.includes(name);
const option = (name) => (flag(name) ? args[args.indexOf(name) + 1] : undefined);

const tasks = loadTasks();
const profiles = loadProfiles();
const byId = new Map(tasks.map((t) => [t.id, t]));
const orcaRepo = option('--repo') ?? `path:${ROOT}`;

function fail(message) {
  console.error(`✖ ${message}`);
  process.exit(1);
}

function labelNames(issue) {
  return issue.labels.map((l) => (typeof l === 'string' ? l : l.name));
}

const isMerged = (issue) => issue?.state === 'closed' && issue.state_reason === 'completed';
const isActive = (issue) => labelNames(issue).some((l) => ACTIVE_STATUSES.has(l));
const touchesMigrations = (task) =>
  task.owns.some((g) => g === 'internal/store/**' || g.startsWith('internal/store/migrations'));

/** Live map of task id → GitHub issue, matched by the "[CO-xxx]" title prefix that sync-issues.mjs writes. */
function loadTaskIssues(repo) {
  const issues = [...listTaskIssues(repo, TASK_LABEL).values()];
  return new Map(tasks.map((t) => [t.id, issues.find((i) => i.title.startsWith(`[${t.id}]`))]));
}

function issueNumberOf(issues, taskId) {
  const issue =
    issues.get(taskId) ??
    fail(`${taskId} has no GitHub issue yet. Run: node scripts/github/sync-issues.mjs --apply`);
  return issue.number;
}

function renderTemplate(name, values) {
  const template = readFileSync(join(ROOT, 'docs/agents', name), 'utf8');
  return template.replace(/\{\{(\w+)\}\}/g, (_, key) => {
    if (!(key in values)) {
      fail(`template ${name} uses unknown placeholder {{${key}}}`);
    }
    return String(values[key]);
  });
}

// --note appends PM context to the brief itself: a message sent after launch reaches the agent only when its
// first turn ends, which for a reviewer is usually after the review is posted.
function writeBrief(fileName, content) {
  const dir = join(tmpdir(), 'outreach-briefs');
  mkdirSync(dir, { recursive: true });
  const path = join(dir, fileName);
  const note = option('--note');
  writeFileSync(
    path,
    note
      ? `${content.trimEnd()}\n\n## PM context\n\n${readFileSync(note, 'utf8').trim()}\n`
      : content,
  );
  return path;
}

function launchFlags(profileName) {
  const profile = profiles.profiles[profileName] ?? fail(`unknown profile ${profileName}`);
  const support = profiles.agents[profile.agent];
  return [
    '--agent',
    profile.agent,
    ...(profile.model ? ['--model', profile.model] : []),
    ...(profile.effort && support.effort ? ['--effort', profile.effort] : []),
  ];
}

const shellQuote = (s) => (/^[\w@%+=:,./-]+$/.test(s) ? s : `'${s.replace(/'/g, `'\\''`)}'`);

function printCommand(argv) {
  const parts = argv.map((a, i) => {
    if (a === '--spec-file') {
      return '--spec';
    }
    return argv[i - 1] === '--spec-file' ? `"$(cat ${shellQuote(a)})"` : shellQuote(a);
  });
  console.log(`  orca ${parts.join(' ')}`);
}

function findKey(value, key) {
  if (!value || typeof value !== 'object') {
    return undefined;
  }
  if (key in value) {
    return value[key];
  }
  for (const child of Object.values(value)) {
    const found = findKey(child, key);
    if (found !== undefined) {
      return found;
    }
  }
  return undefined;
}

function runOrca(argv) {
  const out = execFileSync('orca', argv, {
    encoding: 'utf8',
    stdio: ['ignore', 'pipe', 'inherit'],
    maxBuffer: 16 * 1024 * 1024,
  });
  const receipt = JSON.parse(out);
  const launch = findKey(receipt, 'launch');
  if (launch) {
    console.log(
      `  launch requested=${JSON.stringify(launch.requested)} effective=${JSON.stringify(launch.effective)}`,
    );
  }
  return receipt;
}

/** Runs (or, in dry-run mode, prints) one orca command. `--spec-file <path>` is expanded to `--spec <contents>`. */
function orca(argv, { exec }) {
  if (!exec) {
    return printCommand(argv);
  }
  const expanded = argv.flatMap((a, i) =>
    a === '--spec-file'
      ? ['--spec']
      : // biome-ignore lint/style/noNestedTernary: scripts/orca/** allows only safe fixes, and this --exec path has no dry run (#292)
        argv[i - 1] === '--spec-file'
        ? [readFileSync(a, 'utf8')]
        : [a],
  );
  return runOrca(expanded);
}

/** New worktrees must start from what is merged on GitHub, not from a stale local main. */
function fetchOrigin() {
  execFileSync('git', ['-C', ROOT, 'fetch', 'origin', '--prune', '--quiet'], { stdio: 'inherit' });
}

function setStatus(repo, issueNumber, status) {
  const issue = api('GET', `repos/${repo}/issues/${issueNumber}`);
  const labels = labelNames(issue).filter((l) => !l.startsWith('status:'));
  api('PATCH', `repos/${repo}/issues/${issueNumber}`, { labels: [...labels, status] });
}

function codingLoad(issues) {
  const load = Object.fromEntries(Object.keys(profiles.agents).map((a) => [a, 0]));
  let migrationTask = null;
  for (const task of tasks) {
    const issue = issues.get(task.id);
    // A merged task's issue is closed but keeps its last status label, so it isn't running.
    if (
      !issue ||
      issue.state === 'closed' ||
      !labelNames(issue).some((l) => CODING_STATUSES.has(l))
    ) {
      continue;
    }
    load[profiles.profiles[task.profile].agent] += 1;
    if (touchesMigrations(task)) {
      migrationTask = task.id;
    }
  }
  return { load, migrationTask };
}

function startPm() {
  const milestone = args.find((a) => /^R\d+$/.test(a)) ?? '';
  const prompt = `/outreach-pm ${milestone}`.trim();
  console.log(
    `Launching the Claude PM in Orca (${launchFlags('pm').slice(1).join(' ')}) with "${prompt}"`,
  );
  runOrca([
    'agent',
    'launch',
    ...launchFlags('pm'),
    '--worktree',
    `path:${ROOT}`,
    '--prompt',
    prompt,
    '--focus',
    '--json',
  ]);
}

function showReady(repo) {
  const issues = loadTaskIssues(repo);
  const { load, migrationTask } = codingLoad(issues);
  const milestone = option('--milestone');
  const ready = tasks
    .filter(
      (t) =>
        (!milestone || t.milestone === milestone) &&
        issues.get(t.id)?.state === 'open' &&
        !isActive(issues.get(t.id)),
    )
    .filter((t) => t.depends_on.every((d) => isMerged(issues.get(d))))
    .sort(
      (a, b) =>
        a.milestone.localeCompare(b.milestone) ||
        a.wave - b.wave ||
        PRIORITY_RANK[a.priority] - PRIORITY_RANK[b.priority],
    );

  const missing = tasks.filter((t) => !issues.get(t.id)).length;
  if (missing) {
    console.log(
      `⚠ ${missing} tasks have no GitHub issue. Run: node scripts/github/sync-issues.mjs --apply\n`,
    );
  }
  const capacity = Object.entries(profiles.concurrency)
    .map(([agent, cap]) => `${agent} ${load[agent]}/${cap}`)
    .join(' · ');
  console.log(`Capacity: ${capacity} · migration in flight: ${migrationTask ?? 'none'}\n`);
  if (!ready.length) {
    return console.log('No ready tasks.');
  }
  for (const t of ready) {
    const agent = profiles.profiles[t.profile].agent;
    const blockers = [
      load[agent] >= profiles.concurrency[agent] ? `${agent} at cap` : null,
      migrationTask && touchesMigrations(t) ? `waits for ${migrationTask} (migrations)` : null,
    ].filter(Boolean);
    console.log(
      `  ${t.id} ${t.milestone} w${t.wave} ${t.priority} ${t.difficulty} ${t.profile.padEnd(17)} ${t.title}${blockers.length ? `  ⏸ ${blockers.join(', ')}` : ''}`,
    );
  }
}

function dispatchProblems(task, issues, profileName) {
  const own = issues.get(task.id);
  const unmerged = task.depends_on.filter((d) => !isMerged(issues.get(d)));
  const { load, migrationTask } = codingLoad(issues);
  const agent = profiles.profiles[profileName].agent;
  return [
    own ? null : `issue for ${task.id} not found on GitHub (run sync-issues.mjs --apply)`,
    unmerged.length && !flag('--allow-unmerged')
      ? `dependencies not merged: ${unmerged.join(', ')} (merge gate, playbook §5)`
      : null,
    own && isActive(own) && !flag('--redispatch')
      ? `${task.id} is already active; use --redispatch to re-route it`
      : null,
    load[agent] >= profiles.concurrency[agent] && !flag('--ignore-caps')
      ? `${agent} is at its concurrency cap (${profiles.concurrency[agent]})`
      : null,
    migrationTask && migrationTask !== task.id && touchesMigrations(task)
      ? `${migrationTask} is changing migrations; dispatch ${task.id} after it merges`
      : null,
  ].filter(Boolean);
}

function dispatchImplementer(task, repo, exec) {
  const issues = loadTaskIssues(repo);
  const profileName = option('--profile') ?? task.profile;
  const problems = dispatchProblems(task, issues, profileName);
  if (problems.length && exec) {
    fail(problems.join('\n  '));
  }
  for (const p of problems) {
    console.warn(`⚠ ${p}`);
  }
  const issue = issues.get(task.id)?.number ?? '<issue>';
  const slug = taskSlug(task);
  const branch = `${task.id.toLowerCase()}/${slug}`;
  const brief = renderTemplate('implementer-brief.md', {
    id: task.id,
    title: task.title,
    profile: profileName,
    difficulty: task.difficulty,
    issue,
    branch,
    file: task.file,
    owns: task.owns.map((p) => `\`${p}\``).join(', '),
    body: task.body,
  });
  const briefPath = writeBrief(`${task.id}.md`, brief);
  console.log(
    `${exec ? 'Dispatching' : 'Dry run for'} ${task.id} → ${profileName} (brief: ${briefPath})`,
  );

  if (!flag('--redispatch')) {
    if (exec) {
      fetchOrigin();
    }
    orca(
      [
        'worktree',
        'create',
        '--repo',
        orcaRepo,
        '--name',
        `${task.id.toLowerCase()}-${slug}`,
        '--issue',
        String(issue),
        '--branch',
        branch,
        '--base-branch',
        BASE_REF,
        '--setup',
        'run',
        '--json',
      ],
      { exec },
    );
  }
  orca(
    [
      'orchestration',
      'worker-start',
      '--spec-file',
      briefPath,
      '--task-title',
      `${task.id} ${task.title}`,
      '--worktree',
      `issue:${issue}`,
      ...launchFlags(profileName),
      ...(option('--run') ? ['--run', option('--run')] : []),
      '--json',
    ],
    { exec },
  );

  if (!exec) {
    return console.log('\nRe-run with --exec to launch.');
  }
  setStatus(repo, issue, 'status:in-progress');
  const { agent, model, effort } = profiles.profiles[profileName];
  ghText([
    'issue',
    'comment',
    String(issue),
    '--body',
    `🤖 Dispatched to **${agent}** · \`${model}\`${effort ? ` @ ${effort}` : ''} (profile \`${profileName}\`) on branch \`${branch}\`.`,
  ]);
}

const reviewBranch = (task, reviewer) => `review/${task.id.toLowerCase()}-${reviewer}`;

// GitHub computes mergeability lazily. Report it before MERGE_OK, so a conflict never reaches `gh pr merge`.
function mergeableProblems(pr) {
  if (pr.mergeable === 'CONFLICTING') {
    return [
      `PR conflicts with ${BASE_REF}: the implementer rebases, then it's re-reviewed if the gate needs a review`,
    ];
  }
  if (pr.mergeable === 'UNKNOWN') {
    return ['GitHub is still computing mergeability; re-run the gate in a minute'];
  }
  return [];
}

// A re-review can find its worktree detached (the reviewer synced with `git reset --hard FETCH_HEAD` at a
// commit, or Orca left it so), and `branch:` then matches nothing. Fall back to the worktree's folder.
function reviewWorktreeSelector(task, reviewer) {
  const branch = reviewBranch(task, reviewer);
  const folder = `${task.id.toLowerCase()}-review-${reviewer}`;
  const worktree = listWorktrees().find((w) => w.branch === branch || basename(w.path) === folder);
  return worktree && worktree.branch !== branch ? `path:${worktree.path}` : `branch:${branch}`;
}

function dispatchReviewers(task, repo, exec) {
  const prNumber = option('--pr') ?? fail('--review needs --pr <number>');
  const pr = ghJson(['pr', 'view', prNumber, '--json', 'headRefName']);
  const issue = issueNumberOf(loadTaskIssues(repo), task.id);
  const reviewers = option('--reviewer') ? [option('--reviewer')] : requiredReviewers(task);
  if (!reviewers.length) {
    console.log(
      `${task.id} (${task.difficulty}) has no review agents; run --gate --pr ${prNumber} once CI is green.`,
    );
    return;
  }
  if (exec) {
    fetchOrigin();
  }
  for (const reviewer of reviewers) {
    const branch = reviewBranch(task, reviewer);
    const brief = renderTemplate('review-prompt.md', {
      id: task.id,
      pr: prNumber,
      reviewer,
      difficulty: task.difficulty,
      file: task.file,
      issue,
      owns: task.owns.map((p) => `\`${p}\``).join(', '),
      head: pr.headRefName,
    });
    const briefPath = writeBrief(`${task.id}-review-${reviewer}.md`, brief);
    console.log(
      `${exec ? 'Dispatching' : 'Dry run for'} review of PR #${prNumber} → ${reviewer} (brief: ${briefPath})`,
    );
    // Reviewers get their own worktree at the PR head: the PR branch itself is checked out in the implementer's worktree.
    if (!flag('--rereview')) {
      orca(
        [
          'worktree',
          'create',
          '--repo',
          orcaRepo,
          '--name',
          `${task.id.toLowerCase()}-review-${reviewer}`,
          '--pr',
          prNumber,
          '--branch',
          branch,
          '--base-branch',
          `origin/${pr.headRefName}`,
          '--setup',
          'run',
          '--json',
        ],
        { exec },
      );
    }
    orca(
      [
        'orchestration',
        'worker-start',
        '--spec-file',
        briefPath,
        '--task-title',
        `Review ${task.id} PR #${prNumber} (${reviewer})`,
        '--worktree',
        reviewWorktreeSelector(task, reviewer),
        ...launchFlags(reviewer),
        ...(option('--run') ? ['--run', option('--run')] : []),
        '--json',
      ],
      { exec },
    );
  }
  if (exec) {
    setStatus(repo, issue, 'status:in-review');
  } else {
    console.log('\nRe-run with --exec to launch.');
  }
}

/** Removes the implementer and review worktrees (Orca also deletes their local branches). Release the workers first. */
function cleanup(task, repo, exec) {
  const issue = issueNumberOf(loadTaskIssues(repo), task.id);
  removeWorktree(['--worktree', `issue:${issue}`], exec);
  const id = task.id.toLowerCase();
  // Matched by name, not task.reviewers: a --reviewer override isn't in the task file, and a re-review can leave
  // the worktree detached.
  removeReviews(
    ({ branch, path }) =>
      branch.startsWith(`review/${id}-`) || basename(path).startsWith(`${id}-review-`),
    exec,
  );
  if (!exec) {
    console.log('\nRe-run with --exec to remove.');
  }
}

function docsCleanup(exec) {
  const prNumber = option('--pr') ?? fail('--docs-cleanup needs --pr <number>');
  if (!/^\d+$/.test(prNumber)) {
    fail(`--pr must be a number, got ${prNumber}`);
  }
  // Also catches a suffixed leftover (review/pr-<n>-2) without letting pr-14 match pr-141.
  const branchRe = new RegExp(`^review/pr-${prNumber}(-\\d+)?$`);
  const folderRe = new RegExp(`^pr${prNumber}-review(-\\d+)?$`);
  removeReviews(({ branch, path }) => branchRe.test(branch) || folderRe.test(basename(path)), exec);
  if (!exec) {
    console.log('\nRe-run with --exec to remove.');
  }
}

function removeWorktree(target, exec) {
  const args = ['worktree', 'rm', ...target, '--json'];
  if (!exec) {
    return printCommand(args);
  }
  try {
    runOrca(args);
    console.log(`  removed ${target[1]}`);
  } catch {
    console.log(`  ${target[1]}: not removed (nothing there, or its worker still holds it)`);
  }
}

function removeReviews(isReview, exec) {
  for (const { path } of listWorktrees().filter(isReview)) {
    // Review branches are local scratch. A leftover one makes the next review's `worktree create` pick a
    // suffixed branch (review/…-2), which the dispatcher's `branch:` selector then can't find.
    removeWorktree(['--worktree', `path:${path}`, '--delete-branch'], exec);
  }
  // Removing a detached worktree leaves its branch behind. Skip a branch still checked out somewhere:
  // its worktree removal failed or hasn't finished, and git would refuse the delete.
  const checkedOut = new Set(listWorktrees().map((w) => w.branch));
  const branches = execFileSync(
    'git',
    ['-C', ROOT, 'for-each-ref', '--format=%(refname:short)', 'refs/heads/review/'],
    { encoding: 'utf8' },
  )
    .split('\n')
    .filter((branch) => branch && isReview({ branch, path: '' }));
  for (const branch of branches.filter((b) => exec && checkedOut.has(b))) {
    console.log(`  ${branch}: kept (still checked out; re-run cleanup once its worktree is gone)`);
  }
  for (const branch of branches.filter((b) => !exec || !checkedOut.has(b))) {
    if (!exec) {
      console.log(`  git branch -D ${branch} (if still present)`);
      continue;
    }
    try {
      execFileSync('git', ['-C', ROOT, 'branch', '-D', '--quiet', branch], { stdio: 'inherit' });
      console.log(`  deleted branch ${branch}`);
    } catch {
      console.log(`  ${branch}: not deleted`);
    }
  }
}

function listWorktrees() {
  return execFileSync('git', ['-C', ROOT, 'worktree', 'list', '--porcelain'], { encoding: 'utf8' })
    .trim()
    .split('\n\n')
    .map((block) => ({
      path: block.match(/^worktree (.+)$/m)?.[1] ?? '',
      branch: block.match(/^branch refs\/heads\/(.+)$/m)?.[1] ?? '',
    }));
}

function checkProblems(rollup) {
  const pending = rollup.filter((c) => c.__typename === 'CheckRun' && c.status !== 'COMPLETED');
  const failing = rollup.filter(
    (c) => !pending.includes(c) && !PASSING_CHECKS.has(c.conclusion || c.state),
  );
  return [
    ...pending.map((c) => `check pending: ${c.name}`),
    ...failing.map((c) => `check failing: ${c.name ?? c.context} (${c.conclusion || c.state})`),
  ];
}

function orcaJson(argv) {
  try {
    return JSON.parse(
      execFileSync('orca', argv, {
        encoding: 'utf8',
        stdio: ['ignore', 'pipe', 'pipe'],
        maxBuffer: 16 * 1024 * 1024,
      }),
    );
  } catch {
    return { ok: false };
  }
}

/** A verdict counts only if its dispatch is an Orca review worker for this exact PR and reviewer that settled successfully. */
function reviewDispatchProblem(task, prNumber, reviewer, dispatchId) {
  // Orca prints a concise view unless --full; the checks below read the full record's dispatch, projection and task_title.
  const worker = orcaJson([
    'orchestration',
    'worker-show',
    '--dispatch',
    dispatchId,
    '--full',
    '--json',
  ]);
  if (!worker.ok) {
    return `${reviewer}: dispatch ${dispatchId} is unknown to Orca`;
  }
  const tasks =
    orcaJson([
      'orchestration',
      'task-list',
      ...(option('--run') ? ['--run', option('--run')] : []),
      '--full',
      '--json',
    ]).result?.tasks ?? [];
  const reviewTask = tasks.find((t) => t.id === worker.result?.dispatch?.taskId);
  const title = reviewTask?.task_title ?? '';
  if (
    title !== `Review ${task.id} PR #${prNumber} (${reviewer})` &&
    title !== `Re-review ${task.id} PR #${prNumber} (${reviewer})`
  ) {
    return `${reviewer}: dispatch ${dispatchId} is not this PR's review`;
  }
  if (worker.result?.projection?.outcome !== 'succeeded') {
    return `${reviewer}: review dispatch ${dispatchId} has not settled successfully`;
  }
  return null;
}

// Review profiles in ascending level. A review at the required level or above satisfies the gate, so a D3 task
// escalated to claude-xhigh can be reviewed by claude-review-xhigh (routing.md, "same level as the implementer").
const REVIEW_LEVELS = ['claude-review-high', 'claude-review-xhigh'];

/** Only reviewers a task file names explicitly; no difficulty assigns any by default (Riyan, 2026-11-06). */
function requiredReviewers(task) {
  return task.reviewers;
}

function satisfies(actual, required) {
  if (actual === required) {
    return true;
  }
  const [a, r] = [REVIEW_LEVELS.indexOf(actual), REVIEW_LEVELS.indexOf(required)];
  return a >= 0 && r >= 0 && a >= r;
}

function reviewProblems(task, repo, prNumber, headSha) {
  const reviews = listAll(`repos/${repo}/pulls/${prNumber}/reviews`)
    .map((r) => ({ ...r, marker: r.body?.match(REVIEW_MARKER) }))
    .filter((r) => r.marker && r.submitted_at)
    .sort((a, b) => a.submitted_at.localeCompare(b.submitted_at));
  const claims = reviews.map((r) => r.marker[3]);
  const reused = [...new Set(claims.filter((id, i) => claims.indexOf(id) !== i))].map(
    (id) => `several reviews cite dispatch ${id}`,
  );
  return [
    ...reused,
    ...requiredReviewers(task).flatMap((reviewer) => {
      const latest = reviews.filter((r) => satisfies(r.marker[1], reviewer)).at(-1);
      if (!latest) {
        return [`no review from ${reviewer}`];
      }
      if (latest.commit_id !== headSha) {
        return [`review from ${reviewer} predates the latest commit`];
      }
      if (latest.marker[2] !== 'approve') {
        return [`${reviewer} requested changes`];
      }
      return [reviewDispatchProblem(task, prNumber, latest.marker[1], latest.marker[3])].filter(
        Boolean,
      );
    }),
  ];
}

/** True once ci.yml exists on main (CO-001 adds it). */
function ciConfigured(repo) {
  try {
    api('GET', `repos/${repo}/contents/.github/workflows/ci.yml?ref=main`);
    return true;
  } catch (e) {
    if (!/HTTP 404|Not Found/.test(String(e.stderr ?? e.message))) {
      throw e;
    }
    return false;
  }
}

// Other apps (GitGuardian) report checks too, so a non-empty rollup doesn't prove CI ran: an Actions
// startup_failure creates no check run at all. Once ci.yml is on main, require its `verify` check by name.
// --skip-ci waives only a missing `verify` (owner, 2026-11-15, until Actions billing is added); a failing one still blocks.
function ciProblems(repo, rollup) {
  const blockers = checkProblems(rollup);
  if (!ciConfigured(repo)) {
    return {
      blockers,
      notes: ['no CI on main yet (ci.yml arrives with CO-001): relying on local `make verify` runs'],
    };
  }
  if (rollup.some((c) => c.name === 'verify')) {
    return { blockers, notes: [] };
  }
  return flag('--skip-ci')
    ? {
        blockers,
        notes: ["CI skipped (owner, 2026-11-15): relying on the implementer's local `make verify`"],
      }
    : {
        blockers: [...blockers, 'required check `verify` did not run (Actions startup_failure?)'],
        notes: [],
      };
}

function mergePullRequest(repo, prNumber, headRefName, headSha) {
  try {
    // --match-head-commit refuses the merge if anything was pushed after the gate checked the reviewed commit.
    ghText(['pr', 'merge', prNumber, '--squash', '--match-head-commit', headSha]);
  } catch (e) {
    fail(
      `merge failed (likely a conflict with main): ${String(e.stderr ?? e.message).trim()}\n  → ask the implementer to rebase on ${BASE_REF} and push, then re-review with --review --rereview`,
    );
  }
  try {
    api('DELETE', `repos/${repo}/git/refs/heads/${headRefName}`);
  } catch (e) {
    console.warn(
      `  (remote branch ${headRefName} not deleted: ${String(e.stderr ?? e.message).trim()})`,
    );
  }
  try {
    execFileSync('git', ['-C', ROOT, 'pull', '--ff-only', '--quiet', 'origin', 'main'], {
      stdio: 'inherit',
    });
  } catch {
    console.warn('  (could not fast-forward the PM checkout; run `git pull --ff-only` on main)');
  }
  console.log(`  merged PR #${prNumber}`);
}

/** All changed paths via the REST endpoint (gh pr view's `files` stops at 100). Renames count both sides, so moving a file out of scope is caught. */
function changedFiles(repo, prNumber) {
  return listAll(`repos/${repo}/pulls/${prNumber}/files`).flatMap((f) =>
    f.previous_filename ? [f.filename, f.previous_filename] : [f.filename],
  );
}

// Follow-up PRs merge without review agents (Riyan, 2026-11-05). The PR's `follow-up` label is what records the
// waiver on GitHub, so the flag alone never skips a review.
function followUpProblems(pr) {
  return (pr.labels ?? []).some((l) => l.name === 'follow-up')
    ? []
    : ['--follow-up needs the PR labelled follow-up'];
}

// With CI skipped, nothing builds a PR merged with the current main, so the implementer's local `make verify` only counts if
// it ran on top of that main: the PR head must contain origin/main (#79: two PRs that each passed alone broke main together).
function behindMainProblems(pr) {
  if (!flag('--skip-ci')) {
    return [];
  }
  try {
    fetchOrigin();
    execFileSync('git', ['-C', ROOT, 'fetch', 'origin', pr.headRefName, '--quiet'], { stdio: 'ignore' });
    execFileSync('git', ['-C', ROOT, 'merge-base', '--is-ancestor', BASE_REF, pr.headRefOid], { stdio: 'ignore' });
    return [];
  } catch {
    return [
      `branch does not contain the current ${BASE_REF}: with CI skipped, the implementer rebases, re-runs make verify and pushes`,
    ];
  }
}

function gate(task, repo) {
  const prNumber = option('--pr') ?? fail('--gate needs --pr <number>');
  const followUp = flag('--follow-up');
  const pr = ghJson([
    'pr',
    'view',
    prNumber,
    '--json',
    'state,isDraft,mergeable,headRefOid,headRefName,statusCheckRollup,closingIssuesReferences,labels',
  ]);
  const issue = issueNumberOf(loadTaskIssues(repo), task.id);
  const ci = ciProblems(repo, pr.statusCheckRollup ?? []);
  const outOfScope = changedFiles(repo, prNumber).filter(
    (p) => !ownsPath(task, p) && !SHARED_PATHS.some((r) => r.test(p)),
  );
  const blockers = [
    ...(pr.state === 'OPEN' ? [] : [`PR is ${pr.state}`]),
    ...(pr.isDraft ? ['PR is a draft'] : []),
    ...mergeableProblems(pr),
    ...((pr.closingIssuesReferences ?? []).some((r) => r.number === issue)
      ? []
      : [`PR does not close #${issue}`]),
    ...ci.blockers,
    ...behindMainProblems(pr),
    ...outOfScope.map((p) => `outside owns: ${p}`),
    ...(followUp ? followUpProblems(pr) : reviewProblems(task, repo, prNumber, pr.headRefOid)),
  ];
  const notes = [
    ...ci.notes,
    ...(followUp ? ['reviews waived: follow-up PR (Riyan, 2026-11-05)'] : []),
  ];
  const report = (verdict, lines) =>
    console.log(`${verdict} ${task.id} PR #${prNumber}${lines.map((l) => `\n  - ${l}`).join('')}`);
  if (blockers.length) {
    report('BLOCKED', [...blockers, ...notes]);
    process.exit(1);
  }
  if (profiles.difficulty[task.difficulty].humanApproval) {
    report('NEEDS_HUMAN', [
      `${task.difficulty} has humanApproval enabled in profiles.json`,
      ...notes,
    ]);
    process.exit(2);
  }
  report('MERGE_OK', notes);
  if (!flag('--merge')) {
    return console.log(`  re-run with --merge to squash-merge PR #${prNumber}`);
  }
  mergePullRequest(repo, prNumber, pr.headRefName, pr.headRefOid);
  console.log(
    `  Next: release the implementer and reviewer workers, then: node scripts/orca/dispatch.mjs ${task.id} --cleanup --exec`,
  );
}

// Non-task PRs: CI and the docs-path check always apply. Anything outside these paths (apps, packages, workflows,
// .claude permissions) must be a task PR.
const DOCS_GATE_PATHS = [
  /^docs\//,
  /^README\.md$/,
  /^AGENTS\.md$/,
  /^CLAUDE\.md$/,
  /^scripts\/orca\//,
  // PM task tooling (task-file parsing, issue sync) is gate tooling too.
  /^scripts\/lib\/tasks(\.test)?\.mjs$/,
  /^scripts\/github\//,
  /^\.claude\/skills\//,
  // Design mockups are documents: static pages and screenshots, no product code.
  /^design\//,
];
// No review agents for any PR, task or docs (Riyan, 2026-11-06): CI, scope and mergeability are the gate.

function docsGate(repo) {
  const prNumber = option('--pr') ?? fail('--docs-gate needs --pr <number>');
  const pr = ghJson([
    'pr',
    'view',
    prNumber,
    '--json',
    'state,isDraft,mergeable,headRefOid,headRefName,statusCheckRollup',
  ]);
  const ci = ciProblems(repo, pr.statusCheckRollup ?? []);
  const files = changedFiles(repo, prNumber);
  const blockers = [
    ...(pr.state === 'OPEN' ? [] : [`PR is ${pr.state}`]),
    ...(pr.isDraft ? ['PR is a draft'] : []),
    ...mergeableProblems(pr),
    ...ci.blockers,
    ...files
      .filter((p) => !DOCS_GATE_PATHS.some((r) => r.test(p)))
      .map((p) => `not a docs or PM-tooling path (use a task PR): ${p}`),
  ];
  const report = (verdict, lines) =>
    console.log(`${verdict} PR #${prNumber}${lines.map((l) => `\n  - ${l}`).join('')}`);
  if (blockers.length) {
    report('BLOCKED', [...blockers, ...ci.notes]);
    process.exit(1);
  }
  report('MERGE_OK', ci.notes);
  if (!flag('--merge')) {
    return console.log(`  re-run with --merge to squash-merge PR #${prNumber}`);
  }
  mergePullRequest(repo, prNumber, pr.headRefName, pr.headRefOid);
}

if (flag('--start-pm')) {
  startPm();
} else {
  const repo = repoSlug(option('--repo-slug'));
  if (flag('--ready')) {
    showReady(repo);
  } else if (flag('--docs-gate')) {
    docsGate(repo);
  } else if (flag('--docs-cleanup')) {
    docsCleanup(flag('--exec'));
  } else {
    const taskId =
      args.find((a) => /^CO-\d{3}$/.test(a)) ??
      fail('usage: see the header of scripts/orca/dispatch.mjs');
    const task = byId.get(taskId) ?? fail(`unknown task ${taskId}`);
    if (flag('--gate')) {
      gate(task, repo);
    } else if (flag('--review')) {
      dispatchReviewers(task, repo, flag('--exec'));
    } else if (flag('--cleanup')) {
      cleanup(task, repo, flag('--exec'));
    } else {
      dispatchImplementer(task, repo, flag('--exec'));
    }
  }
}
