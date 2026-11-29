<script lang="ts">
    import type { GitOperation } from '../lib/git';

    interface Props {
        operations: GitOperation[];
        now: number;
        onCancel: (id: string) => void;
    }

    const { operations, now, onCancel }: Props = $props();

    const terminalStates = new Set(['succeeded', 'failed', 'rejected', 'conflicted', 'cancelled']);
    const newest = $derived(operations.slice(-3).reverse());

    function elapsed(operation: GitOperation): string {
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

    function tone(operation: GitOperation): string {
        switch (operation.state) {
            case 'running':
            case 'queued':
                return 'ref--local';
            case 'succeeded':
                return 'ref--head';
            case 'conflicted':
            case 'rejected':
                return 'ref--tag';
            case 'failed':
            case 'cancelled':
                return 'ref--danger';
            default:
                return '';
        }
    }

    function canCancel(operation: GitOperation): boolean {
        return operation.kind === 'fetch' && !terminalStates.has(operation.state);
    }
</script>

<div class="operation-strip">
    {#if newest.length === 0}
        <p class="operation-empty faint mono">No Git operations yet.</p>
    {:else}
        {#each newest as operation (operation.id)}
            <div class="operation-row">
                <div class="operation-line">
                    <span class="kind mono">{operation.kind}</span>
                    <span class={`ref ${tone(operation)}`}>{operation.state}</span>
                    {#if operation.branch}
                        <span class="mono truncate">{operation.branch}</span>
                    {/if}
                    {#if operation.upstream}
                        <span class="mono faint truncate">→ {operation.upstream}</span>
                    {/if}
                    {#if operation.ahead || operation.behind}
                        <span class="mono sync">
                            {#if operation.ahead}<span class="sync-ahead">↑{operation.ahead}</span>{/if}
                            {#if operation.behind}<span class="sync-behind">↓{operation.behind}</span>{/if}
                        </span>
                    {/if}
                    <span class="faint elapsed">{elapsed(operation)}</span>
                    {#if canCancel(operation)}
                        <button
                            type="button"
                            class="btn btn--ghost btn--sm"
                            onclick={() => onCancel(operation.id)}
                        >
                            Cancel
                        </button>
                    {/if}
                </div>
                <div class="operation-output">
                    <span class="operation-output__label faint mono">Output</span>
                    <pre class="mono" class:faint={!operation.output}>{operation.output ||
                        (terminalStates.has(operation.state) ? 'No output.' : 'Waiting for output…')}</pre>
                </div>
                {#if operation.removedRefs && operation.removedRefs.length > 0}
                    <p class="removed mono faint">
                        removed {operation.removedRefs.join(', ')}
                    </p>
                {/if}
            </div>
        {/each}
    {/if}
</div>

<style>
    .operation-strip {
        display: flex;
        flex-direction: column;
        gap: 6px;
        height: 210px;
        margin-bottom: 12px;
        padding: 8px 10px;
        overflow-y: auto;
        scrollbar-gutter: stable;
        border: 1px solid var(--line);
        border-radius: var(--radius-sm);
        background: var(--bg);
    }

    .operation-empty {
        margin: 0;
        font-size: 10px;
    }

    .operation-row {
        display: flex;
        flex-direction: column;
        gap: 4px;
        min-width: 0;
    }

    .operation-line {
        display: flex;
        flex-wrap: wrap;
        gap: 6px;
        align-items: center;
        min-width: 0;
        font-size: 11px;
    }

    .kind {
        font-size: 9.5px;
        text-transform: uppercase;
        letter-spacing: 0.04em;
    }

    .elapsed {
        margin-left: auto;
        font-size: 9.5px;
    }

    .sync {
        font-size: 10px;
    }

    .sync-ahead {
        color: var(--warning);
    }

    .sync-behind {
        color: var(--info);
    }

    .operation-output {
        display: flex;
        flex-direction: column;
        gap: 2px;
    }

    .operation-output__label {
        font-size: 9.5px;
        text-transform: uppercase;
        letter-spacing: 0.04em;
    }

    .operation-output pre {
        height: 64px;
        margin: 0;
        overflow: auto;
        font-size: 9.5px;
        white-space: pre-wrap;
    }

    .removed {
        margin: 0;
        font-size: 9.5px;
    }

    .ref {
        padding: 0 6px;
        border-radius: var(--radius-pill);
        font-family: var(--font-mono);
        font-size: 9.5px;
        font-weight: 600;
        white-space: nowrap;
    }

    .ref--local {
        background: var(--accent-soft);
        color: var(--accent);
    }

    .ref--head {
        background: var(--success-soft);
        color: var(--success);
    }

    .ref--tag {
        background: var(--warning-soft);
        color: var(--warning);
    }

    .ref--danger {
        background: var(--danger-soft);
        color: var(--danger);
    }
</style>
