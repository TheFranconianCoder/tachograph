<script lang="ts">
    import { untrack } from 'svelte';
    import Modal from './ui/Modal.svelte';
    import Select from './ui/Select.svelte';
    import Icon from './ui/Icon.svelte';
    import { baseName } from '../lib/format';
    import { copyText } from '../lib/clipboard';
    import { gitURL } from '../lib/router';
    import { tooltip } from '../lib/tooltip.svelte';
    import { abortMerge, fetchMergePreview, mergeBranch } from '../lib/git';
    import type { GitMergeMode, GitOperation, GitSquashPreview, GitWorktreeState } from '../lib/git';

    interface Props {
        projectID: string;
        source: string;
        worktrees: GitWorktreeState[];
        mainWorktree: string;
        allowUnrelatedHistories?: boolean;
        operations: GitOperation[];
        onClose: () => void;
        onFinished: () => void;
    }

    const {
        projectID,
        source,
        worktrees,
        mainWorktree,
        allowUnrelatedHistories = false,
        operations,
        onClose,
        onFinished,
    }: Props = $props();

    const terminalStates = new Set(['succeeded', 'failed', 'rejected', 'conflicted', 'cancelled']);

    let target = $state(untrack(() => mainWorktree || worktrees[0]?.path || ''));
    let mode = $state<GitMergeMode>('squash');
    let preview = $state<GitSquashPreview | null>(null);
    let loading = $state(false);
    let error = $state<string | null>(null);
    let message = $state('');
    let messageTouched = $state(false);
    let allowUnrelated = $state(false);
    let submitting = $state(false);
    let pendingOperation = $state('');
    let operationError = $state('');
    let operationOutput = $state('');
    let conflicts = $state<string[]>([]);
    let resultCommit = $state('');
    let resultCheckpoint = $state('');
    let copiedResult = $state(false);

    const targetState = $derived(worktrees.find(worktree => worktree.path === target) ?? null);
    const sourceState = $derived(worktrees.find(worktree => worktree.branch === source) ?? null);
    const pendingMerge = $derived(
        Boolean(targetState?.squash || targetState?.merge) || conflicts.length > 0
    );
    const targetOptions = $derived(
        worktrees.map(worktree => ({
            value: worktree.path,
            label: `${baseName(worktree.path)} · ${worktree.branch}`,
            hint: worktree.path === mainWorktree ? 'main' : undefined,
        }))
    );
    const busy = $derived(submitting || pendingOperation !== '');
    const canRun = $derived(
        Boolean(
            preview &&
                preview.clean &&
                preview.ahead > 0 &&
                (!preview.unrelated || allowUnrelated) &&
                !pendingMerge &&
                !busy &&
                (mode === 'ff-only'
                    ? preview.canFastForward
                    : message.trim() !== '')
        )
    );
    const resultLabel = $derived(
        mode === 'squash'
            ? 'Squash commit created.'
            : mode === 'merge'
              ? 'Merge commit created.'
              : 'Target fast-forwarded.'
    );

    function chooseTarget(value: string): void {
        target = value;
        messageTouched = false;
        message = '';
        conflicts = [];
        operationError = '';
        operationOutput = '';
        resultCommit = '';
        resultCheckpoint = '';
    }

    function close(): void {
        if (!busy) onClose();
    }

    async function copyResultLink(): Promise<void> {
        if (!resultCommit) return;
        const url = `${window.location.origin}${gitURL(projectID, { tab: 'history', commit: resultCommit })}`;
        if (!(await copyText(url))) return;
        copiedResult = true;
        window.setTimeout(() => (copiedResult = false), 1500);
    }

    function suggestion(): string {
        if (mode === 'merge') return `Merge branch '${source}'`;
        if (mode === 'squash') return preview?.suggestedMessage ?? '';
        return '';
    }

    function setMode(next: GitMergeMode): void {
        mode = next;
        if (!messageTouched) message = suggestion();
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
        if (!canRun || !preview) return;
        resultCommit = '';
        resultCheckpoint = '';
        copiedResult = false;
        void runOperation(mergeBranch(target, source, mode, message, allowUnrelated));
    }

    function abort(): void {
        if (busy) return;
        conflicts = [];
        void runOperation(abortMerge(target));
    }

    $effect(() => {
        const current = target;
        if (!current || pendingMerge || resultCommit) {
            preview = null;
            loading = false;
            return;
        }
        loading = true;
        error = null;
        let cancelled = false;
        void (async () => {
            try {
                const result = await fetchMergePreview(current, source);
                if (cancelled) return;
                preview = result;
                if (!messageTouched) {
                    message =
                        mode === 'merge'
                            ? `Merge branch '${source}'`
                            : mode === 'squash'
                              ? result.suggestedMessage ?? ''
                              : '';
                }
            } catch (cause) {
                if (!cancelled) {
                    preview = null;
                    error = cause instanceof Error ? cause.message : 'could not prepare the squash';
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
            if (!operation.commit) {
                onFinished();
                onClose();
                return;
            }
            resultCommit = operation.commit;
            resultCheckpoint = operation.checkpoint ?? '';
            onFinished();
            return;
        }
        if (operation.state === 'conflicted') {
            conflicts = operation.conflicts ?? [];
            operationError = operation.error || operation.output || 'Merge stopped with conflicts';
            onFinished();
            return;
        }
        operationError = operation.error || operation.output || operation.state;
        onFinished();
    });
</script>

<Modal
    open={true}
    title="Merge commits"
    description={`Integrate ${source} into the target`}
    width="640px"
    onClose={close}
>
    <div class="squash-body">
        <div class="squash-controls">
            <div class="field">
                <span class="field-label">Target worktree</span>
                <Select
                    value={target}
                    options={targetOptions}
                    onchange={chooseTarget}
                    ariaLabel="Squash target"
                    disabled={busy || pendingMerge}
                />
            </div>
            <div class="source-card">
                <span class="field-label">Source</span>
                <span class="mono source-name">{source}</span>
            </div>
        </div>

        <div class="mode-switch" role="group" aria-label="Merge mode">
            <button
                type="button"
                class="btn btn--ghost btn--sm"
                class:active={mode === 'squash'}
                aria-pressed={mode === 'squash'}
                disabled={busy}
                use:tooltip={'One ordinary commit with a combined message'}
                onclick={() => setMode('squash')}
            >
                Squash
            </button>
            <button
                type="button"
                class="btn btn--ghost btn--sm"
                class:active={mode === 'merge'}
                aria-pressed={mode === 'merge'}
                disabled={busy}
                use:tooltip={'Create a merge commit with the full branch history'}
                onclick={() => setMode('merge')}
            >
                Merge commit
            </button>
            <button
                type="button"
                class="btn btn--ghost btn--sm"
                class:active={mode === 'ff-only'}
                aria-pressed={mode === 'ff-only'}
                disabled={busy || !preview?.canFastForward}
                use:tooltip={preview?.canFastForward
                    ? 'Move the target forward without a merge commit'
                    : 'The target has commits the source does not have'}
                onclick={() => setMode('ff-only')}
            >
                Fast-forward
            </button>
        </div>

        {#if resultCommit}
            <div class="notice result">
                <strong>{resultLabel}</strong>
                <div class="result-line">
                    <span class="mono truncate">{resultCommit}</span>
                    <button
                        type="button"
                        class="btn btn--ghost btn--sm"
                        use:tooltip={copiedResult ? 'Link copied' : 'Copy link to the resulting commit'}
                        onclick={() => void copyResultLink()}
                    >
                        <Icon name={copiedResult ? 'check' : 'copy'} size={12} />
                        {copiedResult ? 'Copied' : 'Copy link'}
                    </button>
                </div>
                {#if resultCheckpoint}
                    <p class="muted mono result-checkpoint">checkpoint {resultCheckpoint.slice(0, 12)}</p>
                {/if}
            </div>
        {:else if loading}
            <p class="muted">Preparing the merge…</p>
        {:else if error}
            <p class="notice notice--error">{error}</p>
        {:else if pendingMerge}
            <div class="notice notice--warn pending">
                <strong>A merge or squash is pending on this target.</strong>
                <p class="muted">
                    Tachograph does not resolve conflicts or continue the operation. Finish it in a terminal,
                    or abort it and retry here.
                </p>
                {#if conflicts.length > 0}
                    <ul class="conflict-list mono">
                        {#each conflicts as path (path)}
                            <li>{path}</li>
                        {/each}
                    </ul>
                {/if}
            </div>
        {:else if preview}
            <div class="summary">
                <span class="chip chip--accent">{preview.ahead} {preview.ahead === 1 ? 'commit' : 'commits'}</span>
                <span class="chip">behind {preview.behind}</span>
                {#if preview.targetHead}
                    <span class="chip mono">target {preview.targetHead.slice(0, 8)}</span>
                {/if}
                {#if preview.truncated}
                    <span class="chip chip--warn">truncated</span>
                {/if}
            </div>

            {#if !preview.clean}
                <p class="notice notice--warn">
                    The target has uncommitted changes. Commit or stash them in a terminal first.
                </p>
            {/if}
            {#if sourceState?.dirty}
                <p class="notice notice--warn">
                    The source worktree has uncommitted changes. Only its commits are squashed.
                </p>
            {/if}
            {#if preview.ahead === 0}
                <p class="notice notice--warn">The source contributes no commits.</p>
            {/if}
            {#if mode === 'ff-only' && !preview.canFastForward}
                <p class="notice notice--warn">
                    The target has commits the source does not have. Fast-forward is not possible.
                </p>
            {/if}
            {#if preview.unrelated}
                <div class="notice notice--warn unrelated">
                    <p>These histories are unrelated. Accepting the merge is an explicit choice.</p>
                    {#if allowUnrelatedHistories}
                        <label class="checkbox">
                            <input type="checkbox" bind:checked={allowUnrelated} disabled={busy} />
                            Allow unrelated histories
                        </label>
                    {:else}
                        <p class="muted">
                            Unrelated histories are disabled in <span class="mono">git.allowUnrelatedHistories</span>.
                            Enable it in the configuration to allow this merge.
                        </p>
                    {/if}
                </div>
            {/if}

            {#if preview.commits.length > 0}
                <div class="commit-list">
                    {#each preview.commits as commit (commit.hash)}
                        <div class="commit-row">
                            <span class="mono faint">{commit.hash.slice(0, 10)}</span>
                            <span class="truncate">{commit.subject}</span>
                        </div>
                    {/each}
                </div>
            {:else}
                <p class="muted">No commits to combine.</p>
            {/if}

            {#if mode !== 'ff-only'}
                <label class="field">
                    <span class="field-label">Commit message</span>
                    <textarea
                        class="input message"
                        rows="4"
                        bind:value={message}
                        oninput={() => (messageTouched = true)}
                        disabled={busy}
                        placeholder="Describe the integrated change"
                    ></textarea>
                </label>
            {/if}
        {/if}

        {#if operationOutput}
            <p class="muted mono operation-output">{operationOutput}</p>
        {/if}
        {#if operationError}
            <p class="notice notice--error operation-error">{operationError}</p>
        {/if}

        <div class="actions">
            {#if resultCommit}
                <button type="button" class="btn btn--primary btn--sm" onclick={close}>
                    Done
                </button>
            {:else if pendingMerge}
                <button type="button" class="btn btn--ghost btn--sm" onclick={close} disabled={busy}>
                    Close
                </button>
                <button type="button" class="btn btn--danger btn--sm" onclick={abort} disabled={busy}>
                    {busy ? 'Working…' : 'Abort merge'}
                </button>
            {:else}
                <button type="button" class="btn btn--ghost btn--sm" onclick={close} disabled={busy}>
                    Cancel
                </button>
                <button type="button" class="btn btn--primary btn--sm" onclick={submit} disabled={!canRun}>
                    {busy
                        ? 'Working…'
                        : mode === 'squash'
                          ? 'Squash into target'
                          : mode === 'merge'
                            ? 'Create merge commit'
                            : 'Fast-forward target'}
                </button>
            {/if}
        </div>
    </div>
</Modal>

<style>
    .squash-body {
        display: flex;
        flex-direction: column;
        gap: 12px;
    }

    .squash-controls {
        display: grid;
        grid-template-columns: minmax(0, 1fr) minmax(140px, 200px);
        gap: 12px;
        align-items: end;
    }

    .mode-switch {
        display: flex;
        flex-wrap: wrap;
        gap: 2px;
    }

    .mode-switch .btn.active {
        background: var(--accent-soft);
        color: var(--accent);
    }

    .field {
        display: flex;
        flex-direction: column;
        gap: 4px;
        min-width: 0;
    }

    .field-label {
        color: var(--faint);
        font-size: 9.5px;
        text-transform: uppercase;
        letter-spacing: 0.05em;
    }

    .source-card {
        display: flex;
        flex-direction: column;
        gap: 4px;
        min-width: 0;
        padding: 0 0 7px;
    }

    .source-name {
        overflow: hidden;
        font-size: 12.5px;
        text-overflow: ellipsis;
        white-space: nowrap;
    }

    .summary {
        display: flex;
        flex-wrap: wrap;
        gap: 6px;
    }

    .commit-list {
        max-height: 180px;
        overflow-y: auto;
        scrollbar-gutter: stable;
        border: 1px solid var(--line);
        border-radius: var(--radius-sm);
    }

    .commit-row {
        display: flex;
        gap: 8px;
        align-items: center;
        padding: 5px 8px;
        border-bottom: 1px solid var(--line);
        font-size: 12px;
    }

    .commit-row:last-child {
        border-bottom: 0;
    }

    .message {
        min-height: 88px;
        resize: vertical;
        font-family: var(--font-mono);
        font-size: 11.5px;
        line-height: 1.45;
    }

    .pending p {
        margin: 4px 0 0;
    }

    .result {
        flex-direction: column;
        align-items: stretch;
        gap: 6px;
        border-color: transparent;
        background: var(--success-soft);
        color: var(--text);
    }

    .result-line {
        display: flex;
        flex-wrap: wrap;
        gap: 8px;
        align-items: center;
        justify-content: space-between;
        min-width: 0;
    }

    .result-checkpoint {
        margin: 0;
        font-size: 10px;
    }

    .conflict-list {
        margin: 6px 0 0;
        padding-left: 18px;
        font-size: 11px;
    }

    .unrelated p {
        margin: 0 0 6px;
    }

    .checkbox {
        display: flex;
        gap: 6px;
        align-items: center;
        font-size: 11.5px;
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

    @media (max-width: 620px) {
        .squash-controls {
            grid-template-columns: 1fr;
        }
    }
</style>
