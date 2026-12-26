<script lang="ts">
    import { Button, Chip, type ChipTone } from 'tool-roll';
    import OperationOutputDialog from './OperationOutputDialog.svelte';
    import { isTerminalOperation, operationDuration, operationExcerpt } from '../lib/operation';
    import type { GitOperation } from '../lib/git';

    interface Props {
        operations: GitOperation[];
        now: number;
        onCancel: (id: string) => void;
    }

    const { operations, now, onCancel }: Props = $props();

    const newest = $derived(operations.slice(-3).reverse());
    let selectedID = $state('');
    const selected = $derived(operations.find(operation => operation.id === selectedID) ?? null);

    function tone(operation: GitOperation): ChipTone {
        switch (operation.state) {
            case 'running':
            case 'queued':
                return 'accent';
            case 'succeeded':
                return 'success';
            case 'conflicted':
            case 'rejected':
                return 'warning';
            case 'failed':
            case 'cancelled':
                return 'danger';
            default:
                return 'neutral';
        }
    }

    function canCancel(operation: GitOperation): boolean {
        return operation.kind === 'fetch' && !isTerminalOperation(operation);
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
                    <span class="state-chip">
                        <Chip tone={tone(operation)} mono>{operation.state}</Chip>
                    </span>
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
                    <span class="faint elapsed">{operationDuration(operation, now)}</span>
                    {#if canCancel(operation)}
                        <Button
                            variant="ghost"
                            size="sm"
                            onclick={() => onCancel(operation.id)}
                        >
                            Cancel
                        </Button>
                    {/if}
                    <Button
                        variant="ghost"
                        size="sm"
                        class="details"
                        onclick={() => (selectedID = operation.id)}
                    >
                        Details
                    </Button>
                </div>
                <p class="operation-excerpt mono tr-selectable">{operationExcerpt(operation)}</p>
                {#if operation.removedRefs && operation.removedRefs.length > 0}
                    <p class="removed mono faint">
                        removed {operation.removedRefs.join(', ')}
                    </p>
                {/if}
            </div>
        {/each}
    {/if}
</div>

{#if selected}
    <OperationOutputDialog operation={selected} {now} onClose={() => (selectedID = '')} />
{/if}

<style>
    .operation-strip {
        display: flex;
        flex-direction: column;
        gap: 8px;
        margin-bottom: 12px;
        padding: 8px 10px;
        border: 1px solid var(--tr-line);
        border-radius: var(--tr-radius-sm);
        background: var(--tr-bg);
    }

    .operation-empty {
        margin: 0;
        font-size: 10px;
    }

    .operation-row {
        display: flex;
        flex-direction: column;
        gap: 3px;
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

    .state-chip {
        display: inline-flex;
        flex: none;
        align-items: center;
    }

    .state-chip :global(.tr-chip) {
        height: 18px;
        padding: 0 6px;
        font-size: 9.5px;
    }

    .elapsed {
        margin-left: auto;
        font-size: 9.5px;
    }

    .operation-line :global(.details) {
        flex: none;
    }

    .sync {
        font-size: 10px;
    }

    .sync-ahead {
        color: var(--tr-warning);
    }

    .sync-behind {
        color: var(--tr-info);
    }

    .operation-excerpt {
        margin: 0;
        font-size: 9.5px;
        line-height: 1.4;
        white-space: pre-wrap;
        overflow-wrap: anywhere;
    }

    .removed {
        margin: 0;
        font-size: 9.5px;
    }
</style>
