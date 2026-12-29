<script lang="ts">
    import { untrack } from 'svelte';
    import { Alert, Button, Checkbox, Chip, Dialog, Textarea, Tooltip } from 'tool-roll';
    import Select from './ui/Select.svelte';
    import { baseName } from '../lib/format';
    import { abortMerge, fetchMergePreview, mergeBranch } from '../lib/git';
    import type { GitMergeMode, GitSquashPreview, GitWorktreeState } from '../lib/git';

    interface Props {
        projectID: string;
        source: string;
        mainBranch?: string;
        worktrees: GitWorktreeState[];
        mainWorktree: string;
        allowUnrelatedHistories?: boolean;
        initialTarget?: string;
        initialMode?: GitMergeMode;
        onClose: () => void;
        onStarted?: (operationId: string, context: { source: string; target: string }) => void;
    }

    const {
        source,
        mainBranch = '',
        worktrees,
        mainWorktree,
        allowUnrelatedHistories = false,
        initialTarget = '',
        initialMode = 'squash',
        onClose,
        onStarted,
    }: Props = $props();

    let target = $state(
        untrack(() => initialTarget || mainWorktree || worktrees[0]?.path || '')
    );
    let mode = $state<GitMergeMode>(untrack(() => initialMode));
    let preview = $state<GitSquashPreview | null>(null);
    let loading = $state(false);
    let error = $state<string | null>(null);
    let message = $state('');
    let messageTouched = $state(false);
    let allowUnrelated = $state(false);
    let submitting = $state(false);
    let actionError = $state('');
    let conflicts = $state<string[]>([]);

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
    const canRun = $derived(
        Boolean(
            preview &&
                preview.clean &&
                preview.ahead > 0 &&
                (!preview.unrelated || allowUnrelated) &&
                !pendingMerge &&
                !submitting &&
                (mode === 'ff-only'
                    ? preview.canFastForward
                    : message.trim() !== '')
        )
    );

    function chooseTarget(value: string): void {
        target = value;
        messageTouched = false;
        message = '';
        conflicts = [];
        actionError = '';
    }

    function close(): void {
        onClose();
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

    async function submit(): Promise<void> {
        if (!canRun) return;
        submitting = true;
        actionError = '';
        const submitTarget = target;
        try {
            const result = await mergeBranch(
                submitTarget,
                source,
                mode,
                message,
                allowUnrelated
            );
            onStarted?.(result.operation.id, { source, target: submitTarget });
            onClose();
        } catch (cause) {
            submitting = false;
            actionError =
                cause instanceof Error ? cause.message : 'the Git operation could not be started';
        }
    }

    async function abort(): Promise<void> {
        if (submitting) return;
        submitting = true;
        actionError = '';
        try {
            await abortMerge(target);
            onClose();
        } catch (cause) {
            submitting = false;
            actionError =
                cause instanceof Error ? cause.message : 'could not start the abort';
        }
    }

    $effect(() => {
        const current = target;
        if (!current || pendingMerge) {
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
</script>

<Dialog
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
                    disabled={submitting || pendingMerge}
                />
            </div>
            <div class="source-card">
                <span class="field-label">Source</span>
                <span class="mono source-name">{source}</span>
            </div>
        </div>

        <div class="mode-switch" role="group" aria-label="Merge mode">
            <Tooltip text="One ordinary commit with a combined message">
                <Button
                    variant="ghost"
                    size="sm"
                    class={mode === 'squash' ? 'active' : ''}
                    disabled={submitting}
                    onclick={() => setMode('squash')}
                >
                    Squash
                </Button>
            </Tooltip>
            <Tooltip text="Create a merge commit with the full branch history">
                <Button
                    variant="ghost"
                    size="sm"
                    class={mode === 'merge' ? 'active' : ''}
                    disabled={submitting}
                    onclick={() => setMode('merge')}
                >
                    Merge commit
                </Button>
            </Tooltip>
            <Tooltip
                text={preview?.canFastForward
                    ? 'Move the target forward without a merge commit'
                    : 'The target has commits the source does not have'}
            >
                <Button
                    variant="ghost"
                    size="sm"
                    class={mode === 'ff-only' ? 'active' : ''}
                    disabled={submitting || !preview?.canFastForward}
                    onclick={() => setMode('ff-only')}
                >
                    Fast-forward
                </Button>
            </Tooltip>
        </div>

        {#if loading}
            <p class="muted">Preparing the merge…</p>
        {:else if error}
            <Alert tone="danger">{error}</Alert>
        {:else if pendingMerge}
            <div class="pending">
                <Alert tone="warning">
                    <strong>A merge or squash is pending on this target.</strong>
                    <p class="muted">
                        Tachograph does not resolve conflicts or continue the operation. Finish it in a terminal,
                        or abort it and retry here.
                    </p>
                    {#if conflicts.length > 0}
                        <ul class="conflict-list mono tr-selectable">
                            {#each conflicts as path (path)}
                                <li>{path}</li>
                            {/each}
                        </ul>
                    {/if}
                </Alert>
            </div>
        {:else if preview}
            <div class="summary">
                <Chip tone="accent">
                    {preview.ahead} {preview.ahead === 1 ? 'commit' : 'commits'}
                </Chip>
                <Chip>behind {preview.behind}</Chip>
                {#if preview.targetHead}
                    <Chip mono>target {preview.targetHead.slice(0, 8)}</Chip>
                {/if}
                {#if preview.truncated}
                    <Chip tone="warning">truncated</Chip>
                {/if}
            </div>

            {#if !preview.clean}
                <Alert tone="warning">
                    The target has uncommitted changes. Commit or stash them in a terminal first.
                </Alert>
            {/if}
            {#if sourceState?.dirty}
                <Alert tone="warning">
                    The source worktree has uncommitted changes. Only its commits are merged.
                </Alert>
            {/if}
            {#if preview.ahead === 0}
                <Alert tone="warning">The source contributes no commits.</Alert>
            {/if}
            {#if mode === 'ff-only' && !preview.canFastForward}
                <Alert tone="warning">
                    The target has commits the source does not have. Fast-forward is not possible.
                </Alert>
            {/if}
            {#if preview.unrelated}
                <div class="unrelated">
                    <Alert tone="warning">
                        <p>These histories are unrelated. Accepting the merge is an explicit choice.</p>
                        {#if allowUnrelatedHistories}
                            <Checkbox bind:checked={allowUnrelated} disabled={submitting}>
                                Allow unrelated histories
                            </Checkbox>
                        {:else}
                            <p class="muted">
                                Unrelated histories are disabled in <span class="mono">git.allowUnrelatedHistories</span>.
                                Enable it in the configuration to allow this merge.
                            </p>
                        {/if}
                    </Alert>
                </div>
            {/if}

            {#if preview.commits.length > 0}
                <div class="commit-list tr-selectable">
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
                    <Textarea
                        class="message"
                        rows={4}
                        bind:value={message}
                        oninput={() => (messageTouched = true)}
                        disabled={submitting}
                        placeholder="Describe the integrated change"
                        mono
                    />
                </label>
            {/if}
        {/if}

        {#if actionError}
            <div class="operation-error"><Alert tone="danger">{actionError}</Alert></div>
        {/if}

        <div class="actions">
            {#if pendingMerge}
                <Button variant="ghost" size="sm" onclick={close} disabled={submitting}>
                    Close
                </Button>
                <Button variant="danger" size="sm" loading={submitting} onclick={() => void abort()}>
                    Abort merge
                </Button>
            {:else}
                <Button variant="ghost" size="sm" onclick={close} disabled={submitting}>
                    Cancel
                </Button>
                <Button
                    variant="primary"
                    size="sm"
                    loading={submitting}
                    onclick={() => void submit()}
                    disabled={!canRun}
                >
                    {mode === 'squash'
                        ? 'Squash into target'
                        : mode === 'merge'
                          ? 'Create merge commit'
                          : 'Fast-forward target'}
                </Button>
            {/if}
        </div>
    </div>
</Dialog>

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

    .mode-switch :global(.tr-btn.active),
    .mode-switch :global(.tr-btn.active:hover) {
        background: var(--tr-accent-soft);
        color: var(--tr-accent);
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

    .squash-body :global(.message) {
        min-height: 88px;
        font-size: 11.5px;
        line-height: 1.45;
    }

    .pending p {
        margin: 4px 0 0;
    }

    .conflict-list {
        margin: 6px 0 0;
        padding-left: 18px;
        font-size: 11px;
    }

    .unrelated p {
        margin: 0 0 6px;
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
        .squash-controls {
            grid-template-columns: 1fr;
        }
    }
</style>
