<script lang="ts">
    import Modal from './ui/Modal.svelte';
    import Select from './ui/Select.svelte';
    import { deleteTag } from '../lib/git';
    import type { GitOperation } from '../lib/git';

    interface Props {
        worktree: string;
        name: string;
        remotes: string[];
        operations: GitOperation[];
        onClose: () => void;
        onFinished: () => void;
    }

    const { worktree, name, remotes, operations, onClose, onFinished }: Props = $props();

    const terminalStates = new Set(['succeeded', 'failed', 'rejected', 'conflicted', 'cancelled']);

    let deleteRemote = $state(false);
    let remote = $state('');
    let submitting = $state(false);
    let pendingOperation = $state('');
    let error = $state('');
    let output = $state('');

    const remoteOptions = $derived(remotes.map(item => ({ value: item, label: item })));

    $effect(() => {
        if (remote || remotes.length === 0) return;
        remote = remotes.includes('origin') ? 'origin' : remotes[0];
    });

    const busy = $derived(submitting || pendingOperation !== '');
    const canDelete = $derived(!busy && (!deleteRemote || remote !== ''));

    function close(): void {
        if (!busy) onClose();
    }

    function submit(): void {
        if (!canDelete) return;
        submitting = true;
        error = '';
        output = '';
        void deleteTag(worktree, name, deleteRemote ? remote : '')
            .then(result => {
                pendingOperation = result.operation.id;
            })
            .catch(cause => {
                submitting = false;
                error = cause instanceof Error ? cause.message : 'the tag could not be deleted';
            });
    }

    $effect(() => {
        const id = pendingOperation;
        if (!id) return;
        const operation = operations.find(item => item.id === id);
        if (!operation || !terminalStates.has(operation.state)) return;
        pendingOperation = '';
        submitting = false;
        output = (operation.output ?? '').trim();
        if (operation.state === 'succeeded') {
            onFinished();
            onClose();
            return;
        }
        error = operation.error || operation.output || operation.state;
    });
</script>

<Modal open={true} title="Delete tag" description={`Tag ${name}`} width="500px" onClose={close}>
    <div class="delete-body">
        <p class="muted note">
            The local tag is removed. Deleting it on a remote is optional and cannot be undone.
        </p>

        <label class="checkbox">
            <input type="checkbox" bind:checked={deleteRemote} disabled={busy || remotes.length === 0} />
            Also delete this tag on a remote
        </label>

        {#if deleteRemote}
            <div class="field">
                <span class="field-label">Remote</span>
                <Select
                    value={remote}
                    options={remoteOptions}
                    onchange={value => (remote = value)}
                    ariaLabel="Tag remote"
                    disabled={busy}
                />
            </div>
        {/if}

        {#if remotes.length === 0}
            <p class="muted note">This repository has no remote. Only the local tag is deleted.</p>
        {/if}

        {#if output}
            <p class="muted mono operation-output">{output}</p>
        {/if}
        {#if error}
            <p class="notice notice--error operation-error">{error}</p>
        {/if}

        <div class="actions">
            <button type="button" class="btn btn--ghost btn--sm" onclick={close} disabled={busy}>
                Cancel
            </button>
            <button type="button" class="btn btn--danger btn--sm" onclick={submit} disabled={!canDelete}>
                {busy ? 'Deleting…' : 'Delete tag'}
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

    .field {
        display: flex;
        flex-direction: column;
        gap: 4px;
    }

    .field-label {
        color: var(--faint);
        font-size: 9.5px;
        text-transform: uppercase;
        letter-spacing: 0.05em;
    }

    .checkbox {
        display: flex;
        gap: 6px;
        align-items: center;
        font-size: 11.5px;
    }

    .note {
        margin: 0;
        font-size: 11px;
    }

    .operation-output {
        margin: 0;
        font-size: 9.5px;
        white-space: pre-wrap;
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
