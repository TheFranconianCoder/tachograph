<script lang="ts">
    import { Alert, Button, Checkbox, Dialog, KeyValueList, type KeyValueItem } from 'tool-roll';
    import Icon from './ui/Icon.svelte';
    import { deleteWorktree, fetchWorktreeDeletion } from '../lib/git';
    import type { GitOperation, GitWorktreeDeletion, GitWorktreeState } from '../lib/git';
    import { baseName } from '../lib/format';

    interface Props {
        worktree: GitWorktreeState;
        operations: GitOperation[];
        onClose: () => void;
        onFinished: () => void;
    }

    const { worktree, operations, onClose, onFinished }: Props = $props();

    const terminalStates = new Set(['succeeded', 'failed', 'rejected', 'conflicted', 'cancelled']);

    let preview = $state<GitWorktreeDeletion | null>(null);
    let loading = $state(true);
    let error = $state('');
    let force = $state(false);
    let submitting = $state(false);
    let pendingOperation = $state('');

    const busy = $derived(submitting || pendingOperation !== '');
    const blocked = $derived(Boolean(preview?.main || preview?.reason));
    const canDelete = $derived(
        Boolean(preview) && !loading && !blocked && !busy && (!preview?.dirty || force)
    );

    const facts = $derived<KeyValueItem[]>(
        preview
            ? [
                  { key: 'Path', value: preview.path, mono: true },
                  { key: 'Branch', value: preview.branch || 'detached', mono: true },
              ]
            : []
    );

    function close(): void {
        if (!busy) onClose();
    }

    $effect(() => {
        let cancelled = false;
        loading = true;
        error = '';
        void fetchWorktreeDeletion(worktree.path)
            .then(result => {
                if (!cancelled) preview = result;
            })
            .catch(cause => {
                if (!cancelled) {
                    preview = null;
                    error =
                        cause instanceof Error
                            ? cause.message
                            : 'could not inspect the worktree';
                }
            })
            .finally(() => {
                if (!cancelled) loading = false;
            });
        return () => {
            cancelled = true;
        };
    });

    function submit(): void {
        if (!canDelete) return;
        submitting = true;
        error = '';
        void deleteWorktree(worktree.path, force)
            .then(result => {
                pendingOperation = result.operation.id;
            })
            .catch(cause => {
                submitting = false;
                error =
                    cause instanceof Error ? cause.message : 'could not start the deletion';
            });
    }

    $effect(() => {
        const id = pendingOperation;
        if (!id) return;
        const operation = operations.find(item => item.id === id);
        if (!operation || !terminalStates.has(operation.state)) return;
        pendingOperation = '';
        submitting = false;
        if (operation.state === 'succeeded') {
            onFinished();
            onClose();
            return;
        }
        error = operation.error || operation.output || operation.state;
    });
</script>

<Dialog
    open={true}
    title="Delete worktree"
    description={`${baseName(worktree.path)} · ${worktree.branch || 'detached'}`}
    width="540px"
    onClose={close}
>
    <div class="delete-body">
        {#if loading}
            <p class="muted note">Inspecting the worktree…</p>
        {:else if blocked}
            <Alert tone="danger">
                {preview?.reason || 'This worktree cannot be deleted.'}
            </Alert>
        {:else if preview}
            <p class="muted note">
                The worktree directory and its local branch
                <span class="mono">{preview.branch || 'detached HEAD'}</span> are removed. Remote
                branches are never touched.
            </p>

            <KeyValueList items={facts} />

            {#if preview.unmerged > 0 && preview.base}
                <p class="warning-line">
                    <Icon name="warning" size={13} />
                    {preview.unmerged}
                    {preview.unmerged === 1 ? 'commit' : 'commits'} on this branch
                    {preview.unmerged === 1 ? 'is' : 'are'} not in
                    <span class="mono">{preview.base}</span>. Deleting the branch loses them.
                </p>
            {/if}

            {#if preview.dirty}
                <p class="warning-line">
                    <Icon name="warning" size={13} />
                    The worktree has uncommitted or untracked files.
                </p>
                {#if preview.conflicts.length > 0}
                    <p class="muted mono conflict-list tr-selectable">
                        Unmerged paths: {preview.conflicts.join(', ')}
                    </p>
                {/if}
                <Checkbox bind:checked={force} disabled={busy}>
                    Delete the worktree together with its uncommitted changes
                </Checkbox>
            {/if}
        {/if}

        {#if error}
            <div class="operation-error"><Alert tone="danger">{error}</Alert></div>
        {/if}

        <div class="actions">
            <Button variant="ghost" size="sm" onclick={close} disabled={busy}>Cancel</Button>
            <Button variant="danger" size="sm" loading={busy} onclick={submit} disabled={!canDelete}>
                Delete worktree and branch
            </Button>
        </div>
    </div>
</Dialog>

<style>
    .delete-body {
        display: flex;
        flex-direction: column;
        gap: 12px;
    }

    .note {
        margin: 0;
        font-size: 11.5px;
    }

    .warning-line {
        display: flex;
        gap: 7px;
        align-items: flex-start;
        margin: 0;
        color: var(--tr-warning);
        font-size: 11px;
        line-height: 1.45;
    }

    .warning-line :global(.tr-icon) {
        margin-top: 1px;
    }

    .warning-line .mono {
        color: var(--tr-ink);
    }

    .conflict-list {
        max-height: 100px;
        margin: 0;
        overflow-y: auto;
        font-size: 10px;
        overflow-wrap: anywhere;
    }

    .operation-error :global(.tr-alert__text) {
        white-space: pre-wrap;
    }

    .actions {
        display: flex;
        justify-content: flex-end;
        gap: 7px;
        padding-top: 2px;
    }
</style>
