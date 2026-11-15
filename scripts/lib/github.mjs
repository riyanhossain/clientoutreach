// Thin wrappers over the `gh` CLI. Every call uses argv arrays, never a shell, so task text can't inject commands.
import { execFileSync } from 'node:child_process';

const MAX_BUFFER = 32 * 1024 * 1024;

export function ghText(args, input) {
  return execFileSync('gh', args, {
    input,
    encoding: 'utf8',
    stdio: ['pipe', 'pipe', 'pipe'],
    maxBuffer: MAX_BUFFER,
  }).trim();
}

export function ghJson(args, input) {
  const out = ghText(args, input);
  return out ? JSON.parse(out) : null;
}

export function api(method, path, body) {
  const args = ['api', '-X', method, path, ...(body ? ['--input', '-'] : [])];
  return ghJson(args, body ? JSON.stringify(body) : undefined);
}

/** Fetches every page of a REST list endpoint (gh's --paginate concatenates raw arrays, so page manually). */
export function listAll(path) {
  const items = [];
  for (let page = 1; ; page++) {
    const separator = path.includes('?') ? '&' : '?';
    const batch = api('GET', `${path}${separator}per_page=100&page=${page}`);
    items.push(...batch);
    if (batch.length < 100) {
      return items;
    }
  }
}

export function repoSlug(override) {
  return override ?? ghText(['repo', 'view', '--json', 'nameWithOwner', '-q', '.nameWithOwner']);
}

/** Issues carrying the task label, keyed by number, excluding pull requests. */
export function listTaskIssues(repo, label) {
  const issues = listAll(`repos/${repo}/issues?state=all&labels=${encodeURIComponent(label)}`);
  return new Map(issues.filter((i) => !i.pull_request).map((i) => [i.number, i]));
}
