<script lang="ts">
    import { onMount, tick } from 'svelte';
    import AmendDialog from './AmendDialog.svelte';
    import DiffView from './DiffView.svelte';
    import IgnoreDialog from './IgnoreDialog.svelte';
    import OperationOutputDialog from './OperationOutputDialog.svelte';
    import PartialStageView from './PartialStageView.svelte';
    import Icon from './ui/Icon.svelte';
    import HighlightPath from './ui/HighlightPath.svelte';
    import PathFilter from './ui/PathFilter.svelte';
    import { diffTruncated } from '../lib/diff';
    import { matchesPathFilter } from '../lib/filter';
    import type { ForgeLink } from '../lib/forge';
    import {
        commitChanges,
        fetchChangeDiff,
        fetchChanges,
        fetchGitSafety,
        revertFile,
        stageFiles,
        unstageFiles,
    } from '../lib/git';
    import type { GitBranch, GitChangeFile, GitDiff, GitOperation, GitSafety } from '../lib/git';
    import { confirm } from '../lib/confirm.svelte';
    import { loadCommitDraft, saveCommitDraft } from '../lib/commitDraft';
    import { operationExcerpt } from '../lib/operation';
    import { withMinimumSpin } from '../lib/spin';
    import { resolvedTheme } from '../lib/theme.svelte';
    import { tooltip } from '../lib/tooltip.svelte';

    interface Props {
        worktree: string;
        operations: GitOperation[];
        onCommitted: () => void;
        branch?: string;
        branchInfo?: GitBranch | null;
        remote?: string;
        mainBranch?: string;
        fromMain?: number;
        forgeLink?: ForgeLink | null;
        pullBlocked?: boolean;
        onSync?: (kind: 'pull' | 'push') => void;
        onSquash?: () => void;
        onFromMain?: () => void;
        onRefresh?: () => void | Promise<void>;
        onFetch?: () => void;
        fetching?: boolean;
        fileFilter: string;
        onFileFilter: (value: string) => void;
        selectedPath: string;
        selectedStaged: boolean;
        onSelectFile: (path: string | null, staged: boolean, replace?: boolean) => void;
    }

    const {
        worktree,
        operations,
        onCommitted,
        branch = '',
        branchInfo = null,
        remote = '',
        mainBranch = '',
        fromMain = 0,
        forgeLink = null,
        pullBlocked = false,
        onSync,
        onSquash,
        onFromMain,
        onRefresh,
        onFetch,
        fetching = false,
        fileFilter,
        onFileFilter,
        selectedPath,
        selectedStaged,
        onSelectFile,
    }: Props = $props();

    const terminalStates = new Set(['succeeded', 'failed', 'rejected', 'conflicted', 'cancelled']);

    let changes = $state<GitChangeFile[]>([]);
    let safety = $state<GitSafety | null>(null);
    let safetyError = $state('');
    let loading = $state(false);
    let refreshing = $state(false);
    let error = $state<string | null>(null);
    let diff = $state<GitDiff | null>(null);
    let diffLoading = $state(false);
    let diffError = $state<string | null>(null);
    let message = $state('');
    let draftRestored = false;
    let submitting = $state(false);
    let pendingOperation = $state('');
    let operationStartError = $state('');
    let operationResult = $state<GitOperation | null>(null);
    let detailsOpen = $state(false);
    let revision = $state(0);
    let loadSequence = 0;
    let messageInput: HTMLTextAreaElement | undefined = $state();
    let amendOpen = $state(false);
    let sidebarOpen = $state(true);
    let partialFor = $state<string | null>(null);
    let ignoreTarget = $state<GitChangeFile | null>(null);

    const maxMessageLines = 8;

    const allStaged = $derived(changes.filter(file => file.staged));
    const allUnstaged = $derived(changes.filter(file => file.unstaged && !file.untracked));
    const allUntracked = $derived(changes.filter(file => file.untracked));
    const hasUnstaged = $derived(changes.some(file => file.unstaged));
    const stagedFiles = $derived(allStaged.filter(file => matchesPathFilter(file, fileFilter)));
    const unstagedFiles = $derived(allUnstaged.filter(file => matchesPathFilter(file, fileFilter)));
    const untrackedFiles = $derived(allUntracked.filter(file => matchesPathFilter(file, fileFilter)));
    const visibleCount = $derived(stagedFiles.length + unstagedFiles.length + untrackedFiles.length);
    const stagedCount = $derived(allStaged.length);
    const busy = $derived(submitting || pendingOperation !== '');
    const canCommit = $derived(stagedCount > 0 && message.trim() !== '' && !busy);
    const publish = $derived(!branchInfo?.upstream);
    const canSync = $derived(Boolean(branchInfo?.worktreePath && remote && onSync) && !busy);
    const canPull = $derived(
        Boolean(branchInfo?.worktreePath && branchInfo?.upstream && remote && onSync) &&
            !busy &&
            !branchInfo?.upstreamGone &&
            !pullBlocked
    );
    const pullTooltip = $derived(
        !remote
            ? 'This repository has no remote'
            : busy
              ? 'Another operation is running'
              : !branchInfo?.upstream
                ? 'This branch has no upstream yet; publish it first'
                : branchInfo?.upstreamGone
                  ? `The upstream ${branchInfo?.upstream} no longer exists; push to recreate it first`
                  : pullBlocked
                    ? 'Commit or stash the staged or unstaged changes before pulling'
                    : `Fast-forward ${branch} from ${branchInfo?.upstream}`
    );
    const syncTooltip = $derived(
        !remote
            ? 'This repository has no remote'
            : busy
              ? 'Another operation is running'
              : publish
                ? `Publish ${branch} to ${remote}`
                : `Push ${branch} to ${remote}`
    );
    const fromMainTooltip = $derived(
        !mainBranch
            ? 'This project has no main branch'
            : fromMain === 0
              ? `${mainBranch} has no new commits`
              : `Merge ${mainBranch} into ${branch}`
    );
    const canFetch = $derived(Boolean(onFetch) && Boolean(remote) && !fetching && !busy);
    const fetchTooltip = $derived(
        !remote
            ? 'This repository has no remote'
            : fetching
              ? 'A fetch is already running'
              : busy
                ? 'Another operation is running'
                : 'Fetch the remote and refresh ahead/behind'
    );
    const selectedFile = $derived(changes.find(file => file.path === selectedPath) ?? null);
    const partialKey = $derived(selectedPath ? `${selectedPath}\u0000${selectedStaged}` : '');
    const partialActive = $derived(partialFor !== null && partialFor === partialKey);
    const partialAllowed = $derived(
        Boolean(selectedPath && (selectedStaged || (selectedFile && !selectedFile.untracked)))
    );
    const secrets = $derived(
        changes
            .filter(file => !file.staged && isSecretPath(file.path))
            .map(file => file.path)
    );
    const stagedSecrets = $derived(
        allStaged.filter(file => isSecretPath(file.path)).map(file => file.path)
    );
    const stagedBinaries = $derived(
        (safety?.stagedBinary ?? []).filter(path => allStaged.some(file => file.path === path))
    );
    const safetyWarning = $derived(
        Boolean(safety?.gitignoreMissing) ||
            stagedSecrets.length > 0 ||
            stagedBinaries.length > 0 ||
            Boolean(safetyError)
    );

    async function loadChanges(): Promise<void> {
        const sequence = ++loadSequence;
        loading = true;
        error = null;
        try {
            const [changesResult, safetyResult] = await Promise.allSettled([
                fetchChanges(worktree),
                fetchGitSafety(worktree),
            ]);
            if (sequence !== loadSequence) return;
            if (changesResult.status === 'rejected') throw changesResult.reason;
            changes = changesResult.value;
            if (safetyResult.status === 'fulfilled') {
                safety = safetyResult.value;
                safetyError = '';
            } else {
                safety = null;
                safetyError =
                    safetyResult.reason instanceof Error
                        ? safetyResult.reason.message
                        : 'could not check the staged files';
            }
            revision++;
            syncSelection();
        } catch (cause) {
            if (sequence === loadSequence) {
                error = cause instanceof Error ? cause.message : 'could not load the changes';
            }
        } finally {
            if (sequence === loadSequence) loading = false;
        }
    }

    // A manual refresh reloads the file list and the project inventory, so the
    // branch distance to main and the sync counters are not stale.
    async function refresh(): Promise<void> {
        if (refreshing) return;
        refreshing = true;
        try {
            await withMinimumSpin(
                (async () => {
                    const projectRefresh = (async () => {
                        await onRefresh?.();
                    })();
                    await Promise.allSettled([loadChanges(), projectRefresh]);
                })()
            );
        } finally {
            refreshing = false;
        }
    }

    function syncSelection(): void {
        const current = changes.find(file => file.path === selectedPath);
        if (current) {
            if (selectedStaged && current.staged) return;
            if (!selectedStaged && current.unstaged) return;
            if (current.staged) {
                onSelectFile(current.path, true, true);
                return;
            }
            if (current.unstaged) {
                onSelectFile(current.path, false, true);
                return;
            }
        }
        const first = untrackedFiles[0] ?? unstagedFiles[0] ?? stagedFiles[0];
        if (!first) {
            if (selectedPath) onSelectFile(null, false, true);
            return;
        }
        onSelectFile(first.path, first.staged && !first.unstaged, true);
    }

    function selectFile(file: GitChangeFile, staged: boolean): void {
        if (file.path === selectedPath && staged === selectedStaged) {
            onSelectFile(null, false);
            return;
        }
        onSelectFile(file.path, staged);
    }

    function isSelected(file: GitChangeFile, staged: boolean): boolean {
        return file.path === selectedPath && staged === selectedStaged;
    }

    function isSecretPath(path: string): boolean {
        const base = path.split('/').pop()?.toLowerCase() ?? '';
        if (base.endsWith('.example') || base.endsWith('.sample')) return false;
        if (base === '.env' || base.startsWith('.env.')) return true;
        if (base.endsWith('.pem') || base.endsWith('.key')) return true;
        return base === 'id_rsa' || base === 'id_ed25519';
    }

    function displayPath(file: GitChangeFile): string {
        return file.oldPath ? `${file.oldPath} → ${file.path}` : file.path;
    }

    async function runOperation(operation: Promise<{ operation: GitOperation }>): Promise<void> {
        submitting = true;
        operationStartError = '';
        operationResult = null;
        error = null;
        try {
            const result = await operation;
            pendingOperation = result.operation.id;
        } catch (cause) {
            submitting = false;
            operationStartError = cause instanceof Error ? cause.message : 'the Git operation could not be started';
        }
    }

    function stage(file: GitChangeFile): void {
        if (busy) return;
        void runOperation(stageFiles(worktree, [file.path]));
    }

    function unstage(file: GitChangeFile): void {
        if (busy) return;
        void runOperation(unstageFiles(worktree, [file.path]));
    }

    function stageAll(): void {
        if (busy || !hasUnstaged) return;
        void runOperation(stageFiles(worktree, [], true));
    }

    function unstageAll(): void {
        if (busy || stagedCount === 0) return;
        void runOperation(unstageFiles(worktree, [], true));
    }

    async function revert(file: GitChangeFile, staged: boolean): Promise<void> {
        if (busy || file.untracked) return;
        const path = displayPath(file);
        const confirmed = await confirm({
            title: 'Revert file',
            message: staged
                ? `Restore ${path} from HEAD and discard its staged and working tree changes? A staged new file is removed.`
                : `Restore ${path} from the index and discard its working tree changes?`,
            confirmLabel: 'Revert',
            danger: true,
        });
        if (!confirmed) return;
        void runOperation(revertFile(worktree, file.path, file.oldPath ?? '', staged));
    }

    function commit(): void {
        if (!canCommit) return;
        void runOperation(commitChanges(worktree, message));
    }

    // Grow the commit message with its content up to eight lines, then scroll.
    function resizeMessage(): void {
        const element = messageInput;
        if (!element) return;
        element.style.height = 'auto';
        const styles = window.getComputedStyle(element);
        const lineHeight = Number.parseFloat(styles.lineHeight) || 16.8;
        const padding =
            (Number.parseFloat(styles.paddingTop) || 0) + (Number.parseFloat(styles.paddingBottom) || 0);
        const borders =
            (Number.parseFloat(styles.borderTopWidth) || 0) +
            (Number.parseFloat(styles.borderBottomWidth) || 0);
        const maxHeight = lineHeight * maxMessageLines + padding + borders;
        const contentHeight = element.scrollHeight + borders;
        element.style.height = `${Math.ceil(Math.min(contentHeight, maxHeight))}px`;
        element.style.overflowY = contentHeight > maxHeight ? 'auto' : 'hidden';
    }

    onMount(() => {
        const handleResize = (): void => resizeMessage();
        window.addEventListener('resize', handleResize);
        return () => window.removeEventListener('resize', handleResize);
    });

    $effect(() => {
        message;
        void tick().then(resizeMessage);
    });

    $effect(() => {
        void loadChanges();
    });

    // Restore the draft once the worktree and its branch are known. The tab is
    // keyed by worktree, so this runs once per visited worktree.
    $effect(() => {
        if (draftRestored || !worktree || !branch) return;
        draftRestored = true;
        message = loadCommitDraft(worktree, branch);
    });

    $effect(() => {
        const path = selectedPath;
        const staged = selectedStaged;
        const appearance = resolvedTheme();
        revision;
        if (!path) {
            diff = null;
            diffError = null;
            diffLoading = false;
            return;
        }
        diffLoading = true;
        diffError = null;
        let cancelled = false;
        void (async () => {
            try {
                const result = await fetchChangeDiff(worktree, path, staged, appearance);
                if (!cancelled) diff = result;
            } catch (cause) {
                if (!cancelled) {
                    diffError = cause instanceof Error ? cause.message : 'could not render the diff';
                }
            } finally {
                if (!cancelled) diffLoading = false;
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
        operationStartError = '';
        operationResult = operation;
        if (operation.state === 'succeeded') {
            const committed = operation.kind === 'commit' || operation.kind === 'amend';
            void loadChanges().then(() => {
                if (!committed) return;
                if (operation.kind === 'commit') {
                    message = '';
                    saveCommitDraft(worktree, branch, '');
                }
                onCommitted();
            });
        }
    });
</script>

<div class="changes-root">
    {#if fromMain > 0 && onFromMain}
        <div class="main-banner" role="status">
            <Icon name="layers" size={14} />
            <div class="main-banner__body">
                <strong>Update from {mainBranch}</strong>
                <p>
                    {mainBranch} is {fromMain}
                    {fromMain === 1 ? 'commit' : 'commits'} ahead of {branch}. Merge it in before
                    pushing.
                </p>
            </div>
            <button type="button" class="btn btn--primary btn--sm" onclick={onFromMain}>
                from {mainBranch}
            </button>
        </div>
    {/if}
    {#if safetyWarning}
        <div class="safety-banner" role="status">
            <Icon name="warning" size={14} />
            <div class="safety-banner__body">
                <strong>Review before committing</strong>
                {#if safety?.gitignoreMissing}
                    <p>
                        No <span class="mono">.gitignore</span> in this worktree. Add one so build output
                        and secret files stay out of the index.
                    </p>
                {/if}
                {#if stagedSecrets.length > 0}
                    <p>Staged secret paths: <span class="mono">{stagedSecrets.join(', ')}</span></p>
                {/if}
                {#if stagedBinaries.length > 0}
                    <p>Staged binary files: <span class="mono">{stagedBinaries.join(', ')}</span></p>
                {/if}
                {#if safetyError}
                    <p>Safety check unavailable: {safetyError}</p>
                {/if}
            </div>
        </div>
    {/if}
    <div class="changes-body" class:changes-body--collapsed={!sidebarOpen}>
        <section class="change-pane">
        <div class="pane-head">
            <span class="faint">{changes.length} changed · {stagedCount} staged</span>
            <div class="pane-actions">
                <button
                    type="button"
                    class="btn btn--ghost btn--sm"
                    disabled={busy || !hasUnstaged}
                    use:tooltip={'Stage every unstaged and untracked file'}
                    onclick={stageAll}
                >
                    Stage all
                </button>
                <button
                    type="button"
                    class="btn btn--ghost btn--sm"
                    disabled={busy || stagedCount === 0}
                    use:tooltip={'Unstage every staged file'}
                    onclick={unstageAll}
                >
                    Unstage all
                </button>
                <button
                    type="button"
                    class="btn btn--ghost btn--sm"
                    disabled={loading || refreshing || busy}
                    aria-busy={loading || refreshing}
                    onclick={() => void refresh()}
                >
                    <Icon name="refresh" size={12} class={loading || refreshing ? 'spin' : ''} />
                    Refresh
                </button>
            </div>
        </div>

        {#if changes.length > 0}
            <PathFilter
                value={fileFilter}
                onchange={onFileFilter}
                shown={visibleCount}
                total={changes.length}
                placeholder="Filter changed files…"
                ariaLabel="Filter changed files"
            />
        {/if}

        {#if error}
            <p class="notice notice--error pane-notice">{error}</p>
        {/if}

        <div class="change-scroll">
            {#if loading && changes.length === 0}
                <p class="muted pane-note">Loading changes…</p>
            {:else if changes.length === 0}
                <p class="muted pane-note">The worktree is clean.</p>
            {:else}
                <section class="group">
                    <div class="group-head">
                        <span>Staged</span>
                        <span class="faint">{stagedFiles.length}{#if fileFilter} of {allStaged.length}{/if}</span>
                    </div>
                    {#each stagedFiles as file (file.path)}
                        <div class="change-row" class:active={isSelected(file, true)}>
                            <button type="button" class="change-select" onclick={() => selectFile(file, true)}>
                                <span class={`file-status file-status--${file.status}`}>{file.status}</span>
                                <HighlightPath text={displayPath(file)} query={fileFilter} />
                            </button>
                            <button
                                type="button"
                                class="btn btn--ghost btn--sm row-action"
                                disabled={busy}
                                onclick={() => unstage(file)}
                            >
                                Unstage
                            </button>
                            <button
                                type="button"
                                class="btn btn--ghost btn--sm row-action"
                                disabled={busy}
                                use:tooltip={'Restore this file from HEAD and discard its changes'}
                                onclick={() => void revert(file, true)}
                            >
                                Revert
                            </button>
                        </div>
                    {:else}
                        <p class="muted group-empty">{fileFilter ? 'No matches.' : 'Nothing staged.'}</p>
                    {/each}
                </section>

                <section class="group">
                    <div class="group-head">
                        <span>Unstaged</span>
                        <span class="faint">{unstagedFiles.length}{#if fileFilter} of {allUnstaged.length}{/if}</span>
                    </div>
                    {#each unstagedFiles as file (file.path)}
                        <div class="change-row" class:active={isSelected(file, false)}>
                            <button type="button" class="change-select" onclick={() => selectFile(file, false)}>
                                <span class={`file-status file-status--${file.status}`}>{file.status}</span>
                                <HighlightPath text={displayPath(file)} query={fileFilter} />
                            </button>
                            <button
                                type="button"
                                class="btn btn--ghost btn--sm row-action"
                                disabled={busy}
                                onclick={() => stage(file)}
                            >
                                Stage
                            </button>
                            <button
                                type="button"
                                class="btn btn--ghost btn--sm row-action"
                                disabled={busy}
                                use:tooltip={'Restore this file from the index and discard its working tree changes'}
                                onclick={() => void revert(file, false)}
                            >
                                Revert
                            </button>
                        </div>
                    {:else}
                        <p class="muted group-empty">{fileFilter ? 'No matches.' : 'Nothing unstaged.'}</p>
                    {/each}
                </section>

                <section class="group">
                    <div class="group-head">
                        <span>Untracked</span>
                        <span class="faint">{untrackedFiles.length}{#if fileFilter} of {allUntracked.length}{/if}</span>
                    </div>
                    {#each untrackedFiles as file (file.path)}
                        <div class="change-row" class:active={isSelected(file, false)}>
                            <button type="button" class="change-select" onclick={() => selectFile(file, false)}>
                                <span class="file-status file-status--?">?</span>
                                <HighlightPath text={file.path} query={fileFilter} />
                            </button>
                            <button
                                type="button"
                                class="btn btn--ghost btn--sm row-action"
                                disabled={busy}
                                onclick={() => stage(file)}
                            >
                                Stage
                            </button>
                            <button
                                type="button"
                                class="btn btn--ghost btn--sm row-action"
                                disabled={busy}
                                use:tooltip={'Add a .gitignore pattern for this file'}
                                onclick={() => (ignoreTarget = file)}
                            >
                                Ignore
                            </button>
                        </div>
                    {:else}
                        <p class="muted group-empty">{fileFilter ? 'No matches.' : 'No untracked files.'}</p>
                    {/each}
                </section>
            {/if}

            {#if secrets.length > 0}
                <p class="notice notice--warn secret-warning">
                    <Icon name="warning" size={13} />
                    Check for secrets before staging: <span class="mono">{secrets.join(', ')}</span>
                </p>
            {/if}
        </div>

        <div class="commit-box">
            <label class="field">
                <span class="field-label">Commit message</span>
                <textarea
                    class="input commit-input"
                    rows="3"
                    placeholder="Describe the staged change"
                    bind:this={messageInput}
                    bind:value={message}
                    disabled={busy}
                    oninput={(event) => saveCommitDraft(worktree, branch, event.currentTarget.value)}
                ></textarea>
            </label>
            <div class="commit-actions">
                <span class="faint">
                    {stagedCount} {stagedCount === 1 ? 'file' : 'files'} staged
                </span>
                <div class="commit-buttons">
                    <button
                        type="button"
                        class="btn btn--ghost btn--sm"
                        disabled={busy}
                        use:tooltip={'Rewrite the last commit message and staged files'}
                        onclick={() => (amendOpen = true)}
                    >
                        Amend…
                    </button>
                    {#if onSquash}
                        <button
                            type="button"
                            class="btn btn--ghost btn--sm"
                            disabled={busy}
                            use:tooltip={`Integrate ${branch} into another worktree`}
                            onclick={onSquash}
                        >
                            Merge…
                        </button>
                    {/if}
                    <button
                        type="button"
                        class="btn btn--primary btn--sm"
                        disabled={!canCommit}
                        use:tooltip={stagedCount === 0
                            ? 'Stage at least one file first'
                            : message.trim() === ''
                              ? 'Enter a commit message'
                              : 'Commit the staged files'}
                        onclick={commit}
                    >
                        {busy ? 'Working…' : 'Commit staged'}
                    </button>
                </div>
            </div>
            {#if operationStartError}
                <p class="notice notice--error commit-notice">{operationStartError}</p>
            {:else if operationResult}
                <div class="commit-result">
                    <p
                        class={`commit-result__text mono${operationResult.state !== 'succeeded' ? ' commit-result__text--error' : ''}`}
                    >
                        {operationExcerpt(operationResult)}
                    </p>
                    <button
                        type="button"
                        class="btn btn--ghost btn--sm"
                        onclick={() => (detailsOpen = true)}
                    >
                        Details
                    </button>
                </div>
            {/if}
        </div>

        {#if branchInfo}
            <div class="branch-bar">
                <span class="branch-pill mono" use:tooltip={branchInfo.ref}>{branch}</span>
                {#if branchInfo.upstream}
                    <span class="mono faint branch-upstream">{branchInfo.upstream}</span>
                {/if}
                {#if branchInfo.upstreamGone}
                    <span class="chip chip--warn">upstream gone</span>
                {/if}
                {#if branchInfo.ahead}
                    <span
                        class="branch-sync branch-sync--ahead"
                        use:tooltip={`${branchInfo.ahead} commit${branchInfo.ahead === 1 ? '' : 's'} to push`}
                    >
                        ↑{branchInfo.ahead}
                    </span>
                {/if}
                {#if branchInfo.behind}
                    <span
                        class="branch-sync branch-sync--behind"
                        use:tooltip={`${branchInfo.behind} commit${branchInfo.behind === 1 ? '' : 's'} to pull`}
                    >
                        ↓{branchInfo.behind}
                    </span>
                {/if}
                <div class="branch-actions">
                    {#if onFromMain}
                        <button
                            type="button"
                            class="btn btn--ghost btn--sm"
                            disabled={fromMain === 0 || busy}
                            use:tooltip={fromMainTooltip}
                            onclick={onFromMain}
                        >
                            from {mainBranch}
                        </button>
                    {/if}
                    {#if onFetch && remote}
                        <button
                            type="button"
                            class="btn btn--ghost btn--sm"
                            disabled={!canFetch}
                            use:tooltip={fetchTooltip}
                            onclick={onFetch}
                        >
                            <Icon name="refresh" size={12} class={fetching ? 'spin' : ''} />
                            Fetch
                        </button>
                    {/if}
                    <button
                        type="button"
                        class="btn btn--ghost btn--sm"
                        disabled={!canPull}
                        use:tooltip={pullTooltip}
                        onclick={() => onSync?.('pull')}
                    >
                        <Icon name="pull" size={12} />
                        Pull
                    </button>
                    <button
                        type="button"
                        class="btn btn--ghost btn--sm"
                        disabled={!canSync}
                        use:tooltip={syncTooltip}
                        onclick={() => onSync?.('push')}
                    >
                        <Icon name="push" size={12} />
                        {publish ? 'Publish' : 'Push'}
                    </button>
                    {#if forgeLink}
                        <a
                            class="btn btn--ghost btn--sm branch-pr"
                            href={forgeLink.url}
                            target="_blank"
                            rel="noreferrer"
                            use:tooltip={`Open ${forgeLink.provider} ${forgeLink.shortLabel}`}
                        >
                            <Icon name="pull-request" size={12} />
                            {forgeLink.shortLabel}
                        </a>
                    {/if}
                </div>
            </div>
        {/if}
    </section>

    <section class="diff-pane">
        <div class="pane-head">
            <div class="diff-head-main">
                <button
                    type="button"
                    class="icon-btn icon-btn--inline"
                    aria-expanded={sidebarOpen}
                    aria-label={sidebarOpen ? 'Hide the change list' : 'Show the change list'}
                    use:tooltip={sidebarOpen ? 'Hide the change list' : 'Show the change list'}
                    onclick={() => (sidebarOpen = !sidebarOpen)}
                >
                    <span class="chevron-toggle" class:chevron-toggle--open={sidebarOpen}>
                        <Icon name="chevron" size={14} />
                    </span>
                </button>
                {#if selectedPath}
                    <span class="mono truncate">{selectedStaged ? 'staged · ' : ''}{selectedPath}</span>
                {:else}
                    <span class="faint">Select a file to see its diff</span>
                {/if}
            </div>
            {#if diffTruncated(diff?.patch, diff?.truncated)}
                <span
                    class="chip chip--warn diff-truncated"
                    use:tooltip={'The patch is cut off at the diff limit'}
                >
                    <Icon name="warning" size={11} />
                    Diff truncated
                </span>
            {/if}
            {#if partialAllowed && !partialActive}
                <button
                    type="button"
                    class="btn btn--ghost btn--sm partial-toggle"
                    disabled={busy}
                    use:tooltip={selectedStaged
                        ? 'Choose individual lines to remove from the index'
                        : 'Choose individual lines to add to the index'}
                    onclick={() => (partialFor = partialKey)}
                >
                    {selectedStaged ? 'Unstage lines…' : 'Stage lines…'}
                </button>
            {/if}
            {#if diff?.diffTool && !partialActive}
                <span class="diff-tool mono faint">{diff.diffTool}</span>
            {/if}
        </div>
        {#if partialActive && selectedPath}
            <PartialStageView
                {worktree}
                file={selectedPath}
                staged={selectedStaged}
                {revision}
                {operations}
                onClose={() => (partialFor = null)}
                onStarted={(id) => {
                    submitting = false;
                    operationStartError = '';
                    operationResult = null;
                    pendingOperation = id;
                }}
            />
        {:else if diffError}
            <p class="notice notice--error pane-notice">{diffError}</p>
        {:else}
            <DiffView
                diff={diff?.patch ?? ''}
                diffTool={diff?.diffTool ?? ''}
                loading={diffLoading}
                emptyText={selectedPath ? 'No textual diff for this file.' : 'Select a file to see its diff.'}
                resetKey={partialKey}
            />
        {/if}
    </section>
    </div>
</div>

{#if amendOpen}
    <AmendDialog
        {worktree}
        {operations}
        onClose={() => (amendOpen = false)}
        onFinished={() => {
            void loadChanges();
            onCommitted();
        }}
    />
{/if}

{#if detailsOpen && operationResult}
    <OperationOutputDialog
        operation={operationResult}
        now={Date.now()}
        onClose={() => (detailsOpen = false)}
    />
{/if}

{#if ignoreTarget}
    <IgnoreDialog
        {worktree}
        file={ignoreTarget.path}
        {operations}
        onClose={() => (ignoreTarget = null)}
        onFinished={() => void loadChanges()}
    />
{/if}

<style>
    .changes-root {
        display: flex;
        flex: 1;
        flex-direction: column;
        min-height: 0;
    }

    .main-banner {
        display: flex;
        flex: none;
        gap: 10px;
        align-items: flex-start;
        margin: 12px 16px 0;
        padding: 9px 12px;
        color: var(--ink-2);
        background: var(--info-soft);
        border: 1px solid var(--info);
        border-radius: var(--radius-sm);
    }

    .main-banner > :global(.ico) {
        flex: none;
        margin-top: 1px;
        color: var(--info);
    }

    .main-banner__body {
        flex: 1;
        min-width: 0;
    }

    .main-banner strong {
        display: block;
        color: var(--info);
        font-size: 10px;
        font-weight: 700;
        letter-spacing: 0.04em;
        text-transform: uppercase;
    }

    .main-banner p {
        margin: 3px 0 0;
        font-size: 10.5px;
        line-height: 1.4;
        overflow-wrap: anywhere;
    }

    .main-banner .btn {
        flex: none;
        align-self: center;
    }

    .safety-banner {
        display: flex;
        flex: none;
        gap: 10px;
        align-items: flex-start;
        margin: 12px 16px 0;
        padding: 9px 12px;
        color: var(--ink-2);
        background: var(--warning-soft);
        border: 1px solid var(--warning);
        border-radius: var(--radius-sm);
    }

    .safety-banner > :global(.ico) {
        flex: none;
        margin-top: 1px;
        color: var(--warning);
    }

    .safety-banner__body {
        min-width: 0;
        max-height: 150px;
        overflow-y: auto;
    }

    .safety-banner strong {
        display: block;
        color: var(--warning);
        font-size: 10px;
        font-weight: 700;
        letter-spacing: 0.04em;
        text-transform: uppercase;
    }

    .safety-banner p {
        margin: 3px 0 0;
        font-size: 10.5px;
        line-height: 1.4;
        overflow-wrap: anywhere;
    }

    .safety-banner .mono {
        color: var(--ink);
    }

    .changes-body {
        display: grid;
        flex: 1;
        grid-template-columns: minmax(420px, 640px) minmax(0, 1fr);
        min-height: 0;
    }

    /* The commit box needs roughly 80 monospace columns at 11.5px. */
    .changes-body--collapsed {
        grid-template-columns: minmax(0, 1fr);
    }

    .changes-body--collapsed .change-pane {
        display: none;
    }

    .diff-truncated {
        flex: none;
        height: 18px;
        padding: 0 7px;
        font-size: 9px;
    }

    .partial-toggle {
        flex: none;
        height: 20px;
        font-size: 9.5px;
    }

    .diff-head-main {
        display: flex;
        flex: 1;
        gap: 8px;
        align-items: center;
        min-width: 0;
    }

    .chevron-toggle {
        display: inline-flex;
    }

    .chevron-toggle--open {
        transform: rotate(180deg);
    }

    .change-pane {
        display: flex;
        flex-direction: column;
        min-height: 0;
        border-right: 1px solid var(--line);
    }

    .pane-head {
        display: flex;
        flex: none;
        flex-wrap: wrap;
        gap: 8px;
        align-items: center;
        justify-content: space-between;
        padding: 12px;
        font-size: 10.5px;
    }

    .pane-actions {
        display: flex;
        flex-wrap: wrap;
        gap: 4px;
        align-items: center;
    }

    .change-pane :global(.path-filter) {
        padding: 0 12px 12px;
    }

    .pane-note {
        padding: 0;
    }

    .pane-notice {
        flex: none;
        margin: 12px 12px 0;
    }

    .change-scroll {
        flex: 1;
        min-height: 0;
        padding: 12px;
        overflow-y: auto;
        scrollbar-gutter: stable;
    }

    .group {
        margin-bottom: 12px;
        border: 1px solid var(--line);
        border-radius: var(--radius-sm);
        overflow: hidden;
    }

    .group:last-child {
        margin-bottom: 0;
    }

    .group-head {
        display: flex;
        gap: 8px;
        align-items: center;
        padding: 6px 8px;
        border-bottom: 1px solid var(--line);
        background: var(--bg);
        font-size: 10px;
        font-weight: 650;
        text-transform: uppercase;
        letter-spacing: 0.04em;
    }

    .group-empty {
        margin: 0;
        padding: 6px 8px;
        font-size: 10.5px;
    }

    .change-row {
        display: flex;
        gap: 6px;
        align-items: center;
        border-bottom: 1px solid var(--line);
    }

    .change-row:last-child {
        border-bottom: 0;
    }

    .change-row:hover {
        background: var(--bg-hover);
    }

    .change-row.active {
        background: var(--bg-active);
        box-shadow: inset 2px 0 var(--accent);
    }

    .change-select {
        display: flex;
        flex: 1;
        gap: 8px;
        align-items: center;
        min-width: 0;
        padding: 5px 8px;
        border: 0;
        background: transparent;
        color: inherit;
        font-size: 12px;
        text-align: left;
    }

    .row-action {
        flex: none;
        margin-right: 4px;
    }

    .file-status {
        width: 16px;
        flex: none;
        font-family: var(--font-mono);
        font-size: 9.5px;
        font-weight: 650;
    }

    .file-status--A {
        color: var(--success);
    }

    .file-status--M {
        color: var(--accent);
    }

    .file-status--D {
        color: var(--danger);
    }

    .file-status--R,
    .file-status--C {
        color: var(--info);
    }

    .file-status--U {
        color: var(--warning);
    }

    .file-status--\? {
        color: var(--faint);
    }

    .secret-warning {
        display: flex;
        gap: 6px;
        align-items: flex-start;
        margin: 12px 0 0;
    }

    .commit-box {
        flex: none;
        padding: 12px;
        border-top: 1px solid var(--line);
        background: var(--bg-elevated);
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

    .commit-input {
        min-height: 62px;
        overflow-y: hidden;
        resize: none;
        font-family: var(--font-mono);
        font-size: 11.5px;
        line-height: 1.45;
    }

    .commit-actions {
        display: flex;
        gap: 8px;
        align-items: center;
        justify-content: space-between;
        margin-top: 12px;
        font-size: 10.5px;
    }

    .commit-buttons {
        display: flex;
        gap: 6px;
        align-items: center;
    }

    .commit-notice {
        margin: 12px 0 0;
        white-space: pre-wrap;
    }

    .commit-result {
        display: flex;
        gap: 8px;
        align-items: flex-start;
        margin-top: 12px;
    }

    .commit-result__text {
        flex: 1;
        min-width: 0;
        margin: 0;
        display: -webkit-box;
        overflow: hidden;
        font-size: 9.5px;
        line-height: 1.4;
        white-space: pre-wrap;
        overflow-wrap: anywhere;
        -webkit-box-orient: vertical;
        -webkit-line-clamp: 2;
        line-clamp: 2;
    }

    .commit-result__text--error {
        color: var(--danger);
    }

    .branch-bar {
        display: flex;
        flex: none;
        flex-wrap: wrap;
        gap: 6px;
        align-items: center;
        padding: 12px;
        border-top: 1px solid var(--line);
        background: var(--bg);
        font-size: 10px;
    }

    .branch-pill {
        padding: 0 6px;
        border-radius: var(--radius-pill);
        background: var(--accent-soft);
        color: var(--accent);
        font-size: 9.5px;
        font-weight: 600;
        white-space: nowrap;
    }

    .branch-upstream {
        min-width: 0;
        font-size: 9.5px;
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
    }

    .branch-sync {
        font-family: var(--font-mono);
        font-size: 9.5px;
        font-weight: 600;
    }

    .branch-sync--ahead {
        color: var(--warning);
    }

    .branch-sync--behind {
        color: var(--info);
    }

    .branch-actions {
        display: flex;
        gap: 4px;
        align-items: center;
        margin-left: auto;
    }

    .branch-pr {
        text-decoration: none;
    }

    .diff-pane {
        display: flex;
        flex-direction: column;
        min-width: 0;
        min-height: 0;
        padding: 0 16px 16px;
        overflow: hidden;
    }

    .diff-tool {
        font-size: 9px;
        letter-spacing: 0.04em;
        text-transform: uppercase;
    }

    @media (max-width: 860px) {
        .changes-body {
            grid-template-rows: minmax(220px, 46vh) minmax(0, 1fr);
            grid-template-columns: 1fr;
        }

        .changes-body--collapsed {
            grid-template-rows: minmax(0, 1fr);
        }

        .change-pane {
            border-right: 0;
            border-bottom: 1px solid var(--line);
        }
    }
</style>
