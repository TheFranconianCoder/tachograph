<script lang="ts">
    import { untrack } from 'svelte';
    import { Alert, Button, Checkbox, Chip, Dialog, Textarea, Tooltip } from 'tool-roll';
    import Select from './ui/Select.svelte';
    import Icon from './ui/Icon.svelte';
    import { baseName } from '../lib/format';
    import { copyText } from '../lib/clipboard';
    import { gitURL } from '../lib/router';
    import {
        abortMerge,
        deleteBranch,
        deleteWorktree,
        fetchBranchDeletion,
        fetchMergePreview,
        fetchWorktreeDeletion,
        mergeBranch,
    } from '../lib/git';
    import type {
        GitBranchDeletion,
        GitMergeMode,
        GitOperation,
        GitSquashPreview,
        GitWorktreeDeletion,
        GitWorktreeState,
    } from '../lib/git';

    interface Props {
        projectID: string;
        source: string;
        mainBranch?: string;
        worktrees: GitWorktreeState[];
        mainWorktree: string;
        allowUnrelatedHistories?: boolean;
        initialTarget?: string;
        initialMode?: GitMergeMode;
        operations: GitOperation[];
        onClose: () => void;
        onFinished: () => void;
        onSourceRemoved?: (sourcePath: string, targetPath: string) => void;
    }

    const {
        projectID,
        source,
        mainBranch = '',
        worktrees,
        mainWorktree,
        allowUnrelatedHistories = false,
        initialTarget = '',
        initialMode = 'squash',
        operations,
        onClose,
        onFinished,
        onSourceRemoved,
    }: Props = $props();

    const terminalStates = new Set(['succeeded', 'failed', 'rejected', 'conflicted', 'cancelled']);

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
    let pendingOperation = $state('');
    let operationError = $state('');
    let operationOutput = $state('');
    let conflicts = $state<string[]>([]);
    let resultCommit = $state('');
    let resultCheckpoint = $state('');
    // The target chosen at submit time. Kept across cleanup so a successful
    // source deletion can hand the recipient of the merge back to the drawer.
    let resultTarget = $state('');
    let copiedResult = $state(false);
    let cleanupKind = $state<'' | 'branch' | 'worktree'>('');
    let cleanupLoading = $state(false);
    let cleanupError = $state('');
    let cleanupDone = $state(false);
    let cleanupBranch = $state<GitBranchDeletion | null>(null);
    let cleanupWorktree = $state<GitWorktreeDeletion | null>(null);
    let cleanupForce = $state(false);
    let cleanupSubmitting = $state(false);
    let cleanupOperation = $state('');
    let cleanupPreparedFor = $state('');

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
    const cleanupBusy = $derived(cleanupSubmitting || cleanupOperation !== '');
    // The main branch is never a cleanup candidate, even when it was the source
    // of a comparison or a deliberately reversed merge.
    const cleanupAllowed = $derived(
        Boolean(resultCommit) &&
            source !== '' &&
            source !== mainBranch &&
            (!sourceState || sourceState.path !== mainWorktree)
    );
    const cleanupNeedsForce = $derived(
        cleanupKind === 'branch'
            ? Boolean(cleanupBranch && !cleanupBranch.merged && cleanupBranch.unmerged > 0)
            : Boolean(cleanupKind === 'worktree' && cleanupWorktree?.dirty)
    );
    const cleanupBlocked = $derived(
        cleanupKind === 'branch'
            ? Boolean(cleanupBranch?.reason)
            : Boolean(
                  cleanupKind === 'worktree' &&
                      (cleanupWorktree?.main || cleanupWorktree?.reason)
              )
    );
    const cleanupReady = $derived(
        cleanupKind === 'branch'
            ? Boolean(cleanupBranch)
            : cleanupKind === 'worktree'
              ? Boolean(cleanupWorktree)
              : false
    );
    const canCleanup = $derived(
        cleanupReady &&
            !cleanupBlocked &&
            !cleanupBusy &&
            !cleanupLoading &&
            (!cleanupNeedsForce || cleanupForce)
    );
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
        resetCleanup();
    }

    function resetCleanup(): void {
        cleanupKind = '';
        cleanupLoading = false;
        cleanupError = '';
        cleanupDone = false;
        cleanupBranch = null;
        cleanupWorktree = null;
        cleanupForce = false;
        cleanupSubmitting = false;
        cleanupOperation = '';
        cleanupPreparedFor = '';
    }

    function cancelCleanup(): void {
        if (cleanupBusy) return;
        cleanupKind = '';
        cleanupBranch = null;
        cleanupWorktree = null;
        cleanupForce = false;
        cleanupError = '';
    }

    async function prepareCleanup(): Promise<void> {
        if (cleanupBusy || cleanupLoading || cleanupDone) return;
        cleanupPreparedFor = resultCommit;
        cleanupError = '';
        cleanupForce = false;
        cleanupBranch = null;
        cleanupWorktree = null;
        cleanupLoading = true;
        try {
            if (sourceState) {
                cleanupKind = 'worktree';
                cleanupWorktree = await fetchWorktreeDeletion(sourceState.path);
            } else {
                cleanupKind = 'branch';
                cleanupBranch = await fetchBranchDeletion(projectID, source);
            }
        } catch (cause) {
            cleanupKind = '';
            cleanupError =
                cause instanceof Error ? cause.message : 'could not inspect the source branch';
        } finally {
            cleanupLoading = false;
        }
    }

    function confirmCleanup(): void {
        if (!canCleanup) return;
        cleanupSubmitting = true;
        cleanupError = '';
        const request =
            cleanupKind === 'branch' && cleanupBranch
                ? deleteBranch(projectID, cleanupBranch.branch, cleanupBranch.commit, cleanupForce)
                : cleanupKind === 'worktree' && cleanupWorktree
                  ? deleteWorktree(cleanupWorktree.path, cleanupForce)
                  : null;
        if (!request) {
            cleanupSubmitting = false;
            return;
        }
        void request
            .then(result => {
                cleanupOperation = result.operation.id;
            })
            .catch(cause => {
                cleanupSubmitting = false;
                cleanupError =
                    cause instanceof Error ? cause.message : 'could not start the deletion';
            });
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
        resultTarget = target;
        resetCleanup();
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

    $effect(() => {
        const hash = resultCommit;
        if (!hash || !cleanupAllowed) return;
        if (cleanupPreparedFor === hash) return;
        cleanupPreparedFor = hash;
        void prepareCleanup();
    });

    $effect(() => {
        const id = cleanupOperation;
        if (!id) return;
        const operation = operations.find(item => item.id === id);
        if (!operation || !terminalStates.has(operation.state)) return;
        cleanupOperation = '';
        cleanupSubmitting = false;
        if (operation.state === 'succeeded') {
            // A worktree deletion removes the path the Changes view may show.
            // Report the deleted source together with the target that received
            // the merge so the drawer can keep the view on the recipient.
            const deletedPath = cleanupKind === 'worktree' ? cleanupWorktree?.path ?? '' : '';
            cleanupDone = true;
            cleanupKind = '';
            cleanupBranch = null;
            cleanupWorktree = null;
            cleanupForce = false;
            if (deletedPath && resultTarget) onSourceRemoved?.(deletedPath, resultTarget);
            onFinished();
            return;
        }
        cleanupError = operation.error || operation.output || operation.state;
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
                    disabled={busy || pendingMerge}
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
                    disabled={busy}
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
                    disabled={busy}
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
                    disabled={busy || !preview?.canFastForward}
                    onclick={() => setMode('ff-only')}
                >
                    Fast-forward
                </Button>
            </Tooltip>
        </div>

        {#if resultCommit}
            <div class="result">
                <Alert tone="success">
                    <strong>{resultLabel}</strong>
                    <div class="result-line">
                        <span class="mono truncate tr-selectable">{resultCommit}</span>
                        <Tooltip
                            text={copiedResult
                                ? 'Link copied'
                                : 'Copy link to the resulting commit'}
                        >
                            <Button variant="ghost" size="sm" onclick={() => void copyResultLink()}>
                                <Icon name={copiedResult ? 'check' : 'copy'} size={12} />
                                {copiedResult ? 'Copied' : 'Copy link'}
                            </Button>
                        </Tooltip>
                    </div>
                    {#if resultCheckpoint}
                        <p class="muted mono result-checkpoint tr-selectable">
                            checkpoint {resultCheckpoint.slice(0, 12)}
                        </p>
                    {/if}
                {#if cleanupAllowed}
                    <div class="cleanup">
                        {#if cleanupDone}
                            <p class="clean-line">
                                <Icon name="check" size={13} />
                                Source branch <span class="mono">{source}</span> deleted.
                            </p>
                        {:else if cleanupError}
                            <Alert tone="danger">{cleanupError}</Alert>
                            <Button
                                variant="ghost"
                                size="sm"
                                onclick={cancelCleanup}
                                disabled={cleanupBusy}
                            >
                                Dismiss
                            </Button>
                        {:else if cleanupKind === ''}
                            <div class="cleanup-offer">
                                <span class="muted">
                                    Delete the merged source branch <span class="mono tr-selectable">{source}</span>?
                                </span>
                                <Button
                                    variant="ghost"
                                    size="sm"
                                    disabled={cleanupLoading}
                                    onclick={() => void prepareCleanup()}
                                >
                                    {cleanupLoading ? 'Inspecting…' : 'Delete source branch'}
                                </Button>
                            </div>
                        {:else if cleanupBlocked}
                            <p class="muted cleanup-note">
                                {cleanupBranch?.reason ||
                                    cleanupWorktree?.reason ||
                                    'This source cannot be deleted here.'}
                                {#if cleanupBranch?.worktreePath}
                                    <span class="mono tr-selectable">{cleanupBranch.worktreePath}</span>
                                {/if}
                            </p>
                            <Button
                                variant="ghost"
                                size="sm"
                                onclick={cancelCleanup}
                                disabled={cleanupBusy}
                            >
                                Keep source
                            </Button>
                        {:else}
                            {#if cleanupKind === 'branch' && cleanupBranch}
                                <p class="muted cleanup-note">
                                    The local branch only. Remote branches stay untouched.
                                </p>
                                {#if cleanupNeedsForce}
                                    <p class="warning-line">
                                        <Icon name="warning" size={13} />
                                        {cleanupBranch.unmerged}
                                        {cleanupBranch.unmerged === 1 ? 'commit is' : 'commits are'} not
                                        an ancestor of <span class="mono">{cleanupBranch.base || 'HEAD'}</span>.
                                        A squash keeps the changes but not the branch commits.
                                    </p>
                                    <div class="checkbox-danger">
                                        <Checkbox bind:checked={cleanupForce} disabled={cleanupBusy}>
                                            Delete the branch and drop its unmerged commits
                                        </Checkbox>
                                    </div>
                                {/if}
                            {:else if cleanupKind === 'worktree' && cleanupWorktree}
                                <p class="muted cleanup-note">
                                    The source worktree <span class="mono">{cleanupWorktree.path}</span>
                                    and its local branch are removed.
                                </p>
                                {#if cleanupWorktree.unmerged > 0 && cleanupWorktree.base}
                                    <p class="warning-line">
                                        <Icon name="warning" size={13} />
                                        {cleanupWorktree.unmerged}
                                        {cleanupWorktree.unmerged === 1 ? 'commit is' : 'commits are'} not
                                        an ancestor of <span class="mono">{cleanupWorktree.base}</span>.
                                    </p>
                                {/if}
                                {#if cleanupWorktree.dirty}
                                    <p class="warning-line">
                                        <Icon name="warning" size={13} />
                                        The source worktree has uncommitted or untracked files.
                                    </p>
                                    <div class="checkbox-danger">
                                        <Checkbox bind:checked={cleanupForce} disabled={cleanupBusy}>
                                            Delete the worktree together with its uncommitted changes
                                        </Checkbox>
                                    </div>
                                {/if}
                            {/if}
                            <div class="cleanup-actions">
                                <Button
                                    variant="ghost"
                                    size="sm"
                                    onclick={cancelCleanup}
                                    disabled={cleanupBusy}
                                >
                                    Keep source
                                </Button>
                                <Button
                                    variant="danger"
                                    size="sm"
                                    onclick={confirmCleanup}
                                    disabled={!canCleanup}
                                >
                                    {cleanupBusy
                                        ? 'Deleting…'
                                        : cleanupKind === 'worktree'
                                          ? 'Delete worktree and branch'
                                          : 'Delete branch'}
                                </Button>
                            </div>
                        {/if}
                    </div>
                {/if}
                </Alert>
            </div>
        {:else if loading}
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
                            <Checkbox bind:checked={allowUnrelated} disabled={busy}>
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
                        disabled={busy}
                        placeholder="Describe the integrated change"
                        mono
                    />
                </label>
            {/if}
        {/if}

        {#if operationOutput}
            <p class="muted mono operation-output tr-selectable">{operationOutput}</p>
        {/if}
        {#if operationError}
            <div class="operation-error"><Alert tone="danger">{operationError}</Alert></div>
        {/if}

        <div class="actions">
            {#if resultCommit}
                <Button variant="primary" size="sm" onclick={close}>Done</Button>
            {:else if pendingMerge}
                <Button variant="ghost" size="sm" onclick={close} disabled={busy}>Close</Button>
                <Button variant="danger" size="sm" onclick={abort} disabled={busy}>
                    {busy ? 'Working…' : 'Abort merge'}
                </Button>
            {:else}
                <Button variant="ghost" size="sm" onclick={close} disabled={busy}>Cancel</Button>
                <Button variant="primary" size="sm" onclick={submit} disabled={!canRun}>
                    {busy
                        ? 'Working…'
                        : mode === 'squash'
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

    .result :global(.tr-alert__text) {
        display: flex;
        flex-direction: column;
        gap: 6px;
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

    .cleanup {
        display: flex;
        flex-direction: column;
        gap: 8px;
        margin-top: 2px;
        padding-top: 9px;
        border-top: 1px solid var(--tr-line);
    }

    .cleanup-offer {
        display: flex;
        flex-wrap: wrap;
        gap: 8px;
        align-items: center;
        justify-content: space-between;
        font-size: 11.5px;
    }

    .cleanup-note {
        margin: 0;
        font-size: 11px;
    }

    .cleanup-actions {
        display: flex;
        flex-wrap: wrap;
        gap: 7px;
        justify-content: flex-end;
    }

    .clean-line {
        display: flex;
        gap: 7px;
        align-items: flex-start;
        margin: 0;
        color: var(--tr-success);
        font-size: 11px;
        line-height: 1.45;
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

    .clean-line :global(.tr-icon),
    .warning-line :global(.tr-icon) {
        margin-top: 1px;
    }

    .warning-line .mono {
        color: var(--tr-ink);
    }

    .checkbox-danger :global(.tr-checkbox) {
        align-items: flex-start;
        color: var(--tr-danger);
    }

    .conflict-list {
        margin: 6px 0 0;
        padding-left: 18px;
        font-size: 11px;
    }

    .unrelated p {
        margin: 0 0 6px;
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
        .squash-controls {
            grid-template-columns: 1fr;
        }
    }
</style>
