<script lang="ts">
    import { onMount, tick } from 'svelte';
    import { Alert, Button, Chip, IconButton, Tooltip } from 'tool-roll';
    import AmendDialog from './AmendDialog.svelte';
    import BranchDeleteDialog from './BranchDeleteDialog.svelte';
    import DiffView from './DiffView.svelte';
    import ChangesTab from './ChangesTab.svelte';
    import CombineDialog from './CombineDialog.svelte';
    import GitOperations from './GitOperations.svelte';
    import HistoryGraph from './HistoryGraph.svelte';
    import PushAllDialog from './PushAllDialog.svelte';
    import SquashDialog from './SquashDialog.svelte';
    import SyncDialog from './SyncDialog.svelte';
    import TagDialog from './TagDialog.svelte';
    import TagDeleteDialog from './TagDeleteDialog.svelte';
    import WorktreeDeleteDialog from './WorktreeDeleteDialog.svelte';
    import Icon from './ui/Icon.svelte';
    import HighlightPath from './ui/HighlightPath.svelte';
    import PathFilter from './ui/PathFilter.svelte';
    import Select from './ui/Select.svelte';
    import { cancelGitOperation, deleteOrphanCommit, fetchCommitDetail, fetchGraph, fetchInventory, fetchRemote, pushTag, withSelectedRef } from '../lib/git';
    import type {
        GitBranch,
        GitCommitDetail,
        GitGraph,
        GitInventory,
        GitOperation,
        GitWorktreeState,
    } from '../lib/git';
    import { diffTruncated } from '../lib/diff';
    import { matchesPathFilter } from '../lib/filter';
    import { absoluteTime, baseName, relativeTime } from '../lib/format';
    import {
        isTerminalOperation,
        operationDuration,
        operationKindLabel,
    } from '../lib/operation';
    import { signatureInfo } from '../lib/signature';
    import { copyText } from '../lib/clipboard';
    import { confirm } from '../lib/confirm.svelte';
    import { gitURL } from '../lib/router';
    import { withMinimumSpin } from '../lib/spin';
    import { forgeCompareLink } from '../lib/forge';
    import type { GitTab } from '../lib/router';
    import { resolvedTheme } from '../lib/theme.svelte';
    import { modalFocus } from '../lib/focusTrap';
    import { tooltipAttachment } from '../lib/tooltip.svelte';

    interface Props {
        projectID: string;
        tab: GitTab;
        commit: string | null;
        worktree: string | null;
        branch: string | null;
        base: string | null;
        head: string | null;
        headCommit: string | null;
        filter: string;
        detailFilter: string;
        file: string | null;
        staged: boolean;
        detailFile: string | null;
        combineMode: boolean;
        combineSelection: string[];
        operations: GitOperation[];
        graphLimit?: number;
        allowUnrelatedHistories?: boolean;
        now: number;
        onClose: () => void;
        onTab: (tab: GitTab) => void;
        onSelectBranch: (branch: string) => void;
        onSelectCommit: (hash: string | null) => void;
        onSelectCompareRefs: (base: string, head: string) => void;
        onSelectHeadCommit: (hash: string | null) => void;
        onSelectFilter: (value: string) => void;
        onSelectDetailFilter: (value: string) => void;
        onSelectFile: (file: string | null, staged: boolean, replace?: boolean) => void;
        onSelectDetailFile: (file: string | null) => void;
        onSetCombineMode: (enabled: boolean) => void;
        onSetCombineSelection: (hashes: string[]) => void;
        onCompare: (base: string, head: string, mode?: 'feature' | 'both') => void;
        onOpenWorktreeChanges: (path: string) => void;
        onWorktreeRemoved: (path: string, replacement?: string | null) => void;
    }

    const {
        projectID,
        tab,
        commit,
        worktree,
        branch: focusBranch,
        base: routeBase,
        head: routeHead,
        headCommit: routeHeadCommit,
        filter: routeFilter,
        detailFilter: routeDetailFilter,
        file: routeFile,
        staged: routeStaged,
        detailFile: routeDetailFile,
        combineMode,
        combineSelection,
        operations,
        graphLimit = 200,
        allowUnrelatedHistories = false,
        now,
        onClose,
        onTab,
        onSelectBranch,
        onSelectCommit,
        onSelectCompareRefs,
        onSelectHeadCommit,
        onSelectFilter,
        onSelectDetailFilter,
        onSelectFile,
        onSelectDetailFile,
        onSetCombineMode,
        onSetCombineSelection,
        onCompare,
        onOpenWorktreeChanges,
        onWorktreeRemoved,
    }: Props = $props();

    const graphPageSize = $derived(graphLimit > 0 ? graphLimit : 200);
    const terminalStates = new Set(['succeeded', 'failed', 'rejected', 'conflicted', 'cancelled']);

    let inventory = $state<GitInventory | null>(null);
    let graph = $state<GitGraph | null>(null);
    let loading = $state(false);
    let loadingMore = $state(false);
    let refreshingHistory = $state(false);
    let refreshingBranches = $state(false);
    let error = $state<string | null>(null);
    let syncError = $state<string | null>(null);
    let detail = $state<GitCommitDetail | null>(null);
    let detailLoadedHash = '';
    let detailRevision = $state(0);
    let detailLoading = $state(false);
    let detailError = $state<string | null>(null);
    let commitSidebarOpen = $state(true);
    const selectedFiles = $derived(routeDetailFile ? [routeDetailFile] : []);
    let squashSource = $state<string | null>(null);
    let integrateTarget = $state<string | null>(null);
    let combineRequest = $state<{ commits: string[]; target: string } | null>(null);
    let syncRequest = $state<{ kind: 'pull' | 'push'; branch: GitBranch; remote: string } | null>(
        null
    );
    let tagCommit = $state<string | null>(null);
    let tagDelete = $state<string | null>(null);
    let worktreeDelete = $state<GitWorktreeState | null>(null);
    let branchDelete = $state<string | null>(null);
    let pushAllOpen = $state(false);
    let rewriteHead = $state<string | null>(null);
    let pendingMergeCleanup = $state<{
        operationId: string;
        source: string;
        target: string;
    } | null>(null);
    let mergeCleanup = $state<{ source: string; target: string } | null>(null);
    let seenTerminalOperations = new Set<string>();
    let operationWatchProject = '';
    let operationsSeeded = false;
    let copiedLink = $state('');
    let deleteBusy = $state(false);
    let deleteError = $state('');
    let pendingDelete = $state('');
    let deletingHash = $state('');
    let graphSequence = 0;
    let inventorySequence = 0;
    let graphProject = '';
    let branchList = $state<HTMLDivElement>();
    // Worktree paths deleted by a merge cleanup, mapped to the worktree that
    // received the merge. loadInventory uses the target as the replacement
    // before falling back to the project's main worktree.
    const removalTargets = new Map<string, string>();

    const mainBranch = $derived(inventory?.branches.find(branch => branch.main)?.name ?? 'main');
    const hasMainBranch = $derived(Boolean(inventory?.branches.some(branch => branch.main)));
    const currentBranch = $derived(
        inventory?.branches.find(branch => branch.current && !branch.remote)?.name ?? mainBranch
    );
    // The branch compare selection is URL-backed so it survives tab switches
    // and the round trip through the Compare drawer.
    const defaultCompareBase = $derived(
        inventory?.branches.find(branch => branch.main)?.name ?? ''
    );
    const defaultCompareHead = $derived(
        inventory?.branches.find(branch => branch.current && !branch.main)?.name ?? defaultCompareBase
    );
    const compareBase = $derived(routeBase || defaultCompareBase);
    const compareHead = $derived(routeHead || defaultCompareHead);
    // The History HEAD is the Ctrl-selected commit next to the opened BASE.
    const headCommit = $derived(
        routeHeadCommit && commit && routeHeadCommit !== commit ? routeHeadCommit : null
    );
    const changesWorktree = $derived(worktree || inventory?.project.mainWorktree || '');
    const changesBranch = $derived(
        inventory?.worktrees.find(state => state.path === changesWorktree)?.branch ?? ''
    );
    const changesBranchInfo = $derived(
        inventory?.branches.find(branch => !branch.remote && branch.name === changesBranch) ?? null
    );
    const changesModified = $derived(
        inventory?.worktrees.find(state => state.path === changesWorktree)?.modified ?? false
    );
    const changesRemote = $derived(
        changesBranchInfo && (inventory?.remotes?.length ?? 0) > 0
            ? branchRemote(changesBranchInfo)
            : ''
    );
    const changesForgeLink = $derived(
        changesBranchInfo ? branchForgeLink(changesBranchInfo) : null
    );
    const changesMainAhead = $derived(
        changesBranchInfo && !changesBranchInfo.main ? (changesBranchInfo.mainAhead ?? 0) : 0
    );
    const changesCanIntegrate = $derived(
        Boolean(
            hasMainBranch &&
                changesWorktree &&
                changesBranch &&
                changesBranch !== 'detached' &&
                changesBranch !== mainBranch
        )
    );
    const worktreeOptions = $derived(
        (inventory?.worktrees ?? []).map(state => ({
            value: state.path,
            label: `${baseName(state.path)} · ${state.branch}`,
            hint: state.path === inventory?.project.mainWorktree ? 'main' : undefined,
        }))
    );
    const compareOptions = $derived([
        ...(inventory?.branches ?? []).map(branch => ({
            value: branch.name,
            label: branch.name,
            hint: branch.remote ? 'remote' : undefined,
        })),
        ...(inventory?.tags ?? []).map(tag => ({ value: tag, label: tag, hint: 'tag' })),
    ]);
    const compareBaseOptions = $derived(withSelectedRef(compareOptions, compareBase));
    const compareHeadOptions = $derived([
        ...withSelectedRef(compareOptions, compareHead),
        { value: '@WORKTREE', label: 'Working tree', hint: 'uncommitted' },
    ]);
    const projectOperations = $derived(
        operations.filter(operation => operation.project === projectID)
    );
    const runningOperation = $derived(
        projectOperations.find(operation => !isTerminalOperation(operation)) ?? null
    );
    const projectBusy = $derived(Boolean(runningOperation));
    const lastFetch = $derived(
        [...projectOperations].reverse().find(operation => operation.kind === 'fetch' && operation.state === 'succeeded')
    );
    const goneUpstreams = $derived(
        (inventory?.branches ?? []).filter(branch => branch.upstreamGone)
    );
    const removedRemoteRefs = $derived(lastFetch?.removedRefs ?? []);
    const runningFetch = $derived(
        projectOperations.find(
            operation => operation.kind === 'fetch' && (operation.state === 'running' || operation.state === 'queued')
        )
    );
    const fetchWorktree = $derived(
        inventory?.project.mainWorktree || inventory?.worktrees[0]?.path || ''
    );
    const selectedGraphCommit = $derived(
        graph?.commits.find(item => item.hash === commit) ?? null
    );
    const detailFiles = $derived(
        (detail?.files ?? []).filter(file => matchesPathFilter(file, routeDetailFilter))
    );
    const canDeleteCommit = $derived(
        Boolean(selectedGraphCommit?.deletable && commit && !deleteBusy && pendingDelete === '')
    );
    const compactGraph = $derived(Boolean(commit) && !combineMode);
    const compactGraphWidth = $derived.by(() => {
        let max = 0;
        for (const item of graph?.commits ?? []) {
            max = Math.max(max, item.lane);
            for (const lane of item.parentLanes ?? []) max = Math.max(max, lane);
            for (const lane of item.occupied ?? []) max = Math.max(max, lane);
        }
        const lanes = Math.max(max + 1, 1);
        return Math.max(128, Math.min(232, lanes * 12 + 104));
    });
    // A branch can be checked out in only one worktree, so the selected commit
    // identifies the worktree whose tip a rewrite would move.
    const rewriteWorktree = $derived.by(() => {
        if (!detail || !inventory) return null;
        for (const state of inventory.worktrees) {
            const tip = inventory.branches.find(
                branch => !branch.remote && branch.name === state.branch
            )?.commit;
            if (tip && tip === detail.hash) return state.path;
        }
        return null;
    });
    const canRewriteLast = $derived(Boolean(detail && rewriteWorktree));

    async function loadInventory(): Promise<void> {
        const sequence = ++inventorySequence;
        try {
            const result = await fetchInventory(projectID);
            // A stale response must not overwrite a newer inventory or trigger
            // removal handling for a worktree the newer response still has.
            if (sequence !== inventorySequence) return;
            inventory = result;
            // A merge followed by a worktree cleanup removes the checkout that
            // the Changes view was showing. Replace it with the merge target,
            // while any other removal falls back to the project's main worktree.
            if (worktree && !inventory.worktrees.some(state => state.path === worktree)) {
                const remembered = removalTargets.get(worktree) ?? null;
                const replacement =
                    remembered && inventory.worktrees.some(state => state.path === remembered)
                        ? remembered
                        : null;
                removalTargets.delete(worktree);
                onWorktreeRemoved(worktree, replacement);
            }
        } catch (cause) {
            if (sequence !== inventorySequence) return;
            error = cause instanceof Error ? cause.message : 'could not load the project';
        }
    }

    async function loadGraph(reset = true): Promise<void> {
        const sequence = ++graphSequence;
        if (reset) {
            loading = true;
            error = null;
            // A refresh keeps the rendered graph in place until the new
            // window arrives; only a project switch starts without one.
            if (graphProject !== projectID) {
                graph = null;
                graphProject = projectID;
            }
        } else {
            loadingMore = true;
        }
        try {
            // Append-by-skip would mix two independently computed lane windows.
            // Reload the whole window larger instead, so rails stay continuous.
            const limit = reset ? graphPageSize : (graph?.commits.length ?? 0) + graphPageSize;
            const result = await fetchGraph(projectID, limit, 0);
            if (sequence !== graphSequence) return;
            graph = result;
            if (reset && routeHeadCommit !== null) {
                const hashes = new Set(result.commits.map(item => item.hash));
                if (routeHeadCommit === commit || !hashes.has(routeHeadCommit)) {
                    onSelectHeadCommit(null);
                }
            }
        } catch (cause) {
            if (sequence === graphSequence) {
                error = cause instanceof Error ? cause.message : 'could not load the commit graph';
            }
        } finally {
            if (sequence === graphSequence) {
                loading = false;
                loadingMore = false;
            }
        }
    }

    async function refreshHistory(): Promise<void> {
        if (refreshingHistory) return;
        refreshingHistory = true;
        try {
            await withMinimumSpin(
                (async () => {
                    await Promise.allSettled([loadInventory(), loadGraph(true)]);
                    detailRevision++;
                })()
            );
        } finally {
            refreshingHistory = false;
        }
    }

    async function refreshBranches(): Promise<void> {
        if (refreshingBranches) return;
        refreshingBranches = true;
        try {
            await withMinimumSpin(loadInventory());
        } finally {
            refreshingBranches = false;
        }
    }

    onMount(() => {
        const previousOverflow = document.body.style.overflow;
        document.body.style.overflow = 'hidden';
        // Re-read the inventory when the window regains focus. This is a
        // one-shot refresh, not polling, so a commit made in a terminal is
        // reflected without a manual Refresh.
        const handleFocus = (): void => {
            if (document.visibilityState !== 'visible') return;
            void loadInventory();
        };
        window.addEventListener('focus', handleFocus);
        document.addEventListener('visibilitychange', handleFocus);
        void loadInventory();
        void loadGraph(true);
        return () => {
            document.body.style.overflow = previousOverflow;
            window.removeEventListener('focus', handleFocus);
            document.removeEventListener('visibilitychange', handleFocus);
        };
    });

    $effect(() => {
        const target = focusBranch;
        const loaded = inventory;
        if (!target || tab !== 'branches' || !loaded) return;
        void tick().then(() => {
            const row = branchList?.querySelector<HTMLElement>('[data-branch-focus="true"]');
            row?.scrollIntoView({ block: 'nearest' });
        });
    });

    $effect(() => {
        const hash = commit;
        const files = selectedFiles;
        const revision = detailRevision;
        void revision;
        const appearance = resolvedTheme();
        if (!hash) {
            detail = null;
            detailLoadedHash = '';
            detailError = null;
            detailLoading = false;
            return;
        }
        if (hash !== detailLoadedHash) {
            // Never keep the previous commit's metadata and diff on screen
            // while the new selection loads.
            detail = null;
            detailLoadedHash = hash;
        }
        detailLoading = true;
        detailError = null;
        let cancelled = false;
        void (async () => {
            try {
                const result = await fetchCommitDetail(projectID, hash, files, appearance);
                if (!cancelled) detail = result;
            } catch (cause) {
                if (!cancelled) {
                    detailError = cause instanceof Error ? cause.message : 'could not load the commit';
                }
            } finally {
                if (!cancelled) detailLoading = false;
            }
        })();
        return () => {
            cancelled = true;
        };
    });

    $effect(() => {
        // The opened commit is the base; a HEAD cannot exist without it or be
        // the base itself.
        if (routeHeadCommit !== null && (!commit || routeHeadCommit === commit)) {
            onSelectHeadCommit(null);
        }
    });

    function selectCommit(hash: string): void {
        deleteError = '';
        const next = commit === hash ? null : hash;
        if (next !== commit) onSelectHeadCommit(null);
        onSelectCommit(next);
    }

    function toggleCompareCommit(hash: string): void {
        // BASE is the opened commit; Ctrl/Cmd marks one other commit as HEAD.
        if (!commit) {
            selectCommit(hash);
            return;
        }
        if (hash === commit) return;
        onSelectHeadCommit(headCommit === hash ? null : hash);
    }

    function clearHeadCommit(): void {
        onSelectHeadCommit(null);
    }

    function compareSelected(): void {
        if (!commit || !headCommit) return;
        // Two explicit commits compare directly instead of through a merge base.
        onCompare(commit, headCommit, 'both');
    }

    function clearCommit(): void {
        deleteError = '';
        onSelectCommit(null);
    }

    function compareFrom(hash: string, side: 'base' | 'head'): void {
        if (side === 'base') {
            const head = currentBranch === hash || currentBranch === '' ? mainBranch : currentBranch;
            onCompare(hash, head);
            return;
        }
        onCompare(mainBranch, hash);
    }

    function runCompare(): void {
        if (!compareBase || !compareHead) return;
        onCompare(compareBase, compareHead);
    }

    function selectDetailFile(path: string): void {
        onSelectDetailFile(selectedFiles.length === 1 && selectedFiles[0] === path ? null : path);
    }

    function worktreeFlags(path: string): string[] {
        const state = inventory?.worktrees.find(worktree => worktree.path === path);
        if (!state) return [];
        const flags: string[] = [];
        if (state.dirty) flags.push('dirty');
        if (state.squash) flags.push('squash');
        if (state.merge) flags.push('merge');
        if (state.rebase) flags.push('rebase');
        if (state.cherryPick) flags.push('cherry-pick');
        if (state.conflicts.length > 0) flags.push(`${state.conflicts.length} conflicts`);
        return flags;
    }

    function openChanges(path?: string): void {
        if (path) onOpenWorktreeChanges(path);
    }

    function openSquash(source: string): void {
        if (projectBusy) return;
        integrateTarget = null;
        squashSource = source;
    }

    // A reverse merge brings the main branch into one worktree. It opens the
    // same dialog with the target already chosen and a merge commit preselected.
    function openIntegrate(path: string): void {
        if (projectBusy) return;
        squashSource = null;
        integrateTarget = path;
    }

    function toggleCombineMode(): void {
        if (combineMode) {
            onSetCombineMode(false);
            return;
        }
        onSelectHeadCommit(null);
        onSetCombineMode(true);
    }

    function toggleCombine(hash: string): void {
        if (combineSelection.includes(hash)) {
            onSetCombineSelection(combineSelection.filter(item => item !== hash));
            return;
        }
        onSetCombineSelection([...combineSelection, hash]);
    }

    function openCombine(): void {
        if (projectBusy || !graph || combineSelection.length < 2) return;
        const selected = new Set(combineSelection);
        const newest = graph.commits.find(commit => selected.has(commit.hash));
        const branch = inventory?.branches.find(
            candidate => !candidate.remote && candidate.worktreePath && candidate.commit === newest?.hash
        );
        combineRequest = {
            commits: [...combineSelection],
            target: branch?.worktreePath ?? inventory?.project.mainWorktree ?? '',
        };
    }

    function closeCombine(): void {
        combineRequest = null;
    }

    function branchRemote(branch: GitBranch): string {
        const upstreamRemote = branch.upstream?.split('/')[0];
        if (upstreamRemote) return upstreamRemote;
        const remotes = inventory?.remotes ?? [];
        if (remotes.includes('origin')) return 'origin';
        return remotes[0] ?? 'origin';
    }

    function branchForgeLink(branch: GitBranch) {
        if (branch.remote || branch.upstreamGone || branch.name === mainBranch) return null;
        return forgeCompareLink(
            inventory?.remoteUrls?.[branchRemote(branch)],
            mainBranch,
            branch.name,
            inventory?.remotes ?? []
        );
    }

    function branchDirty(branch: GitBranch): boolean {
        if (!branch.worktreePath) return false;
        return inventory?.worktrees.find(state => state.path === branch.worktreePath)?.dirty ?? false;
    }

    function branchModified(branch: GitBranch): boolean {
        if (!branch.worktreePath) return false;
        return inventory?.worktrees.find(state => state.path === branch.worktreePath)?.modified ?? false;
    }

    function openSync(kind: 'pull' | 'push', branch: GitBranch): void {
        if (projectBusy || !branch.worktreePath) return;
        syncError = null;
        syncRequest = { kind, branch, remote: branchRemote(branch) };
    }

    async function startTagPush(name: string): Promise<void> {
        if (projectBusy || !fetchWorktree || !inventory) return;
        const remotes = inventory.remotes ?? [];
        const remote = remotes.includes('origin') ? 'origin' : (remotes[0] ?? '');
        if (!remote) {
            syncError = 'This repository has no remote';
            return;
        }
        syncError = null;
        try {
            await pushTag(fetchWorktree, name, remote);
        } catch (cause) {
            syncError = cause instanceof Error ? cause.message : 'could not push the tag';
        }
    }

    async function startFetch(): Promise<void> {
        if (projectBusy || runningFetch || !fetchWorktree) return;
        syncError = null;
        try {
            await fetchRemote(fetchWorktree);
        } catch (cause) {
            syncError = cause instanceof Error ? cause.message : 'could not start the fetch';
        }
    }

    function cancelFetch(id: string): void {
        void cancelGitOperation(id).catch(cause => {
            syncError = cause instanceof Error ? cause.message : 'could not cancel the fetch';
        });
    }

    async function copyCommitLink(hash: string): Promise<void> {
        const url = `${window.location.origin}${gitURL(projectID, {
            tab: 'history',
            commit: hash,
            filter: routeFilter,
            detailFilter: routeDetailFilter,
            detailFile: routeDetailFile,
        })}`;
        if (!(await copyText(url))) return;
        copiedLink = hash;
        window.setTimeout(() => {
            if (copiedLink === hash) copiedLink = '';
        }, 1500);
    }

    async function requestDeleteCommit(hash: string): Promise<void> {
        if (!hash || deleteBusy || projectBusy || !fetchWorktree) return;
        const subject = selectedGraphCommit?.subject?.trim() || hash.slice(0, 8);
        const confirmed = await confirm({
            title: 'Delete orphaned commit',
            message: `Delete "${subject}"? This removes the stash entry or jj keep ref that keeps the commit alive. It disappears from the graph and cannot be restored through the timeline. In a Jujutsu repository, jj may no longer be able to recover it.`,
            confirmLabel: 'Delete',
            cancelLabel: 'Cancel',
            danger: true,
        });
        if (!confirmed) return;
        deleteBusy = true;
        deleteError = '';
        deletingHash = hash;
        try {
            const result = await deleteOrphanCommit(fetchWorktree, hash);
            pendingDelete = result.operation.id;
        } catch (cause) {
            deleteBusy = false;
            deleteError =
                cause instanceof Error ? cause.message : 'could not start the deletion';
        }
    }

    $effect(() => {
        const id = pendingDelete;
        if (!id) return;
        const operation = operations.find(item => item.id === id);
        if (!operation || !terminalStates.has(operation.state)) return;
        pendingDelete = '';
        deleteBusy = false;
        if (operation.state === 'succeeded') {
            // Remove the affected rows immediately; the full graph rebuild in
            // the background can take a moment after the cache invalidation.
            const removed = new Set(operation.removed ?? []);
            if (removed.size === 0 && deletingHash) removed.add(deletingHash);
            if (graph && removed.size > 0) {
                graph = {
                    ...graph,
                    commits: graph.commits.filter(commit => !removed.has(commit.hash)),
                };
            }
            deletingHash = '';
                onSelectCommit(null);
            void loadInventory();
            void loadGraph(true);
            return;
        }
        deletingHash = '';
        deleteError = operation.error || operation.output || operation.state;
    });

    function deleteMergeSource(): void {
        if (!mergeCleanup || !inventory) return;
        const source = mergeCleanup.source;
        const target = mergeCleanup.target;
        const sourceState = inventory.worktrees.find(worktree => worktree.branch === source);
        mergeCleanup = null;
        if (sourceState) {
            if (sourceState.path === inventory.project.mainWorktree) return;
            removalTargets.set(sourceState.path, target);
            worktreeDelete = sourceState;
            return;
        }
        branchDelete = source;
    }

    function refreshAfterOperation(operation: GitOperation): void {
        if (
            operation.kind === 'fetch' ||
            operation.kind === 'pull' ||
            operation.kind === 'push' ||
            operation.kind === 'commit' ||
            operation.kind === 'commit-delete' ||
            operation.kind === 'amend' ||
            operation.kind === 'merge' ||
            operation.kind === 'merge-abort' ||
            operation.kind === 'squash' ||
            operation.kind === 'squash-abort' ||
            operation.kind === 'combine' ||
            operation.kind === 'tag' ||
            operation.kind === 'tag-push' ||
            operation.kind === 'tag-delete' ||
            operation.kind === 'worktree-delete' ||
            operation.kind === 'branch-delete' ||
            operation.kind === 'push-all'
        ) {
            void loadInventory();
            void loadGraph(true);
        }
    }

    $effect(() => {
        if (operationWatchProject !== projectID) {
            operationWatchProject = projectID;
            operationsSeeded = false;
            seenTerminalOperations = new Set();
            pendingMergeCleanup = null;
            mergeCleanup = null;
        }
        const terminalNow = projectOperations.filter(operation => isTerminalOperation(operation));
        if (!operationsSeeded) {
            for (const operation of terminalNow) seenTerminalOperations.add(operation.id);
            operationsSeeded = true;
            return;
        }
        for (const operation of terminalNow) {
            if (seenTerminalOperations.has(operation.id)) continue;
            seenTerminalOperations.add(operation.id);
            refreshAfterOperation(operation);
            if (operation.state !== 'succeeded') continue;
            if (operation.kind === 'amend' && operation.commit) {
                onSelectCommit(operation.commit);
            }
            if (operation.kind === 'combine') {
                onSetCombineMode(false);
                onSelectCommit(null);
            }
            if (
                operation.kind === 'tag' ||
                operation.kind === 'tag-push' ||
                operation.kind === 'tag-delete'
            ) {
                detailRevision++;
            }
        }
    });

    $effect(() => {
        const pending = pendingMergeCleanup;
        if (!pending) return;
        const operation = projectOperations.find(item => item.id === pending.operationId);
        if (!operation || !isTerminalOperation(operation)) return;
        pendingMergeCleanup = null;
        if (
            operation.state === 'succeeded' &&
            pending.source &&
            pending.source !== mainBranch
        ) {
            mergeCleanup = { source: pending.source, target: pending.target };
        }
    });
</script>

<svelte:window
    onkeydown={(event) => {
        if (event.key === 'Escape') onClose();
    }}
/>

<div class="drawer-backdrop" role="presentation" onclick={onClose}></div>

<div class="drawer" role="dialog" aria-modal="true" aria-label="Project Git" {@attach modalFocus} tabindex="-1">
    <header class="drawer-head">
        <div class="drawer-title">
            <h2>Git</h2>
            <p class="drawer-sub mono">
                <span class="drawer-sub__name truncate">{inventory?.project.name ?? projectID}</span>
                <span class="drawer-sub__sep" aria-hidden="true">·</span>
                <span class="drawer-sub__path truncate">{inventory?.project.commonDir ?? projectID}</span>
            </p>
        </div>
        {#if tab === 'branches'}
            <div class="header-compare">
                <div class="field">
                    <span class="field-label">Base</span>
                    <Select
                        value={compareBase}
                        options={compareBaseOptions}
                        onchange={(value) => onSelectCompareRefs(value, compareHead)}
                        ariaLabel="Compare base"
                    />
                </div>
                <div class="field">
                    <span class="field-label">Head</span>
                    <Select
                        value={compareHead}
                        options={compareHeadOptions}
                        onchange={(value) => onSelectCompareRefs(compareBase, value)}
                        ariaLabel="Compare head"
                    />
                </div>
                <Button
                    variant="primary"
                    size="sm"
                    disabled={!compareBase || !compareHead}
                    onclick={runCompare}
                >
                    Compare
                </Button>
            </div>
        {:else if tab === 'history'}
            <div class="header-compare">
                {#if !commit}
                    <span class="faint">Open a commit, then Ctrl/Cmd-click another to compare</span>
                {:else}
                    <Chip mono>base {commit.slice(0, 8)}</Chip>
                    {#if headCommit}
                        <Chip mono>head {headCommit.slice(0, 8)}</Chip>
                    {:else}
                        <span class="faint">Ctrl/Cmd-click another commit as head</span>
                    {/if}
                    <Button
                        variant="primary"
                        size="sm"
                        disabled={!headCommit}
                        onclick={compareSelected}
                    >
                        Compare
                    </Button>
                    {#if headCommit}
                        <Button variant="ghost" size="sm" onclick={clearHeadCommit}>Cancel</Button>
                    {/if}
                {/if}
            </div>
        {/if}
        <div class="drawer-actions">
            <nav class="tabs" aria-label="Git views">
                <Button
                    variant="ghost"
                    size="sm"
                    class={tab === 'changes' ? 'active' : ''}
                    disabled={!changesWorktree}
                    onclick={() => onTab('changes')}
                >
                    Changes
                </Button>
                <Button
                    variant="ghost"
                    size="sm"
                    class={tab === 'history' ? 'active' : ''}
                    onclick={() => onTab('history')}
                >
                    History
                </Button>
                <Button
                    variant="ghost"
                    size="sm"
                    class={tab === 'branches' ? 'active' : ''}
                    onclick={() => onTab('branches')}
                >
                    Branches
                </Button>
            </nav>
            <IconButton icon="close" label="Close Git" onclick={onClose} />
        </div>
    </header>

    {#if error}
        <div class="drawer-notice">
            <Alert tone="danger">{error}</Alert>
        </div>
    {/if}
    {#if syncError}
        <div class="drawer-notice">
            <Alert tone="danger">{syncError}</Alert>
        </div>
    {/if}
    {#if runningOperation}
        <div class="drawer-running" role="status" aria-live="polite">
            <span class="drawer-running__dot" aria-hidden="true"></span>
            <span class="drawer-running__label">
                <strong>{operationKindLabel(runningOperation.kind)}</strong>
                {runningOperation.state}
            </span>
            {#if runningOperation.message}
                <span class="drawer-running__message mono faint truncate">
                    {runningOperation.message}
                </span>
            {/if}
            <span class="drawer-running__elapsed mono faint">
                {runningOperation.startedAt ? operationDuration(runningOperation, now) : ''}
            </span>
            {#if runningOperation.kind === 'fetch'}
                <Button
                    variant="ghost"
                    size="sm"
                    onclick={() => cancelFetch(runningOperation.id)}
                >
                    Cancel
                </Button>
            {/if}
        </div>
    {/if}
    {#if mergeCleanup && mergeCleanup.source !== mainBranch}
        <div class="drawer-cleanup">
            <Alert tone="success" title="Merge finished">
                <div class="drawer-cleanup__body">
                    <span>
                        Merged <span class="mono">{mergeCleanup.source}</span> into
                        <span class="mono">{baseName(mergeCleanup.target)}</span>.
                    </span>
                    <div class="drawer-cleanup__actions">
                        <Button
                            variant="primary"
                            size="sm"
                            disabled={projectBusy}
                            onclick={deleteMergeSource}
                        >
                            Delete source branch
                        </Button>
                        <Button variant="ghost" size="sm" onclick={() => (mergeCleanup = null)}>
                            Keep
                        </Button>
                    </div>
                </div>
            </Alert>
        </div>
    {/if}

    {#if tab === 'changes'}
        {#if changesWorktree}
            <div class="changes-bar">
                <div class="field">
                    <span class="field-label">Worktree</span>
                    {#if inventory}
                        <Select
                            value={changesWorktree}
                            options={worktreeOptions}
                            onchange={onOpenWorktreeChanges}
                            ariaLabel="Worktree"
                        />
                    {:else}
                        <span class="mono truncate">{changesWorktree}</span>
                    {/if}
                </div>
                <div class="changes-meta">
                    <span class="mono faint truncate" {@attach tooltipAttachment(() => (changesWorktree))}>{changesWorktree}</span>
                    {#each worktreeFlags(changesWorktree) as flag (flag)}
                        <span class={`ref flag ${flag === 'dirty' ? 'ref--tag' : 'ref--remote'}`}>{flag}</span>
                    {/each}
                </div>
            </div>
            {#key changesWorktree}
                <ChangesTab
                    worktree={changesWorktree}
                    operations={projectOperations}
                    branch={changesBranch}
                    branchInfo={changesBranchInfo}
                    remote={changesRemote}
                    {mainBranch}
                    fromMain={changesMainAhead}
                    forgeLink={changesForgeLink}
                    pullBlocked={changesModified}
                    onSync={(kind) => {
                        if (changesBranchInfo) openSync(kind, changesBranchInfo);
                    }}
                    onFromMain={changesCanIntegrate
                        ? () => openIntegrate(changesWorktree)
                        : undefined}
                    onRefresh={loadInventory}
                    onFetch={inventory && inventory.remotes.length > 0
                        ? () => void startFetch()
                        : undefined}
                    fetching={Boolean(runningFetch)}
                    fileFilter={routeFilter}
                    onFileFilter={onSelectFilter}
                    selectedPath={routeFile ?? ''}
                    selectedStaged={routeStaged}
                    onSelectFile={onSelectFile}
                    onSquash={changesBranch && changesBranch !== 'detached' && changesBranch !== mainBranch
                        ? () => openSquash(changesBranch)
                        : undefined}
                    onCommitted={() => {
                        onSelectCommit(null);
                        void loadInventory();
                        void loadGraph(true);
                    }}
                />
            {/key}
        {:else}
            <p class="muted drawer-notice">The project has no checkout to show changes for.</p>
        {/if}
    {:else if tab === 'history'}
        <div
            class={["history-body", (compactGraph) && "history-body--selected"]}
            style={`--compact-graph-width:${compactGraphWidth}px`}
        >
            <div class={["graph-pane", (compactGraph) && "graph-pane--compact"]}>
                <div class="pane-head">
                    <span class="faint">
                        {graph?.commits.length ?? 0}{#if !compactGraph}{' '}commits · all refs{/if}
                    </span>
                    {#if !compactGraph && graph?.compressed}
                        <span
                            class="chip-wrap"
                            {@attach tooltipAttachment(() => ('More branches are active than the rail can show; the extra lanes share the rightmost lane.'))}
                        >
                            <Chip tone="warning">lanes compressed</Chip>
                        </span>
                    {/if}
                    <div class="graph-tools">
                        <Tooltip text="Reload branches, refs and the commit graph">
                            <Button
                                variant="ghost"
                                size="sm"
                                loading={loading || refreshingHistory}
                                ariaLabel="Refresh the commit graph"
                                onclick={() => void refreshHistory()}
                            >
                                <Icon name="refresh" size={12} />
                                {#if !compactGraph}Refresh{/if}
                            </Button>
                        </Tooltip>
                        {#if !compactGraph && inventory?.remotes?.length}
                            <Tooltip text="Fetch every remote and reload the graph">
                                <Button
                                    variant="ghost"
                                    size="sm"
                                    loading={Boolean(runningFetch)}
                                    disabled={projectBusy || !fetchWorktree}
                                    onclick={() => void startFetch()}
                                >
                                    <Icon name="refresh" size={12} />
                                    Fetch
                                </Button>
                            </Tooltip>
                        {/if}
                        {#if !compactGraph && graph && graph.commits.length >= 2}
                            {#if combineMode}
                                <span class="faint">{combineSelection.length} selected</span>
                                <Tooltip
                                    text={combineSelection.length < 2
                                        ? 'Select at least two commits'
                                        : 'Combine the selected commits'}
                                >
                                    <Button
                                        variant="primary"
                                        size="sm"
                                        disabled={projectBusy || combineSelection.length < 2}
                                        onclick={openCombine}
                                    >
                                        Combine…
                                    </Button>
                                </Tooltip>
                                <Button
                                    variant="ghost"
                                    size="sm"
                                    disabled={projectBusy}
                                    onclick={toggleCombineMode}
                                >
                                    Cancel
                                </Button>
                            {:else}
                                <Button
                                    variant="ghost"
                                    size="sm"
                                    disabled={projectBusy}
                                    onclick={toggleCombineMode}
                                >
                                    Combine commits
                                </Button>
                            {/if}
                        {/if}
                    </div>
                </div>
                <p class="lane-hint muted">
                    {compactGraph ? 'Graph' : 'Lane positions are recomputed for the loaded window.'}
                </p>
                {#if combineMode}
                    <p class="lane-hint muted">
                        Select a contiguous run of commits ending at the tip of a checked-out branch.
                    </p>
                {/if}
                {#if loading && !graph}
                    <p class="muted pane-note">Loading commits…</p>
                {:else if graph}
                    {#if graph.commits.length === 0}
                        <p class="muted pane-note">No commits yet.</p>
                    {:else}
                        <HistoryGraph
                            commits={graph.commits}
                            tags={graph.tags ?? []}
                            localBranches={(inventory?.branches ?? [])
                                .filter(branch => !branch.remote)
                                .map(branch => branch.name)}
                            selectedHash={commit}
                            compact={compactGraph}
                            {now}
                            onSelect={selectCommit}
                            onBranchSelect={onSelectBranch}
                            selecting={combineMode}
                            selectedHashes={combineSelection}
                            onToggle={toggleCombine}
                            headHash={headCommit}
                            onHeadToggle={toggleCompareCommit}
                        />
                        {#if graph.hasMore}
                            <div class="load-more">
                                <Button
                                    variant="ghost"
                                    size="sm"
                                    fullWidth
                                    loading={loadingMore}
                                    onclick={() => void loadGraph(false)}
                                >
                                    {compactGraph ? 'Older' : 'Load older commits'}
                                </Button>
                            </div>
                        {/if}
                    {/if}
                {:else}
                    <p class="muted pane-note">Select a project to see its graph.</p>
                {/if}
            </div>

            <div class="detail-pane">
                {#if !commit}
                    <p class="muted detail-placeholder">Select a commit to see its files and patch.</p>
                {:else if detailLoading && !detail}
                    <p class="muted detail-placeholder">Loading commit…</p>
                {:else if detailError}
                    <div class="detail-placeholder">
                        <Alert tone="danger">{detailError}</Alert>
                    </div>
                {:else if detail}
                    {const signature = $derived(signatureInfo(detail.signature, detail.signer, detail.signatureKey))}
                    {const detailHash = $derived(detail.hash)}
                    <div class={["commit-view", (!commitSidebarOpen) && "commit-view--collapsed"]}>
                        {#if commitSidebarOpen}
                            <aside class="commit-side">
                                <header class="detail-head">
                                    <div class="detail-head__row">
                                        <span class="kind">commit</span>
                                        <span class="mono faint" {@attach tooltipAttachment(() => (detail?.hash ?? ''))}>{detail.hash.slice(0, 12)}</span>
                                        <Tooltip
                                            text={copiedLink === detail.hash
                                                ? 'Link copied'
                                                : 'Copy link to this commit'}
                                        >
                                            <IconButton
                                                icon={copiedLink === detail.hash ? 'check' : 'copy'}
                                                label="Copy link to this commit"
                                                size="sm"
                                                onclick={() => void copyCommitLink(detail?.hash ?? '')}
                                            />
                                        </Tooltip>
                                        <span class="faint" {@attach tooltipAttachment(() => (detail ? absoluteTime(detail.time) : ''))}>
                                            {relativeTime(detail.time, now)}
                                        </span>
                                        {#if signature}
                                            <span
                                                class="sig-chip"
                                                role="img"
                                                aria-label={signature.title}
                                                {@attach tooltipAttachment(() => (signature.title))}
                                            >
                                                <Chip
                                                    tone={signature.tone === 'ok'
                                                        ? 'success'
                                                        : signature.tone === 'warn'
                                                          ? 'warning'
                                                          : 'danger'}
                                                >
                                                    <Icon name="signature" size={12} />
                                                    {signature.label}
                                                </Chip>
                                            </span>
                                        {/if}
                                        <span class="detail-deselect">
                                            <Tooltip text="Deselect the commit">
                                                <IconButton
                                                    icon="close"
                                                    label="Deselect the commit"
                                                    size="sm"
                                                    onclick={clearCommit}
                                                />
                                            </Tooltip>
                                        </span>
                                    </div>
                                    <h3>{detail.subject}</h3>
                                    {#if detail.author || detail.parent}
                                        <p class="muted mono detail-parent">
                                            {detail.author ?? ''}{#if detail.parent}<span> · parent {detail.parent.slice(0, 12)}</span>{/if}
                                        </p>
                                    {/if}
                                    {#if detail.body}
                                        <pre class="commit-body tr-selectable">{detail.body}</pre>
                                    {/if}
                                    <div class="compare-actions">
                                        <Tooltip
                                            text="Diff from this commit to the current branch, starting at their merge base"
                                        >
                                            <Button
                                                variant="ghost"
                                                size="sm"
                                                onclick={() => compareFrom(detailHash, 'base')}
                                            >
                                                Compare current branch from here
                                            </Button>
                                        </Tooltip>
                                        <Tooltip text={`Diff from ${mainBranch} to this commit`}>
                                            <Button
                                                variant="ghost"
                                                size="sm"
                                                onclick={() => compareFrom(detailHash, 'head')}
                                            >
                                                Compare {mainBranch} → this commit
                                            </Button>
                                        </Tooltip>
                                        {#if canRewriteLast}
                                            <Tooltip text="Edit the message of the branch tip or add a signature">
                                                <Button
                                                    variant="ghost"
                                                    size="sm"
                                                    disabled={projectBusy}
                                                    onclick={() => (rewriteHead = detailHash)}
                                                >
                                                    <Icon name="edit" size={12} />
                                                    Rewrite last commit…
                                                </Button>
                                            </Tooltip>
                                        {/if}
                                        <Tooltip text="Create a tag at this commit">
                                            <Button
                                                variant="ghost"
                                                size="sm"
                                                disabled={projectBusy}
                                                onclick={() => (tagCommit = detailHash)}
                                            >
                                                <Icon name="tag" size={12} />
                                                Tag…
                                            </Button>
                                        </Tooltip>
                                        {#if selectedGraphCommit?.deletable}
                                            <Tooltip text="Remove the stash entry or jj keep ref that holds this commit">
                                                <Button
                                                    variant="danger"
                                                    size="sm"
                                                    loading={deleteBusy}
                                                    disabled={!canDeleteCommit || projectBusy}
                                                    onclick={() => void requestDeleteCommit(detailHash)}
                                                >
                                                    Delete orphaned commit
                                                </Button>
                                            </Tooltip>
                                        {/if}
                                    </div>
                                    {#if deleteError}
                                        <div class="detail-delete-error">
                                            <Alert tone="danger">{deleteError}</Alert>
                                        </div>
                                    {/if}
                                </header>

                                {#if detail.tags?.length}
                                    <div class="detail-tags">
                                        {#each detail.tags as tag (tag)}
                                            <span class="tag-chip">
                                                <Icon name="tag" size={11} />
                                                <span class="truncate tag-chip__name" {@attach tooltipAttachment(() => (tag))}>{tag}</span>
                                                <button
                                                    type="button"
                                                    class="tag-chip__delete"
                                                    aria-label={`Delete tag ${tag}`}
                                                    disabled={projectBusy}
                                                    {@attach tooltipAttachment(() => (`Delete tag ${tag}`))}
                                                    onclick={() => (tagDelete = tag)}
                                                >
                                                    <Icon name="close" size={10} />
                                                </button>
                                            </span>
                                        {/each}
                                    </div>
                                {/if}

                                {#if detail.files.length > 0}
                                    <PathFilter
                                        value={routeDetailFilter}
                                        onchange={onSelectDetailFilter}
                                        shown={detailFiles.length}
                                        total={detail.files.length}
                                        placeholder="Filter files…"
                                        ariaLabel="Filter commit files"
                                    />
                                    {#if detailFiles.length > 0}
                                        <div class="detail-files">
                                            {#each detailFiles as file (file.path)}
                                                <button
                                                    type="button"
                                                    class={["detail-file", (selectedFiles.includes(file.path)) && "active"]}
                                                    onclick={() => selectDetailFile(file.path)}
                                                >
                                                    <span class={`file-status file-status--${file.status}`}>{file.status}</span>
                                                    <HighlightPath
                                                        text={file.oldPath ? `${file.oldPath} → ${file.path}` : file.path}
                                                        query={routeDetailFilter}
                                                    />
                                                </button>
                                            {/each}
                                        </div>
                                    {:else}
                                        <p class="muted detail-filter-empty">
                                            No files match “{routeDetailFilter.trim()}”.
                                        </p>
                                    {/if}
                                {:else}
                                    <p class="muted">No file changes.</p>
                                {/if}
                            </aside>
                        {/if}

                        <div class="commit-diff">
                            <div class="diff-bar">
                                <Tooltip text={commitSidebarOpen ? 'Hide the commit sidebar' : 'Show the commit sidebar'}>
                                    <IconButton
                                        icon={commitSidebarOpen ? 'chevron-left' : 'chevron-right'}
                                        label={commitSidebarOpen ? 'Hide commit details' : 'Show commit details'}
                                        size="sm"
                                        onclick={() => (commitSidebarOpen = !commitSidebarOpen)}
                                    />
                                </Tooltip>
                                {#if !commitSidebarOpen}
                                    <span class="mono faint">{detail.hash.slice(0, 8)}</span>
                                    <span class="truncate">{detail.subject}</span>
                                {:else if selectedFiles.length > 0}
                                    <span class="faint">Diff</span>
                                    <span class="mono truncate">{selectedFiles[0]}</span>
                                    <Button variant="ghost" size="sm" onclick={() => onSelectDetailFile(null)}>
                                        All files
                                    </Button>
                                {:else}
                                    <span class="faint">{detail.files.length} {detail.files.length === 1 ? 'file' : 'files'}</span>
                                {/if}
                                {#if diffTruncated(detail.diff, detail.truncated)}
                                    <span
                                        class="diff-truncated"
                                        {@attach tooltipAttachment(() => ('The patch is cut off at the diff limit'))}
                                    >
                                        <Chip tone="warning" mono>
                                            <Icon name="warning" size={11} />
                                            Diff truncated
                                        </Chip>
                                    </span>
                                {/if}
                                {#if detail.diffTool}
                                    <span class="diff-tool mono faint">{detail.diffTool}</span>
                                {/if}
                            </div>
                            <div class="diff-selectable tr-selectable">
                                <DiffView
                                    diff={detail.diff}
                                    diffTool={detail.diffTool}
                                    loading={detailLoading}
                                    emptyText={selectedFiles.length > 0 ? 'No textual diff for this file.' : 'No textual diff.'}
                                    resetKey={`${commit ?? ''}:${routeDetailFile ?? ''}`}
                                />
                            </div>
                        </div>
                    </div>
                {:else}
                    <p class="muted detail-placeholder">Select a commit to see its files and patch.</p>
                {/if}
            </div>
        </div>
    {:else}
        <div class="branches-body">
            <GitOperations operations={projectOperations} {now} onCancel={cancelFetch} />

            <section class="section">
                <div class="pane-head">
                    <div class="pane-head__info">
                        <span class="faint">{inventory?.branches.length ?? 0} branches</span>
                        {#if goneUpstreams.length > 0}
                            <span
                                class="chip-wrap"
                                {@attach tooltipAttachment(() => (`${goneUpstreams.length} local ${goneUpstreams.length === 1 ? 'branch tracks' : 'branches track'} a remote branch that no longer exists`))}
                            >
                                <Chip tone="warning">
                                    {goneUpstreams.length} upstream{goneUpstreams.length === 1 ? '' : 's'} gone
                                </Chip>
                            </span>
                        {/if}
                        {#if removedRemoteRefs.length > 0}
                            <span
                                class="chip-wrap"
                                {@attach tooltipAttachment(() => (`Remote branches removed by the last fetch:\n${removedRemoteRefs.join('\n')}`))}
                            >
                                <Chip tone="warning">
                                    {removedRemoteRefs.length} remote {removedRemoteRefs.length === 1 ? 'branch' : 'branches'} removed
                                </Chip>
                            </span>
                        {/if}
                    </div>
                    <div class="graph-tools">
                        <Tooltip text="Reload branches, worktrees and tags">
                            <Button
                                variant="ghost"
                                size="sm"
                                loading={refreshingBranches}
                                disabled={!inventory}
                                onclick={() => void refreshBranches()}
                            >
                                <Icon name="refresh" size={12} />
                                Refresh
                            </Button>
                        </Tooltip>
                        {#if lastFetch}
                            <span class="faint" {@attach tooltipAttachment(() => (absoluteTime(lastFetch.finishedAt)))}>
                                fetched {relativeTime(lastFetch.finishedAt, now)}
                            </span>
                        {/if}
                        {#if inventory?.remotes?.length}
                            <span class="faint">remotes: {inventory.remotes.join(', ')}</span>
                        {/if}
                        <Tooltip
                            text={(inventory?.remotes?.length ?? 0) === 0
                                ? 'This repository has no remote'
                                : 'Push every selected clean worktree; never forced'}
                        >
                            <Button
                                variant="ghost"
                                size="sm"
                                disabled={
                                    projectBusy ||
                                    !fetchWorktree ||
                                    (inventory?.remotes?.length ?? 0) === 0
                                }
                                onclick={() => (pushAllOpen = true)}
                            >
                                Push all clean
                            </Button>
                        </Tooltip>
                        <Tooltip
                            text={(inventory?.remotes?.length ?? 0) === 0
                                ? 'This repository has no remote'
                                : 'Fetch every remote and prune stale refs'}
                        >
                            <Button
                                variant="ghost"
                                size="sm"
                                loading={Boolean(runningFetch)}
                                disabled={
                                    projectBusy ||
                                    !fetchWorktree ||
                                    (inventory?.remotes?.length ?? 0) === 0
                                }
                                onclick={() => void startFetch()}
                            >
                                <Icon name="refresh" size={12} />
                                Fetch all
                            </Button>
                        </Tooltip>
                    </div>
                </div>
                {#if !inventory}
                    <p class="muted pane-note">Loading branches…</p>
                {:else}
                    <div class="branch-list" bind:this={branchList}>
                        {#each inventory.branches as branch (branch.ref)}
                            {const prLink = $derived(branchForgeLink(branch))}
                            <div
                                class={["branch-row", (branch.current) && "active", (focusBranch === branch.name) && "focused"]}
                                data-branch-focus={focusBranch === branch.name ? 'true' : undefined}
                            >
                                <div class="branch-row__main">
                                    <span class={`ref ${branch.remote ? 'ref--remote' : 'ref--local'}`}>{branch.name}</span>
                                    {#if branch.main}<span class="ref ref--head">main</span>{/if}
                                    {#if branch.upstream}
                                        <span
                                            class={["mono faint branch-upstream", (branch.upstreamGone) && "branch-upstream--gone"]}
                                        >
                                            {branch.upstream}
                                        </span>
                                    {/if}
                                    {#if branch.upstreamGone}
                                        <span
                                            class="chip-wrap branch-gone"
                                            {@attach tooltipAttachment(() => (`The upstream ${branch.upstream} no longer exists. Push to recreate it, or delete this local branch.`))}
                                        >
                                            <Chip tone="warning">upstream gone</Chip>
                                        </span>
                                    {/if}
                                    {#if branch.ahead || branch.behind}
                                        <span class="branch-sync">
                                            {#if branch.ahead}<Chip tone="warning" mono>↑{branch.ahead}</Chip>{/if}
                                            {#if branch.behind}<Chip tone="info" mono>↓{branch.behind}</Chip>{/if}
                                        </span>
                                    {/if}
                                    <span class="branch-subject truncate faint">{branch.subject}</span>
                                </div>
                                <div class="branch-row__actions">
                                    <span class="action-slot action-slot--changes">
                                        {#if branch.worktreePath}
                                            <Button
                                                variant="ghost"
                                                size="sm"
                                                onclick={() => openChanges(branch.worktreePath)}
                                            >
                                                changes
                                            </Button>
                                        {/if}
                                    </span>
                                    <span class="action-slot action-slot--pull">
                                        {#if !branch.remote && branch.worktreePath}
                                            <Tooltip
                                                text={!branch.upstream
                                                    ? 'This branch has no upstream yet; publish it first'
                                                    : branch.upstreamGone
                                                      ? `The upstream ${branch.upstream} no longer exists; push to recreate it first`
                                                      : branchModified(branch)
                                                        ? 'Commit or stash the staged or unstaged changes before pulling'
                                                        : `Fast-forward ${branch.name} from ${branch.upstream}`}
                                            >
                                                <Button
                                                    variant="ghost"
                                                    size="sm"
                                                    disabled={
                                                        projectBusy ||
                                                        !branch.upstream ||
                                                        branch.upstreamGone ||
                                                        branchModified(branch)
                                                    }
                                                    onclick={() => openSync('pull', branch)}
                                                >
                                                    pull
                                                </Button>
                                            </Tooltip>
                                        {/if}
                                    </span>
                                    <span class="action-slot action-slot--push">
                                        {#if !branch.remote && branch.worktreePath}
                                            <Tooltip
                                                text={branch.upstream
                                                    ? branch.upstreamGone
                                                        ? `The upstream ${branch.upstream} was deleted; pushing recreates it on ${branchRemote(branch)}`
                                                        : `Push ${branch.name} to ${branchRemote(branch)}`
                                                    : `Publish ${branch.name} to ${branchRemote(branch)}`}
                                            >
                                                <Button
                                                    variant="ghost"
                                                    size="sm"
                                                    disabled={projectBusy}
                                                    onclick={() => openSync('push', branch)}
                                                >
                                                    {branch.upstream ? 'push' : 'publish'}
                                                </Button>
                                            </Tooltip>
                                        {/if}
                                    </span>
                                    <span class="action-slot action-slot--compare">
                                        <Button
                                            variant="ghost"
                                            size="sm"
                                            onclick={() => onSelectCompareRefs(mainBranch, branch.name)}
                                        >
                                            compare
                                        </Button>
                                    </span>
                                    <span class="action-slot action-slot--base">
                                        <Button
                                            variant="ghost"
                                            size="sm"
                                            onclick={() => onSelectCompareRefs(branch.name, compareHead || branch.name)}
                                        >
                                            as base
                                        </Button>
                                    </span>
                                    <span class="action-slot action-slot--merge">
                                        {#if !branch.remote && !branch.main}
                                            <Button
                                                variant="ghost"
                                                size="sm"
                                                disabled={projectBusy}
                                                onclick={() => openSquash(branch.name)}
                                            >
                                                merge
                                            </Button>
                                        {/if}
                                    </span>
                                    <span class="action-slot action-slot--pr">
                                        {#if prLink}
                                            <a
                                                class="tr-icon-btn tr-icon-btn--sm pr-link"
                                                href={prLink.url}
                                                target="_blank"
                                                rel="noreferrer"
                                                aria-label={`Open ${prLink.provider} ${prLink.shortLabel}`}
                                                {@attach tooltipAttachment(() => (`Open ${prLink.provider} ${prLink.shortLabel}`))}
                                            >
                                                <Icon name="pull-request" size={13} />
                                            </a>
                                        {/if}
                                    </span>
                                    <span class="action-slot action-slot--delete">
                                        {#if !branch.remote && !branch.main}
                                            {#if branch.worktreePath}
                                                <Tooltip text="Delete this worktree together with its local branch">
                                                    <IconButton
                                                        icon="trash"
                                                        label={`Delete worktree and branch ${branch.name}`}
                                                        variant="danger"
                                                        size="sm"
                                                        disabled={projectBusy}
                                                        onclick={() => {
                                                            worktreeDelete =
                                                                inventory?.worktrees.find(
                                                                    item => item.path === branch.worktreePath
                                                                ) ?? null;
                                                        }}
                                                    />
                                                </Tooltip>
                                            {:else}
                                                <Tooltip text="Delete this local branch">
                                                    <IconButton
                                                        icon="trash"
                                                        label={`Delete local branch ${branch.name}`}
                                                        variant="danger"
                                                        size="sm"
                                                        disabled={projectBusy}
                                                        onclick={() => (branchDelete = branch.name)}
                                                    />
                                                </Tooltip>
                                            {/if}
                                        {/if}
                                    </span>
                                </div>
                            </div>
                        {/each}
                    </div>
                {/if}
            </section>

            <section class="section">
                <div class="pane-head">
                    <span class="faint">{inventory?.tags?.length ?? 0} tags</span>
                </div>
                {#if (inventory?.tags?.length ?? 0) === 0}
                    <p class="muted pane-note">No tags yet.</p>
                {:else}
                    <div class="tag-cloud">
                        {#each inventory?.tags ?? [] as tag (tag)}
                            <span class="tag-pill" {@attach tooltipAttachment(() => (`Tag ${tag}`))}>
                                <Icon name="tag" size={10} />
                                <span class="mono tag-pill__name">{tag}</span>
                                <button
                                    type="button"
                                    class="tag-push"
                                    disabled={projectBusy || !inventory?.remotes?.length}
                                    aria-label={`Push tag ${tag}`}
                                    {@attach tooltipAttachment(() => ((inventory?.remotes?.length ?? 0) === 0
                                        ? 'This repository has no remote'
                                        : `Push ${tag} to the remote`))}
                                    onclick={() => void startTagPush(tag)}
                                >
                                    <Icon name="push" size={11} />
                                </button>
                            </span>
                        {/each}
                    </div>
                {/if}
            </section>

            <section class="section">
                <div class="pane-head">
                    <span class="faint">{inventory?.worktrees.length ?? 0} worktrees</span>
                </div>
                <div class="worktree-list">
                    {#each inventory?.worktrees ?? [] as worktree (worktree.path)}
                        {const worktreeBranch = $derived(inventory?.branches.find(
                            branch => !branch.remote && branch.name === worktree.branch
                        ))}
                        {const worktreeMainAhead = $derived(worktreeBranch?.mainAhead ?? 0)}
                        <div class="worktree-row">
                            <div class="worktree-row__main">
                                <span class="mono truncate" {@attach tooltipAttachment(() => (worktree.path))}>{baseName(worktree.path)}</span>
                                <span class="mono faint truncate">{worktree.branch}</span>
                                {#each worktreeFlags(worktree.path) as flag (flag)}
                                    <span class={`ref flag ${flag === 'dirty' ? 'ref--tag' : 'ref--remote'}`}>{flag}</span>
                                {/each}
                            </div>
                            <div class="worktree-row__actions">
                                <span class="action-slot action-slot--changes">
                                    <Button
                                        variant="ghost"
                                        size="sm"
                                        onclick={() => openChanges(worktree.path)}
                                    >
                                        changes
                                    </Button>
                                </span>
                                <span class="action-slot action-slot--integrate">
                                    {#if hasMainBranch &&
                                        mainBranch &&
                                        worktree.branch &&
                                        worktree.branch !== 'detached' &&
                                        worktree.branch !== mainBranch}
                                        <Tooltip
                                            text={worktreeMainAhead === 0
                                                ? `${mainBranch} has no new commits`
                                                : `Merge ${mainBranch} into this worktree`}
                                        >
                                            <Button
                                                variant="ghost"
                                                size="sm"
                                                disabled={projectBusy || worktreeMainAhead === 0}
                                                ariaLabel={`Merge ${mainBranch} into ${worktree.branch}`}
                                                onclick={() => openIntegrate(worktree.path)}
                                            >
                                                from {mainBranch}
                                            </Button>
                                        </Tooltip>
                                    {/if}
                                </span>
                                <span class="action-slot action-slot--merge">
                                    {#if worktree.branch && worktree.branch !== 'detached' && worktree.path !== inventory?.project.mainWorktree}
                                        <Button
                                            variant="ghost"
                                            size="sm"
                                            disabled={projectBusy}
                                            onclick={() => openSquash(worktree.branch)}
                                        >
                                            merge
                                        </Button>
                                    {/if}
                                </span>
                            </div>
                        </div>
                    {/each}
                </div>
            </section>
        </div>
    {/if}
</div>

{#if squashSource && inventory}
    <SquashDialog
        {projectID}
        source={squashSource}
        {mainBranch}
        worktrees={inventory.worktrees}
        mainWorktree={inventory.project.mainWorktree}
        allowUnrelatedHistories={allowUnrelatedHistories}
        onStarted={(operationId, context) => {
            pendingMergeCleanup = { operationId, ...context };
        }}
        onClose={() => (squashSource = null)}
    />
{/if}

{#if integrateTarget && inventory}
    <SquashDialog
        {projectID}
        source={mainBranch}
        {mainBranch}
        initialTarget={integrateTarget}
        initialMode="merge"
        worktrees={inventory.worktrees}
        mainWorktree={inventory.project.mainWorktree}
        allowUnrelatedHistories={allowUnrelatedHistories}
        onStarted={(operationId, context) => {
            pendingMergeCleanup = { operationId, ...context };
        }}
        onClose={() => (integrateTarget = null)}
    />
{/if}

{#if combineRequest && inventory}
    <CombineDialog
        commits={combineRequest.commits}
        initialTarget={combineRequest.target}
        worktrees={inventory.worktrees}
        mainWorktree={inventory.project.mainWorktree}
        operations={projectOperations}
        onClose={closeCombine}
        onFinished={() => {
            onSetCombineMode(false);
            onSelectCommit(null);
            void loadInventory();
            void loadGraph(true);
        }}
    />
{/if}

{#if rewriteHead && rewriteWorktree}
    <AmendDialog
        worktree={rewriteWorktree}
        operations={projectOperations}
        expectedHead={rewriteHead}
        onClose={() => (rewriteHead = null)}
        onFinished={(hash) => {
                deleteError = '';
            detail = null;
            detailLoadedHash = '';
            detailRevision++;
            if (hash) onSelectCommit(hash);
            void loadInventory();
            void loadGraph(true);
        }}
    />
{/if}

{#if tagCommit && inventory}
    <TagDialog
        worktree={fetchWorktree}
        commit={tagCommit}
        remotes={inventory.remotes}
        operations={projectOperations}
        onClose={() => (tagCommit = null)}
        onFinished={() => {
            void loadInventory();
            void loadGraph(true);
            detailRevision++;
        }}
    />
{/if}

{#if tagDelete && inventory}
    <TagDeleteDialog
        worktree={fetchWorktree}
        name={tagDelete}
        remotes={inventory.remotes}
        operations={projectOperations}
        onClose={() => (tagDelete = null)}
        onFinished={() => {
            tagDelete = null;
            void loadInventory();
            void loadGraph(true);
            detailRevision++;
        }}
    />
{/if}

{#if pushAllOpen}
    <PushAllDialog
        projectID={projectID}
        operations={projectOperations}
        onClose={() => (pushAllOpen = false)}
        onFinished={() => {
            void loadInventory();
            void loadGraph(true);
        }}
    />
{/if}

{#if worktreeDelete}
    <WorktreeDeleteDialog
        worktree={worktreeDelete}
        operations={projectOperations}
        onClose={() => (worktreeDelete = null)}
        onFinished={() => {
            const path = worktreeDelete?.path ?? '';
            worktreeDelete = null;
            onWorktreeRemoved(path);
            void loadInventory();
            void loadGraph(true);
        }}
    />
{/if}

{#if branchDelete}
    <BranchDeleteDialog
        projectID={projectID}
        branch={branchDelete}
        operations={projectOperations}
        onClose={() => (branchDelete = null)}
        onFinished={() => {
            branchDelete = null;
            void loadInventory();
            void loadGraph(true);
        }}
    />
{/if}

{#if syncRequest && inventory}
    <SyncDialog
        kind={syncRequest.kind}
        branch={syncRequest.branch}
        worktree={syncRequest.branch.worktreePath ?? ''}
        dirty={branchDirty(syncRequest.branch)}
        pullBlocked={branchModified(syncRequest.branch)}
        remote={syncRequest.remote}
        operations={projectOperations}
        onClose={() => (syncRequest = null)}
        onFinished={() => {
            void loadInventory();
            void loadGraph(true);
        }}
    />
{/if}

<style>
    .drawer-backdrop {
        position: fixed;
        inset: var(--tr-window-chrome-height, 0px) 0 0 0;
        z-index: 40;
        background: rgb(0 0 0 / 52%);
        backdrop-filter: blur(3px);
    }

    /* The backdrop covers the content below the titlebar so the Wails window
     * remains draggable while the drawer is open. */
    .drawer {
        position: fixed;
        inset: calc(var(--tr-window-chrome-height, 0px) + 10px) 10px 10px;
        z-index: 41;
        display: flex;
        flex-direction: column;
        width: auto;
        max-width: none;
        margin: 0 auto;
        overflow: hidden;
        background: var(--tr-bg-elevated);
        border: 1px solid var(--tr-line);
        border-radius: var(--tr-radius);
        box-shadow: var(--tr-shadow-2);
    }

    .drawer-head {
        display: grid;
        flex: none;
        grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr);
        align-items: center;
        gap: 12px;
        padding: 15px 20px;
        border-bottom: 1px solid var(--tr-line);
    }

    .drawer-title {
        grid-column: 1;
    }

    .drawer-actions {
        display: flex;
        grid-column: 3;
        gap: 12px;
        align-items: center;
        justify-self: end;
        min-width: 0;
    }

    .header-compare {
        display: flex;
        grid-column: 2;
        flex-wrap: nowrap;
        gap: 10px;
        align-items: center;
        justify-content: center;
    }

    .header-compare .field {
        display: grid;
        flex: 0 1 300px;
        grid-template-columns: 2.5rem minmax(0, 1fr);
        column-gap: 6px;
        align-items: center;
        width: 300px;
    }

    .header-compare .field-label {
        white-space: nowrap;
    }

    .header-compare .field :global(.tr-select-adapter) {
        min-width: 0;
    }

    .drawer-title {
        min-width: 0;
        flex: 1;
    }

    .drawer-title h2 {
        margin: 0;
        font-size: 16px;
        font-weight: 650;
        letter-spacing: -0.015em;
    }

    .drawer-sub {
        display: flex;
        align-items: center;
        gap: 6px;
        min-width: 0;
        margin: 2px 0 0;
        color: var(--tr-faint);
        font-size: 10.5px;
    }

    .drawer-sub__name {
        flex: 0 1 auto;
        min-width: 0;
    }

    .drawer-sub__sep {
        flex: none;
        color: var(--tr-line-strong);
    }

    .drawer-sub__path {
        flex: 1 1 auto;
        min-width: 0;
    }

    .drawer-running {
        display: flex;
        flex: none;
        align-items: center;
        gap: 10px;
        margin: 10px 16px 0;
        padding: 8px 12px;
        border: 1px solid color-mix(in srgb, var(--tr-accent) 45%, var(--tr-line));
        border-radius: var(--tr-radius-sm);
        background: var(--tr-bg-elevated);
        font-size: 11.5px;
    }

    .drawer-running__dot {
        width: 7px;
        height: 7px;
        flex: none;
        border-radius: 50%;
        background: var(--tr-accent);
        animation: drawer-running-pulse 1.1s ease-in-out infinite;
    }

    .drawer-running__label {
        display: inline-flex;
        flex: none;
        gap: 5px;
        align-items: baseline;
    }

    .drawer-running__message {
        flex: 1 1 auto;
        min-width: 0;
    }

    .drawer-running__elapsed {
        flex: none;
        margin-left: auto;
    }

    .drawer-cleanup {
        flex: none;
        margin: 10px 16px 0;
    }

    .drawer-cleanup__body {
        display: flex;
        flex-wrap: wrap;
        gap: 8px 12px;
        align-items: center;
        justify-content: space-between;
    }

    .drawer-cleanup__actions {
        display: flex;
        flex-wrap: wrap;
        gap: 6px;
        margin-left: auto;
    }

    @keyframes drawer-running-pulse {
        0%,
        100% {
            opacity: 0.35;
            transform: scale(0.8);
        }

        50% {
            opacity: 1;
            transform: scale(1);
        }
    }

    .drawer-notice {
        margin: 10px 20px 0;
    }

    .tabs {
        display: flex;
        gap: 2px;
    }

    .tabs :global(.tr-btn.active) {
        background: var(--tr-accent-soft);
        color: var(--tr-accent);
    }

    .history-body {
        display: grid;
        flex: 1;
        grid-template-columns: minmax(280px, 380px) minmax(0, 1fr);
        min-height: 0;
    }

    .history-body--selected {
        grid-template-columns: var(--compact-graph-width, 120px) minmax(0, 1fr);
    }

    .changes-bar {
        display: flex;
        flex: none;
        flex-wrap: wrap;
        gap: 12px;
        align-items: flex-end;
        padding: 12px 16px;
        border-bottom: 1px solid var(--tr-line);
        background: var(--tr-bg-elevated);
    }

    .changes-bar .field {
        min-width: 240px;
        max-width: 420px;
    }

    .changes-meta {
        display: flex;
        flex: 1;
        flex-wrap: wrap;
        gap: 6px;
        align-items: center;
        min-width: 0;
        padding-bottom: 8px;
        font-size: 10px;
    }

    .graph-pane {
        min-height: 0;
        padding: 8px 8px 20px;
        overflow-y: auto;
        scrollbar-gutter: stable;
        border-right: 1px solid var(--tr-line);
    }

    /* Keep the header height identical in the compact rail, so selecting a
       commit never moves the rows vertically. */
    .graph-pane > .pane-head {
        align-items: center;
        min-height: 37px;
    }

    .graph-pane--compact {
        padding: 8px 3px 12px;
        overflow-x: hidden;
        scrollbar-gutter: auto;
    }

    .pane-head {
        display: flex;
        flex-wrap: wrap;
        gap: 8px;
        justify-content: space-between;
        padding: 2px 6px 8px;
        font-size: 10.5px;
    }

    .pane-head__info {
        display: flex;
        flex-wrap: wrap;
        gap: 8px;
        align-items: center;
        min-width: 0;
    }

    .graph-tools {
        display: flex;
        flex-wrap: wrap;
        gap: 4px;
        align-items: center;
    }

    .pane-note {
        padding: 10px 6px;
    }

    .lane-hint {
        margin: 0;
        padding: 0 6px 6px;
        font-size: 9.5px;
    }

    .load-more {
        margin-top: 8px;
    }

    .detail-pane {
        display: flex;
        flex-direction: column;
        min-width: 0;
        min-height: 0;
        overflow: hidden;
    }

    .detail-placeholder {
        padding: 16px 20px 32px;
        overflow-y: auto;
    }

    .commit-view {
        display: grid;
        flex: 1;
        grid-template-columns: minmax(420px, 640px) minmax(0, 1fr);
        min-height: 0;
    }

    .commit-view--collapsed {
        grid-template-columns: minmax(0, 1fr);
    }

    .commit-side {
        min-width: 0;
        padding: 16px 16px 32px;
        overflow-y: auto;
        scrollbar-gutter: stable;
        border-right: 1px solid var(--tr-line);
    }

    .commit-diff {
        display: flex;
        flex-direction: column;
        min-width: 0;
        min-height: 0;
        padding: 10px 20px 16px;
        overflow: hidden;
    }

    .diff-selectable {
        display: flex;
        flex: 1;
        flex-direction: column;
        min-height: 0;
    }

    .diff-truncated {
        display: inline-flex;
        flex: none;
        align-items: center;
    }

    .diff-truncated :global(.tr-chip),
    .chip-wrap :global(.tr-chip) {
        display: inline-flex;
        gap: 5px;
        align-items: center;
    }

    .diff-truncated :global(.tr-chip) {
        height: 18px;
        padding: 0 7px;
        font-size: 9px;
    }

    .chip-wrap {
        display: inline-flex;
        flex: none;
        align-items: center;
    }

    .diff-bar {
        display: flex;
        flex: none;
        flex-wrap: wrap;
        gap: 8px;
        align-items: center;
        margin-bottom: 8px;
        font-size: 10.5px;
    }

    .commit-body {
        max-width: 80ch;
        margin: 0 0 12px;
        padding: 8px 10px;
        overflow-x: auto;
        border: 1px solid var(--tr-line);
        border-radius: var(--tr-radius-sm);
        background: var(--tr-bg);
        color: var(--tr-ink-2);
        font-family: var(--tr-font-mono);
        font-size: 11px;
        line-height: 1.5;
        white-space: pre-wrap;
        overflow-wrap: anywhere;
    }

    .detail-head__row {
        display: flex;
        align-items: center;
        gap: 10px;
        font-size: 10.5px;
    }

    .detail-deselect {
        display: inline-flex;
        margin-left: auto;
    }

    .detail-head h3 {
        margin: 8px 0 4px;
        font-size: 14px;
        font-weight: 600;
        line-height: 1.35;
        overflow-wrap: anywhere;
    }

    .detail-parent {
        margin: 0 0 12px;
        font-size: 10px;
    }

    .compare-actions {
        display: flex;
        flex-wrap: wrap;
        gap: 6px;
        margin: 0 0 12px;
    }

    .detail-delete-error {
        margin: -4px 0 12px;
    }

    .kind {
        color: var(--tr-info);
        font-family: var(--tr-font-mono);
        font-size: 9.5px;
        text-transform: uppercase;
        letter-spacing: 0.04em;
    }

    .diff-tool {
        margin-left: auto;
        font-size: 9px;
        letter-spacing: 0.04em;
        text-transform: uppercase;
    }

    .sig-chip {
        display: inline-flex;
        align-items: center;
        white-space: nowrap;
    }

    .sig-chip :global(.tr-chip) {
        display: inline-flex;
        gap: 4px;
        align-items: center;
        height: 18px;
        padding: 0 6px;
        font-size: 9.5px;
        font-weight: 600;
    }

    .detail-files {
        display: flex;
        flex-direction: column;
        margin: 12px 0 0;
        border: 1px solid var(--tr-line);
        border-radius: var(--tr-radius-sm);
        overflow: hidden;
    }

    .detail-tags {
        display: flex;
        flex-wrap: wrap;
        gap: 5px;
        margin: 10px 0 0;
    }

    .tag-chip {
        display: inline-flex;
        gap: 5px;
        align-items: center;
        max-width: 100%;
        height: 22px;
        padding: 0 3px 0 8px;
        background: var(--tr-warning-soft);
        color: var(--tr-warning);
        border: 1px solid var(--tr-line);
        border-radius: var(--tr-radius-pill);
        font-family: var(--tr-font-mono);
        font-size: 10px;
        font-weight: 600;
    }

    .tag-chip__name {
        min-width: 0;
    }

    .tag-chip__delete {
        display: inline-flex;
        flex: none;
        align-items: center;
        justify-content: center;
        width: 16px;
        height: 16px;
        padding: 0;
        color: inherit;
        background: transparent;
        border: 0;
        border-radius: 50%;
        cursor: pointer;
    }

    .tag-chip__delete:hover {
        background: var(--tr-warning);
        color: var(--tr-bg-elevated);
    }

    .detail-filter-empty {
        margin: 12px 0 0;
        font-size: 11px;
    }

    .detail-file {
        display: flex;
        gap: 8px;
        align-items: center;
        min-width: 0;
        padding: 4px 8px;
        border: 0;
        border-bottom: 1px solid var(--tr-line);
        background: transparent;
        color: inherit;
        font-size: 12px;
        text-align: left;
    }

    .detail-file:last-child {
        border-bottom: 0;
    }

    .detail-file:hover {
        background: var(--tr-bg-hover);
    }

    .detail-file:focus-visible {
        outline-offset: -2px;
    }

    .detail-file.active {
        background: var(--tr-bg-active);
        box-shadow: inset 2px 0 var(--tr-accent);
    }

    .file-status {
        width: 18px;
        flex: none;
        font-family: var(--tr-font-mono);
        font-size: 9.5px;
        font-weight: 650;
    }

    .file-status--A {
        color: var(--tr-success);
    }

    .file-status--M {
        color: var(--tr-accent);
    }

    .file-status--D {
        color: var(--tr-danger);
    }

    .file-status--R {
        color: var(--tr-info);
    }

    .branches-body {
        flex: 1;
        min-height: 0;
        padding: 16px 20px 32px;
        overflow-y: auto;
        scrollbar-gutter: stable;
    }

    .field {
        display: flex;
        flex: 1;
        flex-direction: column;
        gap: 4px;
        min-width: 180px;
    }

    .field-label {
        color: var(--tr-faint);
        font-size: 9.5px;
        text-transform: uppercase;
        letter-spacing: 0.05em;
    }

    .section {
        margin-top: 20px;
    }

    .branch-list,
    .worktree-list {
        display: flex;
        flex-direction: column;
        border: 1px solid var(--tr-line);
        border-radius: var(--tr-radius-sm);
        overflow: hidden;
    }

    .branch-row,
    .worktree-row {
        display: flex;
        gap: 8px;
        align-items: center;
        padding: 5px 8px;
        border-bottom: 1px solid var(--tr-line);
    }

    .branch-row:last-child,
    .worktree-row:last-child {
        border-bottom: 0;
    }

    .tag-cloud {
        display: flex;
        flex-wrap: wrap;
        gap: 6px;
        padding: 2px 0 4px;
    }

    .tag-pill {
        display: inline-flex;
        align-items: center;
        gap: 3px;
        min-width: 0;
        max-width: 100%;
        padding: 1px 2px 1px 7px;
        border-radius: var(--tr-radius-pill);
        background: var(--tr-warning-soft);
        color: var(--tr-warning);
        font-family: var(--tr-font-mono);
        font-size: 9.5px;
        font-weight: 600;
    }

    .tag-pill__name {
        max-width: 220px;
        overflow: hidden;
        font-size: 9.5px;
        text-overflow: ellipsis;
        white-space: nowrap;
    }

    .tag-push {
        display: inline-flex;
        flex: none;
        align-items: center;
        justify-content: center;
        width: 19px;
        height: 19px;
        padding: 0;
        border: 0;
        border-radius: 50%;
        background: transparent;
        color: var(--tr-warning);
        cursor: pointer;
        opacity: 0.75;
    }

    .tag-push:hover:not(:disabled) {
        background: var(--tr-bg-hover);
        color: var(--tr-accent);
        opacity: 1;
    }

    .tag-push:disabled {
        cursor: not-allowed;
        opacity: 0.35;
    }

    .branch-row:hover {
        background: var(--tr-bg-hover);
    }

    .branch-row.active {
        background: var(--tr-bg-active);
    }

    .branch-row.focused {
        background: var(--tr-accent-soft);
        box-shadow: inset 2px 0 var(--tr-accent);
    }

    .branch-row__main,
    .worktree-row__main {
        display: flex;
        flex: 1;
        flex-wrap: wrap;
        gap: 8px;
        align-items: center;
        min-width: 0;
        font-size: 12px;
    }

    .branch-row__actions,
    .worktree-row__actions {
        display: flex;
        flex: none;
        align-items: center;
        justify-content: flex-end;
        gap: 2px;
    }

    .action-slot {
        display: inline-flex;
        flex: none;
        align-items: center;
        justify-content: flex-end;
    }

    .action-slot--changes {
        width: 74px;
    }

    .action-slot--integrate {
        width: 78px;
        margin-left: 8px;
    }

    .action-slot--pull {
        width: 48px;
        margin-left: 8px;
    }

    .action-slot--push {
        width: 68px;
    }

    .action-slot--pr {
        width: 28px;
    }

    .action-slot--merge {
        width: 62px;
        margin-left: 8px;
    }

    .action-slot--delete {
        width: 28px;
        margin-left: 8px;
    }

    .action-slot--compare {
        width: 76px;
        margin-left: 8px;
    }

    .action-slot--base {
        width: 72px;
    }

    .branch-upstream,
    .branch-subject {
        font-size: 10px;
    }

    .branch-upstream--gone {
        color: var(--tr-warning);
    }

    .branch-gone :global(.tr-chip) {
        height: 18px;
        padding: 0 7px;
        font-size: 9px;
    }

    .branch-subject {
        flex: 1;
        min-width: 120px;
    }

    .branch-sync {
        display: inline-flex;
        flex: none;
        gap: 4px;
        align-items: center;
    }

    .branch-sync :global(.tr-chip) {
        height: 16px;
        padding: 0 5px;
        font-size: 9px;
        font-weight: 600;
    }

    .ref {
        padding: 0 6px;
        border-radius: var(--tr-radius-pill);
        font-family: var(--tr-font-mono);
        font-size: 9.5px;
        font-weight: 600;
        white-space: nowrap;
    }

    .ref--local {
        background: var(--tr-accent-soft);
        color: var(--tr-accent);
    }

    .ref--remote {
        background: var(--tr-info-soft);
        color: var(--tr-info);
    }

    .ref--head {
        background: var(--tr-success-soft);
        color: var(--tr-success);
    }

    .flag {
        font-weight: 650;
    }

    @media (max-width: 1280px) {
        .drawer-head {
            grid-template-areas:
                'title actions'
                'compare compare';
            grid-template-columns: minmax(0, 1fr) auto;
        }

        .drawer-title {
            grid-area: title;
        }

        .drawer-actions {
            grid-area: actions;
        }

        .header-compare {
            grid-area: compare;
            justify-content: flex-start;
        }
    }

    @media (min-width: 861px) and (max-width: 1280px) {
        .commit-view:not(.commit-view--collapsed) {
            grid-template-columns: minmax(300px, 420px) minmax(0, 1fr);
        }
    }

    @media (max-width: 860px) {
        .drawer {
            inset: calc(var(--tr-window-chrome-height, 0px) + 6px) 6px 6px;
            max-width: none;
            border-radius: var(--tr-radius-sm);
        }

        .history-body {
            grid-template-rows: minmax(180px, 40vh) minmax(0, 1fr);
            grid-template-columns: 1fr;
        }

        .graph-pane {
            border-right: 0;
            border-bottom: 1px solid var(--tr-line);
        }

        .branch-row,
        .worktree-row {
            flex-wrap: wrap;
        }

        .branch-row__actions,
        .worktree-row__actions {
            width: 100%;
        }

        .commit-view {
            grid-template-columns: 1fr;
            grid-template-rows: auto minmax(0, 1fr);
        }

        .commit-view--collapsed {
            grid-template-rows: minmax(0, 1fr);
        }

        .commit-side {
            max-height: 40vh;
            border-right: 0;
            border-bottom: 1px solid var(--tr-line);
        }
    }
    @media (prefers-reduced-motion: reduce) {
        .drawer-running__dot {
            animation: none;
            opacity: 1;
        }
    }
</style>
