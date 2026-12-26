import type { Worktree } from './types';

export const baseName = (path: string): string => path.split(/[\\/]/).pop() ?? path;

/** Shortens a commit hash for dense tables; the full value stays in the title. */
export const shortHash = (hash: string, length = 12): string =>
    hash.length > length ? hash.slice(0, length) : hash;

/** Formats a count with the user's thousands separator. */
export const formatCount = (value: number): string => value.toLocaleString();

export const absoluteTime = (value?: string): string =>
    value ? new Date(value).toLocaleString() : '—';

export function relativeTime(value: string | undefined, now: number): string {
    if (!value) return 'never';
    const parsed = Date.parse(value);
    if (Number.isNaN(parsed)) return 'unknown';
    const seconds = Math.max(0, Math.round((now - parsed) / 1000));
    if (seconds < 60) return `${seconds}s ago`;
    const minutes = Math.round(seconds / 60);
    if (minutes < 60) return `${minutes}m ago`;
    const hours = Math.round(minutes / 60);
    if (hours < 24) return `${hours}h ago`;
    return `${Math.round(hours / 24)}d ago`;
}

export function lifecycleTitle(worktree: Worktree): string {
    switch (worktree.setupState) {
        case 'error':
            return worktree.error
                ? `Lifecycle setup failed: ${worktree.error}`
                : 'Lifecycle setup failed';
        case 'none':
            return 'No lifecycle setup recorded for this worktree';
        default:
            return worktree.setup && worktree.setup !== 'setup ok'
                ? `Lifecycle setup applied: ${worktree.setup}`
                : 'Lifecycle setup applied';
    }
}

export function watcherTitle(worktree: Worktree): string {
    if (worktree.watcherError) return worktree.watcherError;
    if (worktree.error) return worktree.error;
    const state = worktree.watcher || worktree.state;
    const interval = worktree.intervalMs ? Math.round(worktree.intervalMs / 1000) : null;
    switch (state) {
        case 'watching':
            return 'Watching for file changes with watchexec';
        case 'polling':
            return interval ? `Polling for changes every ${interval}s` : 'Polling for changes';
        case 'idle':
            return interval
                ? `Idle; hibernated and polling every ${interval}s`
                : 'Idle; hibernated on the slow poll';
        case 'paused':
            return 'Recording is paused';
        case 'error':
            return worktree.error || 'The last snapshot failed';
        case 'setup-error':
            return worktree.error || 'Lifecycle setup failed';
        default:
            return 'Waiting for the first recorder state';
    }
}
