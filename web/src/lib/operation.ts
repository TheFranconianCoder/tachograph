import type { GitOperation } from './git';

const terminalStates = new Set(['succeeded', 'failed', 'rejected', 'conflicted', 'cancelled']);

export function isTerminalOperation(operation: GitOperation): boolean {
    return terminalStates.has(operation.state);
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
