<script lang="ts">
    import Modal from './ui/Modal.svelte';
    import { fetchIgnorePreview, ignoreFile } from '../lib/git';
    import type { GitIgnorePreview, GitOperation } from '../lib/git';

    interface Props {
        worktree: string;
        file: string;
        operations: GitOperation[];
        onClose: () => void;
        onFinished: () => void;
    }

    const { worktree, file, operations, onClose, onFinished }: Props = $props();

    const terminalStates = new Set(['succeeded', 'failed', 'rejected', 'conflicted', 'cancelled']);

    let preview = $state<GitIgnorePreview | null>(null);
    let selected = $state('');
    let loading = $state(true);
    let error = $state('');
    let submitting = $state(false);
    let pendingOperation = $state('');

    const busy = $derived(submitting || pendingOperation !== '');
    const canIgnore = $derived(Boolean(preview) && selected !== '' && !loading && !busy);

    function close(): void {
        if (!busy) onClose();
    }

    $effect(() => {
        let cancelled = false;
        loading = true;
        error = '';
        void fetchIgnorePreview(worktree, file)
            .then(result => {
                if (cancelled) return;
                preview = result;
                selected = result.patterns[0]?.pattern ?? '';
            })
            .catch(cause => {
                if (!cancelled) {
                    preview = null;
                    error =
                        cause instanceof Error ? cause.message : 'could not inspect the file';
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
        if (!canIgnore) return;
        submitting = true;
        error = '';
        void ignoreFile(worktree, file, selected)
            .then(result => {
                pendingOperation = result.operation.id;
            })
            .catch(cause => {
                submitting = false;
                error = cause instanceof Error ? cause.message : 'could not start the ignore';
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

<Modal open={true} title="Ignore file" description={file} width="600px" onClose={close}>
    <div class="ignore-body">
        {#if loading}
            <p class="muted note">Building the ignore patterns…</p>
        {:else if !preview}
            {#if error}
                <p class="notice notice--error">{error}</p>
            {/if}
        {:else}
            <p class="muted note">
                Adds one line to the root <span class="mono">.gitignore</span>. The file stays on
                disk and leaves the change list.
            </p>
            <div class="options" role="radiogroup" aria-label="Ignore pattern">
                {#each preview.patterns as option (option.pattern)}
                    <label class="option" class:selected={selected === option.pattern}>
                        <input
                            type="radio"
                            name="ignore-pattern"
                            value={option.pattern}
                            bind:group={selected}
                            disabled={busy}
                        />
                        <span class="option__body">
                            <span class="option__label">{option.label}</span>
                            <span class="option__pattern mono">{option.pattern}</span>
                            {#if option.hint}
                                <span class="option__hint muted">{option.hint}</span>
                            {/if}
                        </span>
                    </label>
                {:else}
                    <p class="notice notice--warn">No ignore pattern is available for this file.</p>
                {/each}
            </div>
        {/if}

        {#if error && preview}
            <p class="notice notice--error operation-error">{error}</p>
        {/if}

        <div class="actions">
            <button type="button" class="btn btn--ghost btn--sm" onclick={close} disabled={busy}>
                Cancel
            </button>
            <button
                type="button"
                class="btn btn--primary btn--sm"
                onclick={submit}
                disabled={!canIgnore}
            >
                {busy ? 'Ignoring…' : 'Ignore file'}
            </button>
        </div>
    </div>
</Modal>

<style>
    .ignore-body {
        display: flex;
        flex-direction: column;
        gap: 12px;
    }

    .note {
        margin: 0;
        font-size: 11.5px;
        line-height: 1.45;
    }

    .options {
        display: flex;
        flex-direction: column;
        gap: 6px;
    }

    .option {
        display: flex;
        gap: 9px;
        align-items: flex-start;
        padding: 8px 10px;
        border: 1px solid var(--line);
        border-radius: var(--radius-sm);
        background: var(--bg);
        cursor: pointer;
    }

    .option:hover {
        background: var(--bg-hover);
    }

    .option.selected {
        border-color: var(--accent);
        background: var(--accent-soft);
    }

    .option input {
        flex: none;
        margin-top: 2px;
        accent-color: var(--accent);
    }

    .option__body {
        display: flex;
        flex-direction: column;
        gap: 1px;
        min-width: 0;
    }

    .option__label {
        font-size: 11.5px;
        font-weight: 600;
    }

    .option__pattern {
        font-size: 11px;
        overflow-wrap: anywhere;
    }

    .option__hint {
        font-size: 10.5px;
        line-height: 1.4;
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
