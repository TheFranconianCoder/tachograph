<script lang="ts">
    import { untrack } from 'svelte';
    import { Alert, Button, Checkbox, Chip, Dialog, Textarea } from 'tool-roll';
    import Select from './ui/Select.svelte';
    import { baseName } from '../lib/format';
    import { combineCommits, fetchCombinePreview } from '../lib/git';
    import type { GitCombinePreview, GitOperation, GitWorktreeState } from '../lib/git';

    interface Props {
        commits: string[];
        initialTarget: string;
        worktrees: GitWorktreeState[];
        mainWorktree: string;
        operations: GitOperation[];
        onClose: () => void;
        onFinished: () => void;
    }

    const { commits, initialTarget, worktrees, mainWorktree, operations, onClose, onFinished }: Props =
        $props();

    const terminalStates = new Set(['succeeded', 'failed', 'rejected', 'conflicted', 'cancelled']);

    let target = $state(untrack(() => initialTarget || mainWorktree || worktrees[0]?.path || ''));
    let preview = $state<GitCombinePreview | null>(null);
    let loading = $state(false);
    let error = $state<string | null>(null);
    let message = $state('');
    let messageTouched = $state(false);
    let allowPublished = $state(false);
    let submitting = $state(false);
    let pendingOperation = $state('');
    let operationError = $state('');
    let operationOutput = $state('');

    const targetOptions = $derived(
        worktrees.map(worktree => ({
            value: worktree.path,
            label: `${baseName(worktree.path)} · ${worktree.branch}`,
            hint: worktree.path === mainWorktree ? 'main' : undefined,
        }))
    );
    const busy = $derived(submitting || pendingOperation !== '');
    const canCombine = $derived(
        Boolean(
            preview &&
                preview.clean &&
                message.trim() !== '' &&
                (!preview.published || allowPublished) &&
                !busy
        )
    );

    function chooseTarget(value: string): void {
        target = value;
        messageTouched = false;
        message = '';
        operationError = '';
        operationOutput = '';
    }

    function close(): void {
        if (!busy) onClose();
    }

    async function runOperation(operation: Promise<{ operation: GitOperation }>): Promise<void> {
        submitting = true;
        operationError = '';
        operationOutput = '';
        error = null;
        try {
            const result = await operation;
            pendingOperation = result.operation.id;
        } catch (cause) {
            submitting = false;
            operationError = cause instanceof Error ? cause.message : 'the Git operation could not be started';
        }
    }

    function submit(): void {
        if (!canCombine) return;
        void runOperation(combineCommits(target, commits, message, allowPublished));
    }

    $effect(() => {
        const current = target;
        const hashes = commits;
        if (!current || hashes.length < 2) {
            preview = null;
            loading = false;
            return;
        }
        loading = true;
        error = null;
        let cancelled = false;
        void (async () => {
            try {
                const result = await fetchCombinePreview(current, hashes);
                if (cancelled) return;
                preview = result;
                if (!messageTouched) {
                    message = result.suggestedMessage ?? '';
                }
            } catch (cause) {
                if (!cancelled) {
                    preview = null;
                    error = cause instanceof Error ? cause.message : 'could not prepare the rewrite';
                }
            } finally {
                if (!cancelled) loading = false;
            }
        })();
        return () => {
            cancelled = true;
        };
    });

    $effect(() => {
        const id = pendingOperation;
        if (!id) return;
        const operation = operations.find(item => item.id === id);
        if (!operation || !terminalStates.has(operation.state)) return;
        pendingOperation = '';
        submitting = false;
        if (operation.state === 'succeeded') {
            operationOutput = (operation.output ?? '').trim();
            onFinished();
            onClose();
            return;
        }
        operationError = operation.error || operation.output || operation.state;
    });
</script>

<Dialog
    open={true}
    title="Combine commits"
    description={`Rewrite ${commits.length} commits at the branch tip into one commit`}
    width="640px"
    onClose={close}
>
    <div class="combine-body">
        <div class="combine-controls">
            <div class="field">
                <span class="field-label">Worktree</span>
                <Select
                    value={target}
                    options={targetOptions}
                    onchange={chooseTarget}
                    ariaLabel="Combine worktree"
                    disabled={busy}
                />
            </div>
            <div class="selection-card">
                <span class="field-label">Selection</span>
                <span class="mono selection-count">{commits.length} commits</span>
            </div>
        </div>

        {#if loading}
            <p class="muted">Preparing the rewrite…</p>
        {:else if error}
            <Alert tone="danger">{error}</Alert>
            <p class="muted hint">
                A rewrite can only combine a contiguous run that ends at the checked-out branch tip.
                Open the branch's worktree and select its latest commits.
            </p>
        {:else if preview}
            <div class="summary">
                <Chip tone="accent">{preview.branch}</Chip>
                <Chip mono>tip {preview.head.slice(0, 8)}</Chip>
                <Chip mono>parent {preview.parent.slice(0, 8)}</Chip>
                {#if preview.published}
                    <Chip tone="warning">published</Chip>
                {/if}
            </div>

            {#if !preview.clean}
                <Alert tone="warning">
                    The worktree has uncommitted changes. Commit or stash them in a terminal first.
                </Alert>
            {/if}
            {#if preview.published}
                <div class="published">
                    <Alert tone="warning">
                        <p>These commits already exist on the upstream branch. Rewriting changes local history only.</p>
                        <Checkbox bind:checked={allowPublished} disabled={busy}>
                            Rewrite published commits
                        </Checkbox>
                    </Alert>
                </div>
            {/if}

            <div class="commit-list tr-selectable">
                {#each preview.commits as commit (commit.hash)}
                    <div class="commit-row">
                        <span class="mono faint">{commit.hash.slice(0, 10)}</span>
                        <span class="truncate">{commit.subject}</span>
                    </div>
                {/each}
            </div>

            <label class="field">
                <span class="field-label">Combined commit message</span>
                <Textarea
                    class="message"
                    rows={5}
                    bind:value={message}
                    oninput={() => (messageTouched = true)}
                    disabled={busy}
                    placeholder="Describe the combined change"
                    mono
                />
            </label>
        {/if}

        {#if operationOutput}
            <p class="muted mono operation-output tr-selectable">{operationOutput}</p>
        {/if}
        {#if operationError}
            <div class="operation-error"><Alert tone="danger">{operationError}</Alert></div>
        {/if}

        <div class="actions">
            <Button variant="ghost" size="sm" onclick={close} disabled={busy}>Cancel</Button>
            <Button variant="primary" size="sm" onclick={submit} disabled={!canCombine}>
                {busy ? 'Combining…' : 'Combine commits'}
            </Button>
        </div>
    </div>
</Dialog>

<style>
    .combine-body {
        display: flex;
        flex-direction: column;
        gap: 12px;
    }

    .combine-controls {
        display: grid;
        grid-template-columns: minmax(0, 1fr) minmax(120px, 160px);
        gap: 12px;
        align-items: end;
    }

    .field {
        display: flex;
        flex-direction: column;
        gap: 4px;
        min-width: 0;
    }

    .field-label {
        color: var(--tr-faint);
        font-size: 9.5px;
        text-transform: uppercase;
        letter-spacing: 0.05em;
    }

    .selection-card {
        display: flex;
        flex-direction: column;
        gap: 4px;
        padding-bottom: 7px;
    }

    .selection-count {
        font-size: 12.5px;
    }

    .summary {
        display: flex;
        flex-wrap: wrap;
        gap: 6px;
    }

    .commit-list {
        max-height: 200px;
        overflow-y: auto;
        scrollbar-gutter: stable;
        border: 1px solid var(--tr-line);
        border-radius: var(--tr-radius-sm);
    }

    .commit-row {
        display: flex;
        gap: 8px;
        align-items: center;
        padding: 5px 8px;
        border-bottom: 1px solid var(--tr-line);
        font-size: 12px;
    }

    .commit-row:last-child {
        border-bottom: 0;
    }

    .combine-body :global(.message) {
        min-height: 110px;
        font-size: 11.5px;
        line-height: 1.45;
    }

    .published p {
        margin: 0 0 6px;
    }

    .hint {
        margin: 0;
        font-size: 11px;
    }

    .operation-output {
        margin: 0;
        font-size: 9.5px;
        white-space: pre-wrap;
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

    @media (max-width: 620px) {
        .combine-controls {
            grid-template-columns: 1fr;
        }
    }
</style>
