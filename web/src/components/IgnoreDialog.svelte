<script lang="ts">
    import { Alert, Button, Dialog, RadioGroup } from 'tool-roll';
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
    const patternOptions = $derived(
        (preview?.patterns ?? []).map(option => ({
            value: option.pattern,
            label: option.label,
            description: option.hint
                ? `${option.pattern} · ${option.hint}`
                : option.pattern,
        }))
    );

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

<Dialog open={true} title="Ignore file" description={file} width="600px" onClose={close}>
    <div class="ignore-body">
        {#if loading}
            <p class="muted note">Building the ignore patterns…</p>
        {:else if !preview}
            {#if error}
                <Alert tone="danger">{error}</Alert>
            {/if}
        {:else}
            <p class="muted note">
                Adds one line to the root <span class="mono">.gitignore</span>. The file stays on
                disk and leaves the change list.
            </p>
            {#if preview.patterns.length > 0}
                <RadioGroup
                    name="ignore-pattern"
                    bind:value={selected}
                    options={patternOptions}
                    legend="Ignore pattern"
                    disabled={busy}
                />
            {:else}
                <Alert tone="warning">No ignore pattern is available for this file.</Alert>
            {/if}
        {/if}

        {#if error && preview}
            <div class="operation-error"><Alert tone="danger">{error}</Alert></div>
        {/if}

        <div class="actions">
            <Button variant="ghost" size="sm" onclick={close} disabled={busy}>Cancel</Button>
            <Button variant="primary" size="sm" loading={busy} onclick={submit} disabled={!canIgnore}>
                Ignore file
            </Button>
        </div>
    </div>
</Dialog>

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
