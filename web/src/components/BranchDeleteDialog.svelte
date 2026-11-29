<script lang="ts">
    import Modal from './ui/Modal.svelte';
    import Icon from './ui/Icon.svelte';
    import { deleteBranch, fetchBranchDeletion } from '../lib/git';
    import type { GitBranchDeletion, GitOperation } from '../lib/git';

    interface Props {
        projectID: string;
        branch: string;
        operations: GitOperation[];
        onClose: () => void;
        onFinished: () => void;
    }

    const { projectID, branch, operations, onClose, onFinished }: Props = $props();

    const terminalStates = new Set(['succeeded', 'failed', 'rejected', 'conflicted', 'cancelled']);

    let preview = $state<GitBranchDeletion | null>(null);
    let loading = $state(true);
    let error = $state('');
    let force = $state(false);
    let submitting = $state(false);
    let pendingOperation = $state('');

    const busy = $derived(submitting || pendingOperation !== '');
    const blocked = $derived(Boolean(preview?.reason));
    const needsForce = $derived(Boolean(preview && !preview.merged && preview.unmerged > 0));
    const canDelete = $derived(
        Boolean(preview) &&
            !loading &&
            !blocked &&
            !busy &&
            (!needsForce || force)
    );

    function close(): void {
        if (!busy) onClose();
    }

    $effect(() => {
        let cancelled = false;
        loading = true;
        error = '';
        void fetchBranchDeletion(projectID, branch)
            .then(result => {
                if (!cancelled) preview = result;
            })
            .catch(cause => {
                if (!cancelled) {
                    preview = null;
                    error =
                        cause instanceof Error ? cause.message : 'could not inspect the branch';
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
        if (!canDelete || !preview) return;
        submitting = true;
        error = '';
        void deleteBranch(projectID, preview.branch, preview.commit, force)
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

<Modal open={true} title="Delete branch" description={branch} width="520px" onClose={close}>
    <div class="delete-body">
        {#if loading}
            <p class="muted note">Inspecting the branch…</p>
        {:else if blocked}
            <p class="notice notice--error">
                {preview?.reason || 'This branch cannot be deleted.'}
                {#if preview?.worktreePath}
                    <span class="mono worktree-path">{preview.worktreePath}</span>
                {/if}
            </p>
        {:else if preview}
            <p class="muted note">
                Only the local branch is removed. Remote branches stay untouched. The commit itself
                remains reachable until Git garbage-collects it.
            </p>

            <dl class="facts">
                <dt>Branch</dt>
                <dd class="mono">{preview.branch}</dd>
                <dt>Commit</dt>
                <dd class="mono">{preview.commit.slice(0, 12)}</dd>
                {#if preview.base}
                    <dt>Compared to</dt>
                    <dd class="mono">{preview.base}</dd>
                {/if}
            </dl>

            {#if needsForce}
                <p class="warning-line">
                    <Icon name="warning" size={13} />
                    {preview.unmerged}
                    {preview.unmerged === 1 ? 'commit is' : 'commits are'} not merged into
                    <span class="mono">{preview.base || 'HEAD'}</span>.
                </p>
                <label class="checkbox checkbox--danger">
                    <input type="checkbox" bind:checked={force} disabled={busy} />
                    Delete this branch anyway and lose the unmerged commits
                </label>
            {:else}
                <p class="clean-line">
                    <Icon name="check" size={13} />
                    The branch is fully merged into <span class="mono">{preview.base || 'HEAD'}</span>.
                </p>
            {/if}
        {/if}

        {#if error}
            <p class="notice notice--error operation-error">{error}</p>
        {/if}

        <div class="actions">
            <button type="button" class="btn btn--ghost btn--sm" onclick={close} disabled={busy}>
                Cancel
            </button>
            <button
                type="button"
                class="btn btn--danger btn--sm"
                onclick={submit}
                disabled={!canDelete}
            >
                {busy ? 'Deleting…' : force ? 'Delete unmerged branch' : 'Delete branch'}
            </button>
        </div>
    </div>
</Modal>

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

    .facts {
        display: grid;
        grid-template-columns: 88px minmax(0, 1fr);
        gap: 4px 10px;
        margin: 0;
        font-size: 11px;
    }

    .facts dt {
        color: var(--faint);
    }

    .facts dd {
        margin: 0;
        overflow-wrap: anywhere;
    }

    .clean-line,
    .warning-line {
        display: flex;
        gap: 7px;
        align-items: flex-start;
        margin: 0;
        font-size: 11px;
        line-height: 1.45;
    }

    .clean-line {
        color: var(--ok, var(--ink-2));
    }

    .warning-line {
        color: var(--warning);
    }

    .clean-line :global(.ico),
    .warning-line :global(.ico) {
        margin-top: 1px;
    }

    .warning-line .mono,
    .clean-line .mono {
        color: var(--ink);
    }

    .checkbox {
        display: flex;
        gap: 6px;
        align-items: flex-start;
        font-size: 11.5px;
        line-height: 1.4;
    }

    .checkbox--danger {
        color: var(--danger);
    }

    .worktree-path {
        display: block;
        margin-top: 4px;
        overflow-wrap: anywhere;
        font-size: 10px;
    }

    .operation-error {
        margin: 0;
        white-space: pre-wrap;
    }

    .actions {
        display: flex;
        justify-content: flex-end;
        gap: 7px;
        padding-top: 2px;
    }
</style>
