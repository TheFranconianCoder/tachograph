<script lang="ts">
    import Modal from './ui/Modal.svelte';
    import Select from './ui/Select.svelte';
    import { createTag } from '../lib/git';
    import type { GitOperation } from '../lib/git';

    interface Props {
        worktree: string;
        commit: string;
        remotes: string[];
        operations: GitOperation[];
        onClose: () => void;
        onFinished: () => void;
    }

    const { worktree, commit, remotes, operations, onClose, onFinished }: Props = $props();

    const terminalStates = new Set(['succeeded', 'failed', 'rejected', 'conflicted', 'cancelled']);

    let name = $state('');
    let message = $state('');
    let annotated = $state(true);
    let push = $state(false);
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
    const canCreate = $derived(
        Boolean(
            name.trim() !== '' &&
                (!annotated || message.trim() !== '') &&
                (!push || remote !== '') &&
                !busy
        )
    );

    function close(): void {
        if (!busy) onClose();
    }

    function submit(): void {
        if (!canCreate) return;
        submitting = true;
        error = '';
        output = '';
        void createTag(worktree, name.trim(), commit, message, annotated, push, remote)
            .then(result => {
                pendingOperation = result.operation.id;
            })
            .catch(cause => {
                submitting = false;
                error = cause instanceof Error ? cause.message : 'the tag could not be created';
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

<Modal
    open={true}
    title="Create tag"
    description={`Tag commit ${commit.slice(0, 8)}`}
    width="560px"
    onClose={close}
>
    <div class="tag-body">
        <label class="field">
            <span class="field-label">Tag name</span>
            <input
                class="input mono"
                bind:value={name}
                disabled={busy}
                placeholder="v1.2.3"
                spellcheck="false"
            />
        </label>

        <label class="checkbox">
            <input type="checkbox" bind:checked={annotated} disabled={busy} />
            Annotated tag with a message
        </label>

        {#if annotated}
            <label class="field">
                <span class="field-label">Tag message</span>
                <textarea
                    class="input message"
                    rows="4"
                    bind:value={message}
                    disabled={busy}
                    placeholder="Describe this release"
                ></textarea>
            </label>
        {/if}

        <label class="checkbox">
            <input type="checkbox" bind:checked={push} disabled={busy || remotes.length === 0} />
            Push the tag after creating it
        </label>

        {#if push}
            <div class="field">
                <span class="field-label">Remote</span>
                <Select value={remote} options={remoteOptions} onchange={value => (remote = value)} ariaLabel="Tag remote" disabled={busy} />
            </div>
        {/if}

        {#if remotes.length === 0}
            <p class="muted note">This repository has no remote. The tag stays local.</p>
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
            <button type="button" class="btn btn--primary btn--sm" onclick={submit} disabled={!canCreate}>
                {busy ? 'Creating…' : 'Create tag'}
            </button>
        </div>
    </div>
</Modal>

<style>
    .tag-body {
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

    .message {
        min-height: 90px;
        resize: vertical;
        font-family: var(--font-mono);
        font-size: 11.5px;
        line-height: 1.45;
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
