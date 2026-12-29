import type { GitOperation } from './git';

const terminalStates = new Set(['succeeded', 'failed', 'rejected', 'conflicted', 'cancelled']);

export function isTerminalOperation(operation: GitOperation): boolean {
    return terminalStates.has(operation.state);
}

export function isActiveOperation(operation: GitOperation): boolean {
    return !isTerminalOperation(operation);
}

const kindLabels: Record<string, string> = {
    stage: 'Stage',
    unstage: 'Unstage',
    revert: 'Revert',
    ignore: 'Ignore',
    'partial-stage': 'Stage lines',
    'partial-unstage': 'Unstage lines',
    commit: 'Commit',
    amend: 'Amend',
    merge: 'Merge',
    'merge-abort': 'Abort merge',
    squash: 'Squash',
    'squash-abort': 'Abort squash',
    combine: 'Combine',
    'commit-delete': 'Delete commit',
    tag: 'Create tag',
    'tag-push': 'Push tag',
    'tag-delete': 'Delete tag',
    fetch: 'Fetch',
    pull: 'Pull',
    push: 'Push',
    'push-all': 'Push all',
    'worktree-delete': 'Delete worktree',
    'branch-delete': 'Delete branch',
};

export function operationKindLabel(kind: string): string {
    return kindLabels[kind] ?? kind;
}

// The inline text of an operation. The status document carries a bounded
// preview, so this is never the complete output; the details dialog fetches
// that on demand.
export function operationText(operation: GitOperation): string {
    const output = (operation.output ?? '').trim();
    if (output) return output;
    const error = (operation.error ?? '').trim();
    if (error) return error;
    return isTerminalOperation(operation) ? 'No output.' : 'Waiting for output…';
}

// A stable, layout-safe excerpt: at most a few lines and characters. The
// inline views use this so a failing hook cannot grow the page.
export function operationExcerpt(operation: GitOperation, lines = 2, maxChars = 400): string {
    const text = operationText(operation);
    const selected = text.split('\n').slice(0, lines).join('\n');
    const trimmed = selected.trimEnd();
    if (trimmed.length <= maxChars) return trimmed;
    return `${trimmed.slice(0, maxChars).trimEnd()}…`;
}

export function operationDuration(operation: GitOperation, now: number): string {
    const started = Date.parse(operation.startedAt ?? '');
    if (Number.isNaN(started)) return '';
    const finished = operation.finishedAt ? Date.parse(operation.finishedAt) : now;
    if (Number.isNaN(finished)) return '';
    const seconds = Math.max(0, Math.round((finished - started) / 1000));
    if (seconds < 60) return `${seconds}s`;
    const minutes = Math.floor(seconds / 60);
    const rest = seconds % 60;
    return rest > 0 ? `${minutes}m ${rest}s` : `${minutes}m`;
}

export function operationTimestamp(value?: string): string {
    if (!value) return '';
    const parsed = Date.parse(value);
    if (Number.isNaN(parsed)) return value;
    return new Date(parsed).toLocaleString();
}
