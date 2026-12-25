// Loads docs/tasks/CO-*.md and scripts/orca/profiles.json, and validates the task graph.
// Shared by scripts/github/sync-issues.mjs and scripts/orca/dispatch.mjs.
import { readdirSync, readFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

export const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '../..');
export const TASKS_DIR = join(ROOT, 'docs/tasks');
export const PROFILES_FILE = join(ROOT, 'scripts/orca/profiles.json');
export const TASK_LABEL = 'outreach-task';

const REQUIRED_KEYS = [
  'id',
  'title',
  'milestone',
  'wave',
  'priority',
  'size',
  'area',
  'difficulty',
  'profile',
  'reviewers',
  'depends_on',
  'owns',
];
const LIST_KEYS = new Set(['depends_on', 'owns', 'reviewers']);
// Releases from docs/PRD.md §9.
const MILESTONES = new Set(['R0', 'R1', 'R2', 'R3', 'R4', 'R5', 'R6', 'R7', 'R8', 'R9', 'R10', 'R11']);

function parseFrontmatter(text, file) {
  const match = text.match(/^---\n([\s\S]*?)\n---\n?([\s\S]*)$/);
  if (!match) {
    throw new Error(`${file}: missing frontmatter`);
  }
  const meta = {};
  for (const line of match[1].split('\n').filter((l) => l.trim())) {
    const colon = line.indexOf(':');
    if (colon < 0) {
      throw new Error(`${file}: bad frontmatter line "${line}"`);
    }
    const key = line.slice(0, colon).trim();
    const raw = line.slice(colon + 1).trim();
    meta[key] = LIST_KEYS.has(key)
      ? raw
          .replace(/^\[|\]$/g, '')
          .split(',')
          .map((s) => s.trim())
          .filter(Boolean)
      : raw;
  }
  const missing = REQUIRED_KEYS.filter((k) => meta[k] === undefined);
  if (missing.length) {
    throw new Error(`${file}: frontmatter missing ${missing.join(', ')}`);
  }
  return { ...meta, wave: Number(meta.wave), body: match[2].trim(), file };
}

export function loadTasks() {
  return readdirSync(TASKS_DIR)
    .filter((f) => /^CO-\d{3}-.+\.md$/.test(f))
    .sort()
    .map((f) => parseFrontmatter(readFileSync(join(TASKS_DIR, f), 'utf8'), f));
}

export function loadProfiles() {
  return JSON.parse(readFileSync(PROFILES_FILE, 'utf8'));
}

/** "CO-014-core-services.md" → "core-services". */
export function taskSlug(task) {
  return task.file.replace(/^CO-\d{3}-/, '').replace(/\.md$/, '');
}

export function globToRegExp(glob) {
  const pattern = glob
    .replace(/[.+^${}()|[\]\\]/g, '\\$&')
    .replace(/\*\*\/?/g, '\u0000')
    .replace(/\*/g, '[^/]*')
    .replaceAll('\u0000', '.*');
  return new RegExp(`^${pattern}$`);
}

export function ownsPath(task, path) {
  return task.owns.some((glob) => globToRegExp(glob).test(path));
}

function computeLevels(byId) {
  const levels = new Map();
  const visit = (id, stack) => {
    if (levels.has(id)) {
      return levels.get(id);
    }
    if (stack.includes(id)) {
      throw new Error(`dependency cycle: ${[...stack, id].join(' → ')}`);
    }
    const deps = byId.get(id).depends_on.filter((d) => byId.has(d));
    const level = deps.length ? 1 + Math.max(...deps.map((d) => visit(d, [...stack, id]))) : 0;
    levels.set(id, level);
    return level;
  };
  for (const id of byId.keys()) {
    visit(id, []);
  }
  return levels;
}

// biome-ignore lint/complexity/noExcessiveCognitiveComplexity: scripts/lib has no tests yet to prove a split safe (#292)
function ownershipOverlaps(tasks) {
  const prefix = (glob) => glob.replace(/\*.*$/, '').replace(/\/$/, '');
  const overlaps = [];
  for (const a of tasks) {
    for (const b of tasks) {
      // The original build (M*) and the re-architecture (R*) number their waves separately and never run side by side.
      if (a.id >= b.id || a.wave !== b.wave || a.milestone[0] !== b.milestone[0]) {
        continue;
      }
      for (const pa of a.owns) {
        for (const pb of b.owns) {
          const [x, y] = [prefix(pa), prefix(pb)];
          if (x && y && (x === y || x.startsWith(`${y}/`) || y.startsWith(`${x}/`))) {
            overlaps.push(`wave ${a.wave}: ${a.id} owns "${pa}" overlapping ${b.id} "${pb}"`);
          }
        }
      }
    }
  }
  return overlaps;
}

// biome-ignore lint/complexity/noExcessiveCognitiveComplexity: scripts/lib has no tests yet to prove a split safe (#292)
export function validateTasks(tasks, profiles) {
  const errors = [];
  const byId = new Map(tasks.map((t) => [t.id, t]));
  if (byId.size !== tasks.length) {
    errors.push('duplicate task ids');
  }
  for (const t of tasks) {
    if (!MILESTONES.has(t.milestone)) {
      errors.push(`${t.id}: unknown milestone ${t.milestone}`);
    }
    if (!profiles.difficulty[t.difficulty]) {
      errors.push(`${t.id}: unknown difficulty ${t.difficulty}`);
    }
    for (const p of [t.profile, ...t.reviewers]) {
      if (!profiles.profiles[p]) {
        errors.push(`${t.id}: unknown profile ${p}`);
      }
    }
    for (const d of t.depends_on) {
      if (!byId.has(d)) {
        errors.push(`${t.id}: unknown dependency ${d}`);
      }
    }
  }
  if (errors.length) {
    return { errors, warnings: [] };
  }

  const warnings = [];
  try {
    const levels = computeLevels(byId);
    for (const t of tasks) {
      if (levels.get(t.id) !== t.wave) {
        warnings.push(`${t.id}: wave ${t.wave} but dependencies imply ${levels.get(t.id)}`);
      }
    }
  } catch (e) {
    errors.push(e.message);
  }
  warnings.push(...ownershipOverlaps(tasks));
  return { errors, warnings };
}
