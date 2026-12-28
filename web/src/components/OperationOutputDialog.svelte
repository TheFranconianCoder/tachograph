<script lang="ts">
    import { Alert, Button, Chip, Dialog, KeyValueList, type KeyValueItem } from 'tool-roll';
    import Icon from './ui/Icon.svelte';
    import { cancelGitOperation, fetchGitOperationOutput } from '../lib/git';
    import type { GitOperation } from '../lib/git';
    import {
        isTerminalOperation,
        operationDuration,
        operationText,
        operationTimestamp,
    } from '../lib/operation';

    interface Props {
        operation: GitOperation;
        now: number;
        onClose: () => void;
    }

    const { operation, now, onClose }: Props = $props();

    let detail = $state('');
    let truncated = $state(false);
    let loading = $state(true);
    let loadError = $state('');
    let copied = $state(false);
    let cancelling = $state(false);

    const terminal = $derived(isTerminalOperation(operation));
    const canCancel = $derived(operation.kind === 'fetch' && !terminal);
    const duration = $derived(operationDuration(operation, now));

    const metadata = $derived<KeyValueItem[]>(
        [
            { label: 'Kind', value: operation.kind },
            { label: 'State', value: operation.state },
            { label: 'Worktree', value: operation.worktree ?? '' },
            { label: 'Branch', value: operation.branch ?? '' },
            { label: 'Upstream', value: operation.upstream ?? '' },
            {
                label: 'Sync',
                value:
                    operation.ahead || operation.behind
                        ? `↑${operation.ahead ?? 0} ↓${operation.behind ?? 0}`
                        : '',
            },
            { label: 'Started', value: operationTimestamp(operation.startedAt) },
            { label: 'Finished', value: operationTimestamp(operation.finishedAt) },
            { label: 'Duration', value: duration },
            { label: 'Commit', value: operation.commit ?? '' },
            { label: 'Checkpoint', value: operation.checkpoint ?? '' },
            { label: 'Message', value: operation.message ?? '' },
            { label: 'Conflicts', value: (operation.conflicts ?? []).join(', ') },
            { label: 'Removed refs', value: (operation.removedRefs ?? []).join(', ') },
        ]
            .filter(entry => entry.value !== '')
            .map(entry => ({ key: entry.label, value: entry.value, mono: true }))
    );

    $effect(() => {
        const id = operation.id;
        // Refetch once the operation finishes so a dialog opened while it was
        // still running shows the captured output without a manual reload.
        const finishedAt = operation.finishedAt ?? '';
        void finishedAt;
        let cancelled = false;
        detail = '';
        truncated = false;
        loadError = '';
        loading = true;
        void (async () => {
            try {
                const result = await fetchGitOperationOutput(id);
                if (cancelled) return;
                detail = result.output;
                truncated = result.truncated;
            } catch (cause) {
                if (cancelled) return;
                loadError = cause instanceof Error ? cause.message : 'could not load the output';
            } finally {
                if (!cancelled) loading = false;
            }
        })();
        return () => {
            cancelled = true;
        };
    });

    async function copy(): Promise<void> {
        const text = detail || operationText(operation);
        try {
            await navigator.clipboard.writeText(text);
            copied = true;
            window.setTimeout(() => (copied = false), 1500);
        } catch {
            copied = false;
        }
    }

    function cancel(): void {
        if (cancelling) return;
        cancelling = true;
        void cancelGitOperation(operation.id).finally(() => (cancelling = false));
    }
</script>

<Dialog
    open={true}
    title="Operation details"
    description={`${operation.kind} · ${operation.state}`}
    width="640px"
    {onClose}
>
    {#snippet footer()}
        {#if canCancel}
            <Button variant="ghost" size="sm" disabled={cancelling} onclick={cancel}>
                Cancel operation
            </Button>
        {/if}
        <Button variant="ghost" size="sm" onclick={() => void copy()}>
            {copied ? 'Copied' : 'Copy'}
        </Button>
        <Button variant="primary" size="sm" onclick={onClose}>Close</Button>
    {/snippet}

    <div class="meta tr-selectable">
        <KeyValueList items={metadata} />
    </div>

    <div class="output-head">
        <span class="field-label">Output</span>
        {#if truncated}
            <span class="truncation">
                <Chip tone="warning">
                    <Icon name="warning" size={11} />
                    Truncated at the output limit
                </Chip>
            </span>
        {/if}
    </div>

    <div class="output">
        {#if loading}
            <p class="muted note">Loading output…</p>
        {:else if loadError}
            <Alert tone="danger">{loadError}</Alert>
        {:else if detail}
            <pre class="mono tr-selectable">{detail}</pre>
        {:else}
            <p class="muted note tr-selectable">{operationText(operation)}</p>
        {/if}
    </div>
</Dialog>

<style>
    .meta {
        margin: 0 0 14px;
    }

    .output-head {
        display: flex;
        gap: 8px;
        align-items: center;
        justify-content: space-between;
        margin-bottom: 4px;
    }

    .truncation {
        display: inline-flex;
    }

    .truncation :global(.tr-chip) {
        display: inline-flex;
        gap: 6px;
        align-items: center;
        height: 18px;
        font-size: 9px;
    }

    .output {
        max-height: 46vh;
        overflow: auto;
        padding: 8px 10px;
        border: 1px solid var(--tr-line);
        border-radius: var(--tr-radius-sm);
        background: var(--tr-bg);
    }

    .output pre {
        margin: 0;
        font-size: 11px;
        line-height: 1.45;
        white-space: pre-wrap;
        overflow-wrap: anywhere;
    }

    .note {
        margin: 0;
        font-size: 11px;
    }

    @media (max-width: 860px) {
        .output {
            max-height: 40vh;
        }
    }
</style>
