<script lang="ts">
    import { onMount, tick } from 'svelte';
    import DiffView from './DiffView.svelte';
    import Icon from './ui/Icon.svelte';
    import HighlightPath from './ui/HighlightPath.svelte';
    import PathFilter from './ui/PathFilter.svelte';
    import { diffTruncated } from '../lib/diff';
    import { matchesPathFilter } from '../lib/filter';
    import { absoluteTime, relativeTime } from '../lib/format';
    import { confirm } from '../lib/confirm.svelte';
    import {
        fetchRange,
        fetchSnapshot,
        fetchTimeline,
        fetchWorktreeDiff,
        revertSnapshots,
        setSnapshotLabel,
    } from '../lib/timeline';
    import type { SnapshotDetail, TimelineEntry } from '../lib/timeline';
    import { resolvedTheme } from '../lib/theme.svelte';
    import { tooltip } from '../lib/tooltip.svelte';
    import type { Worktree } from '../lib/types';

    interface Props {
        worktree: Worktree;
        projectName: string;
        selectedHash: string | null;
        selectedFrom: string | null;
        selectedFiles: string[];
        all: boolean;
        filter: string;
        detailFilter: string;
        onSelect: (hash: string | null) => void;
        onSelectRange: (from: string, to: string) => void;
        onToggleAll: () => void;
        onSelectFiles: (files: string[]) => void;
        onSetFilter: (value: string) => void;
        onSetDetailFilter: (value: string) => void;
        onOpenChanges?: () => void;
        onClose: () => void;
    }

    const {
        worktree,
        projectName,
        selectedHash,
        selectedFrom,
        selectedFiles,
        all,
        filter: fileFilter,
        detailFilter: detailFileFilter,
        onSelect,
        onSelectRange,
        onToggleAll,
        onSelectFiles,
        onSetFilter,
        onSetDetailFilter,
        onOpenChanges,
        onClose,
    }: Props = $props();

    // Status frames replace the worktree object. The derived string keeps the
    // path stable so effects do not refetch on every scan.
    const worktreePath = $derived(worktree.path);

    let entries = $state<TimelineEntry[]>([]);
    let hasMore = $state(false);
    let loading = $state(false);
    let error = $state<string | null>(null);
    let fileInput = $state('');
    let detail = $state<SnapshotDetail | null>(null);
    let detailLoading = $state(false);
    let detailError = $state<string | null>(null);
    let reverting = $state(false);
    let revertMessage = $state<string | null>(null);
    let revertError = $state<string | null>(null);
    let labelEditing = $state(false);
    let labelDraft = $state('');
    let labelSaving = $state(false);
    let labelError = $state<string | null>(null);
    let labelInput = $state<HTMLInputElement | null>(null);
    let filesOpen = $state(true);
    let now = $state(Date.now());

    let lastSnapshots = $state<number | null>(null);
    let lastFilter: string | null = null;
    let lastDetailKey = '';
    let pendingReload = false;
    let anchorHash = $state<string | null>(null);
    let anchorPath = $state<string | null>(null);
    const selectedSet = $derived(new Set(selectedFiles));
    const baseDetailFiles = $derived(
        (detail?.files ?? []).filter(file => matchesPathFilter(file, fileFilter))
    );
    const detailFiles = $derived(
        baseDetailFiles.filter(file => matchesPathFilter(file, detailFileFilter))
    );
    // In the all view, a new snapshot must re-fetch the cumulative diff even
    // though no hash in the URL changes.
    const snapshotRevision = $derived(all ? (worktree.snapshots ?? 0) : 0);

    const rangeBounds = $derived.by(() => {
        if (!selectedFrom || !selectedHash) return null;
        const first = entries.findIndex(entry => entry.hash === selectedFrom);
        const last = entries.findIndex(entry => entry.hash === selectedHash);
        if (first < 0 || last < 0) return null;
        return { first: Math.min(first, last), last: Math.max(first, last) };
    });

    async function load(reset: boolean): Promise<void> {
        if (loading) {
            if (reset) pendingReload = true;
            return;
        }
        loading = true;
        error = null;
        try {
            const offset = reset ? 0 : entries.length;
            const page = await fetchTimeline(worktreePath, 50, offset, fileFilter);
            entries = reset ? page.entries : [...entries, ...page.entries];
            hasMore = page.hasMore;
        } catch (cause) {
            error = cause instanceof Error ? cause.message : 'could not load the timeline';
        } finally {
            loading = false;
            if (pendingReload) {
                pendingReload = false;
                void load(true);
            }
        }
    }

    async function requestRevert(): Promise<void> {
        if (!detail || reverting) return;
        if (detail.kind !== 'snapshot' && detail.kind !== 'range') return;
        const from = detail.kind === 'range' ? detail.from : detail.hash;
        const to = detail.hash;
        if (!from || !to) return;

        const range = detail.kind === 'range';
        const count = detail.count && detail.count > 1 ? `${detail.count} snapshots` : 'this range';
        const files = selectedFiles;
        const scope = range ? count : 'this snapshot';
        const subject = files.length
            ? `${files.length} selected file${files.length === 1 ? '' : 's'} from ${scope}`
            : `all changed files in ${scope}`;
        const confirmed = await confirm({
            title: files.length
                ? 'Revert selected files'
                : range
                  ? 'Revert snapshot range'
                  : 'Revert snapshot',
            message: `Revert ${subject}? Files added in the selection are deleted; changed files are restored to their previous state. The next snapshot records the revert.`,
            confirmLabel: 'Revert',
            cancelLabel: 'Cancel',
            danger: true,
        });
        if (!confirmed) return;

        reverting = true;
        revertError = null;
        revertMessage = null;
        try {
            const result = await revertSnapshots(worktreePath, from, to, files);
            const parts = [`${result.restored.length} restored`, `${result.deleted.length} deleted`];
            if (result.unchanged.length) parts.push(`${result.unchanged.length} unchanged`);
            if (result.skipped.length) parts.push(`${result.skipped.length} skipped`);
            revertMessage = `Revert done: ${parts.join(', ')}. The next snapshot records the change.`;
        } catch (cause) {
            revertError = cause instanceof Error ? cause.message : 'could not revert the selection';
        } finally {
            reverting = false;
        }
    }

    function select(entry: TimelineEntry, extend: boolean): void {
        if (!extend) {
            anchorHash = entry.hash;
            onSelect(entry.hash);
            return;
        }
        const anchor = anchorHash ?? selectedHash;
        if (!anchor) {
            anchorHash = entry.hash;
            onSelect(entry.hash);
            return;
        }
        const anchorIndex = entries.findIndex(item => item.hash === anchor);
        const targetIndex = entries.findIndex(item => item.hash === entry.hash);
        if (anchorIndex < 0 || targetIndex < 0 || anchorIndex === targetIndex) {
            anchorHash = entry.hash;
            onSelect(entry.hash);
            return;
        }
        // The list is newest first, so the larger index is the older snapshot.
        const older = entries[Math.max(anchorIndex, targetIndex)].hash;
        const newer = entries[Math.min(anchorIndex, targetIndex)].hash;
        onSelectRange(older, newer);
    }

    function selectFile(path: string, event: MouseEvent): void {
        const paths = detail?.files.map(file => file.path) ?? [];
        const index = paths.indexOf(path);
        if (index < 0) return;

        const selected = new Set(selectedFiles);
        if (event.shiftKey) {
            const anchorIndex = anchorPath ? paths.indexOf(anchorPath) : -1;
            if (anchorIndex >= 0) {
                const start = Math.min(anchorIndex, index);
                const end = Math.max(anchorIndex, index);
                if (!(event.ctrlKey || event.metaKey)) selected.clear();
                for (const item of paths.slice(start, end + 1)) selected.add(item);
            } else {
                selected.clear();
                selected.add(path);
                anchorPath = path;
            }
        } else if (event.ctrlKey || event.metaKey) {
            if (selected.has(path)) selected.delete(path);
            else selected.add(path);
            anchorPath = path;
        } else {
            if (selected.size === 1 && selected.has(path)) {
                selected.clear();
            } else {
                selected.clear();
                selected.add(path);
            }
            anchorPath = path;
        }
        onSelectFiles(paths.filter(item => selected.has(item)));
    }

    function applyFilter(event: SubmitEvent): void {
        event.preventDefault();
        onSetFilter(fileInput.trim());
        onSetDetailFilter('');
        onSelect(null);
    }

    function filterByFile(path: string): void {
        fileInput = path;
        onSetFilter(path);
        onSetDetailFilter('');
        onSelect(null);
    }

    function clearFilter(): void {
        fileInput = '';
        onSetFilter('');
        onSetDetailFilter('');
        onSelect(null);
    }

    function diffToolLabel(tool: string): string {
        switch (tool) {
            case 'difft':
                return 'difftastic';
            case 'delta':
                return 'delta';
            default:
                return 'git diff';
        }
    }

    function diffToolTitle(tool: string): string {
        switch (tool) {
            case 'difft':
                return 'Structural diff by difftastic';
            case 'delta':
                return 'Syntax-highlighted diff by delta';
            default:
                return 'Unified diff by git';
        }
    }

    function kindLabel(kind: string): string {
        switch (kind) {
            case 'snapshot':
                return 'snap';
            case 'base':
                return 'base';
            case 'archive':
                return 'archive';
            case 'range':
                return 'range';
            case 'all':
                return 'all';
            default:
                return 'commit';
        }
    }

    function entryTitle(entry: TimelineEntry): string {
        const parts: string[] = [];
        if (entry.kind === 'snapshot' && entry.branch) {
            parts.push(`${entry.branch}@${entry.head}`);
        }
        if (entry.label) parts.push(entry.label);
        parts.push(entry.subject);
        return parts.join(' · ');
    }

    async function startLabelEdit(): Promise<void> {
        labelDraft = detail?.label ?? '';
        labelError = null;
        labelEditing = true;
        await tick();
        labelInput?.focus();
    }

    function cancelLabelEdit(): void {
        labelEditing = false;
        labelError = null;
        labelDraft = detail?.label ?? '';
    }

    async function saveLabel(event: SubmitEvent): Promise<void> {
        event.preventDefault();
        if (!detail || labelSaving) return;
        const hash = detail.hash;
        labelSaving = true;
        labelError = null;
        try {
            const saved = await setSnapshotLabel(worktreePath, hash, labelDraft);
            if (selectedHash !== hash) return;
            detail = { ...detail, label: saved || undefined };
            const entry = entries.find(item => item.hash === hash);
            if (entry) entry.label = saved || undefined;
            labelDraft = saved;
            labelEditing = false;
        } catch (cause) {
            if (selectedHash === hash) {
                labelError =
                    cause instanceof Error ? cause.message : 'could not save the label';
            }
        } finally {
            labelSaving = false;
        }
    }

    onMount(() => {
        const previousOverflow = document.body.style.overflow;
        document.body.style.overflow = 'hidden';
        const timer = window.setInterval(() => {
            now = Date.now();
        }, 10000);
        void load(true);
        return () => {
            window.clearInterval(timer);
            document.body.style.overflow = previousOverflow;
        };
    });

    // The selected commit and file live in the URL, so back/forward and a
    // reload land on the same view. The effect also guards against out-of-order
    // responses when the selection changes quickly.
    $effect(() => {
        const isAll = all;
        // Read the revision only for the all view so a new snapshot refreshes
        // the cumulative diff without re-fetching fixed single snapshots.
        let liveRevision = 0;
        if (isAll) liveRevision = snapshotRevision;
        void liveRevision;
        const hash = selectedHash;
        const from = selectedFrom;
        const files = selectedFiles;
        const appearance = resolvedTheme();
        const key = `${isAll ? 'all' : ''}|${from ?? ''}|${hash ?? ''}`;
        if (key !== lastDetailKey) {
            revertMessage = null;
            revertError = null;
            anchorPath = null;
            labelEditing = false;
            labelDraft = '';
            labelSaving = false;
            labelError = null;
            detail = null;
            lastDetailKey = key;
        }
        detailError = null;
        if (!isAll && !hash) {
            detail = null;
            detailLoading = false;
            return;
        }
        detailLoading = true;
        let cancelled = false;
        void (async () => {
            try {
                const result = isAll
                    ? await fetchWorktreeDiff(worktreePath, files, appearance)
                    : from
                      ? await fetchRange(worktreePath, from, hash!, files, appearance)
                      : await fetchSnapshot(worktreePath, hash!, files, appearance);
                if (!cancelled) detail = result;
            } catch (cause) {
                if (!cancelled) {
                    detailError =
                        cause instanceof Error ? cause.message : 'could not load the snapshot';
                }
            } finally {
                if (!cancelled) detailLoading = false;
            }
        })();
        return () => {
            cancelled = true;
        };
    });

    // The applied global filter is URL state. Reloading here covers the form,
    // the funnel action and back/forward navigation.
    $effect(() => {
        fileInput = fileFilter;
    });

    $effect(() => {
        if (lastFilter === null) {
            lastFilter = fileFilter;
            return;
        }
        if (fileFilter === lastFilter) return;
        lastFilter = fileFilter;
        void load(true);
    });

    // A new snapshot for this worktree refreshes the newest page while the
    // drawer is open; older pages are not disturbed.
    $effect(() => {
        const count = worktree.snapshots ?? 0;
        if (lastSnapshots === null) {
            lastSnapshots = count;
            return;
        }
        if (count === lastSnapshots) return;
        lastSnapshots = count;
        void load(true);
    });
</script>

<svelte:window
    onkeydown={(event) => {
        if (event.key === 'Escape') onClose();
    }}
/>

<div class="drawer-backdrop" role="presentation" onclick={onClose}></div>

<div class="drawer" role="dialog" aria-modal="true" aria-label="Project timeline">
    <header class="drawer-head">
        <div class="drawer-title">
            <h2>Timeline</h2>
            <p class="drawer-sub mono">
                <span class="drawer-sub__name truncate">{projectName || '—'}</span>
                <span class="drawer-sub__sep" aria-hidden="true">·</span>
                {#if onOpenChanges}
                    <button
                        type="button"
                        class="branch-chip"
                        use:tooltip={`Open Changes for ${worktree.branch}`}
                        onclick={onOpenChanges}
                    >
                        <Icon name="git" size={11} />
                        <span class="truncate">{worktree.branch}</span>
                    </button>
                {:else}
                    <span class="branch-chip branch-chip--static">
                        <Icon name="git" size={11} />
                        <span class="truncate">{worktree.branch}</span>
                    </span>
                {/if}
                <span class="drawer-sub__sep" aria-hidden="true">·</span>
                <span class="drawer-sub__path truncate">{worktreePath}</span>
            </p>
        </div>
        <button type="button" class="icon-btn" aria-label="Close timeline" onclick={onClose}>
            <Icon name="close" size={18} />
        </button>
    </header>

    <form class="drawer-filter" onsubmit={applyFilter}>
        <div class="search-wrap">
            <Icon name="search" size={15} />
            <input
                class="input input--search"
                type="search"
                placeholder="Filter snapshots by path or file name…"
                bind:value={fileInput}
            />
        </div>
        <button type="submit" class="btn btn--secondary btn--sm" disabled={loading}>Filter</button>
        {#if fileFilter}
            <button type="button" class="btn btn--ghost btn--sm" onclick={clearFilter}>Clear</button>
        {/if}
    </form>

    <div class="drawer-body">
        <div class="timeline-pane">
            {#if error}
                <p class="notice notice--error">{error}</p>
            {/if}

            {#if entries.length === 0 && !loading}
                <p class="muted timeline-empty">
                    No changes{fileFilter ? ' touch this file' : ' since initialization'} yet.
                </p>
            {:else}
                {#if entries.length > 0}
                    <div class="timeline-tools">
                        <button
                            type="button"
                            class="btn btn--ghost btn--sm timeline-all"
                            class:active={all}
                            aria-pressed={all}
                            use:tooltip={all
                                ? 'Clear the all-snapshots selection'
                                : 'Select every snapshot and show the whole worktree diff'}
                            onclick={onToggleAll}
                        >
                            {all ? 'Clear' : 'Select all'}
                        </button>
                    </div>
                {/if}
                {#if entries.length > 1 && !all}
                    <p class="timeline-hint">Shift-click for range</p>
                {/if}
                <ul class="timeline-list">
                    {#each entries as entry, index (entry.hash)}
                        <li>
                            <button
                                type="button"
                                class="timeline-entry"
                                class:active={selectedHash === entry.hash}
                                class:in-range={all ||
                                    (rangeBounds !== null &&
                                        index >= rangeBounds.first &&
                                        index <= rangeBounds.last)}
                                use:tooltip={entryTitle(entry)}
                                aria-label={entryTitle(entry)}
                                onclick={event => select(entry, event.shiftKey)}
                            >
                                <span class="timeline-entry__time mono faint">
                                    {relativeTime(entry.time, now)}
                                </span>
                                <span class="timeline-entry__hash mono faint">
                                    {entry.hash.slice(0, 8)}
                                </span>
                            </button>
                        </li>
                    {/each}
                </ul>
            {/if}

            {#if loading}
                <p class="muted timeline-empty">Loading…</p>
            {/if}
            {#if hasMore}
                <button
                    type="button"
                    class="btn btn--ghost btn--sm"
                    disabled={loading}
                    onclick={() => void load(false)}
                >
                    Load more
                </button>
            {/if}
        </div>

        <div class="detail-pane">
            {#if detailLoading && !detail}
                <p class="muted">Loading snapshot…</p>
            {:else if detailError}
                <p class="notice notice--error">{detailError}</p>
            {:else if detail}
                <header class="detail-head">
                    <div class="detail-head__row">
                        <span class={`kind kind--${detail.kind}`}>{kindLabel(detail.kind)}</span>
                        <span class="mono faint" use:tooltip={detail.hash}>{detail.hash.slice(0, 12)}</span>
                        <span class="faint" use:tooltip={absoluteTime(detail.time)}>
                            {relativeTime(detail.time, now)}
                        </span>
                        <span class="detail-head__actions">
                            {#if diffTruncated(detail.diff, detail.truncated)}
                                <span
                                    class="chip chip--warn diff-truncated"
                                    use:tooltip={'The patch is cut off at the diff limit'}
                                >
                                    <Icon name="warning" size={11} />
                                    Diff truncated
                                </span>
                            {/if}
                            {#if detail.diffTool}
                                <span
                                    class="diff-tool mono faint"
                                    use:tooltip={diffToolTitle(detail.diffTool)}
                                >
                                    {diffToolLabel(detail.diffTool)}
                                </span>
                            {/if}
                            {#if detail.kind === 'snapshot' || detail.kind === 'range'}
                                <button
                                    type="button"
                                    class="btn btn--danger btn--sm"
                                    disabled={reverting}
                                    onclick={() => void requestRevert()}
                                >
                                    {reverting ? 'Reverting…' : 'Revert'}
                                </button>
                            {/if}
                        </span>
                    </div>
                    {#if all || (selectedFrom && selectedHash)}
                        <div class="range-bar">
                            <span class="range-chip">
                                {all
                                    ? detail?.count
                                        ? `all ${detail.count} snapshots`
                                        : 'all snapshots'
                                    : detail?.count
                                      ? `${detail.count} snapshots`
                                      : 'Snapshot range'}
                            </span>
                            {#if all}
                                <span class="mono faint truncate">since initialization</span>
                            {:else}
                                <span
                                    class="mono faint truncate"
                                    use:tooltip={`${selectedFrom} → ${selectedHash}`}
                                >
                                    {selectedFrom?.slice(0, 8)} → {selectedHash?.slice(0, 8)}
                                </span>
                            {/if}
                            <button
                                type="button"
                                class="btn btn--ghost btn--sm"
                                onclick={all ? onToggleAll : () => onSelect(selectedHash)}
                            >
                                {all ? 'Clear' : 'Single snapshot'}
                            </button>
                        </div>
                    {/if}
                    <h3>{detail.subject}</h3>
                    {#if detail.parent && !all}
                        <p class="muted mono detail-parent" use:tooltip={detail.parent}>
                            parent {detail.parent.slice(0, 12)}
                        </p>
                    {/if}
                    {#if !selectedFrom && !all}
                        <div class="label-row">
                            {#if labelEditing}
                                <form class="label-form" onsubmit={saveLabel}>
                                    <input
                                        class="input"
                                        type="text"
                                        maxlength="120"
                                        placeholder="Label for this snapshot"
                                        bind:this={labelInput}
                                        bind:value={labelDraft}
                                        disabled={labelSaving}
                                    />
                                    <button
                                        type="submit"
                                        class="btn btn--secondary btn--sm"
                                        disabled={labelSaving}
                                    >
                                        {labelSaving ? 'Saving…' : 'Save'}
                                    </button>
                                    <button
                                        type="button"
                                        class="btn btn--ghost btn--sm"
                                        disabled={labelSaving}
                                        onclick={cancelLabelEdit}
                                    >
                                        Cancel
                                    </button>
                                </form>
                                {#if labelError}
                                    <p class="notice notice--error label-error">{labelError}</p>
                                {/if}
                            {:else if detail.label}
                                <button
                                    type="button"
                                    class="label-chip"
                                    use:tooltip={'Edit label'}
                                    onclick={() => void startLabelEdit()}
                                >
                                    {detail.label}
                                </button>
                            {:else}
                                <button
                                    type="button"
                                    class="btn btn--ghost btn--sm label-add"
                                    onclick={() => void startLabelEdit()}
                                >
                                    Add label
                                </button>
                            {/if}
                        </div>
                    {/if}
                </header>

                <div class="snapshot-view" class:snapshot-view--collapsed={!filesOpen}>
                    <div class="snapshot-files">
                        {#if detail.files.length > 0}
                            {#if fileFilter}
                                <p class="global-filter-note">
                                    <Icon name="filter" size={11} />
                                    <span>
                                        Global filter <span class="mono global-filter-term">{fileFilter}</span>
                                        applied
                                    </span>
                                    <span class="faint">{baseDetailFiles.length} of {detail.files.length} files</span>
                                </p>
                            {/if}
                            <PathFilter
                                value={detailFileFilter}
                                onchange={onSetDetailFilter}
                                shown={detailFiles.length}
                                total={baseDetailFiles.length}
                                placeholder="Filter snapshot files…"
                                ariaLabel="Filter snapshot files"
                            />
                            {#if detailFiles.length > 1}
                                <p class="file-hint">Shift-, Ctrl- or Cmd-click for multiple files</p>
                            {/if}
                            {#if detailFiles.length > 0}
                                <div class="detail-files">
                                    {#each detailFiles as file (file.path)}
                                        <div class="detail-file" class:active={selectedSet.has(file.path)}>
                                            <button
                                                type="button"
                                                class="detail-file__main"
                                                use:tooltip={selectedSet.has(file.path)
                                                    ? 'Remove from selection'
                                                    : 'Select file (Shift, Ctrl or Cmd for multiple)'}
                                                onclick={event => selectFile(file.path, event)}
                                            >
                                                <span class={`file-status file-status--${file.status}`}>
                                                    {file.status}
                                                </span>
                                                <HighlightPath
                                                    text={file.path}
                                                    query={detailFileFilter || fileFilter}
                                                />
                                            </button>
                                            <button
                                                type="button"
                                                class="icon-btn icon-btn--inline detail-file__filter"
                                                use:tooltip={`Filter timeline by ${file.path}`}
                                                aria-label={`Filter timeline by ${file.path}`}
                                                onclick={() => filterByFile(file.path)}
                                            >
                                                <Icon name="filter" size={13} />
                                            </button>
                                        </div>
                                    {/each}
                                </div>
                            {:else}
                                <p class="muted file-filter-empty">
                                    {#if baseDetailFiles.length === 0}
                                        No files match the global filter “{fileFilter}”.
                                    {:else if fileFilter}
                                        No files match “{detailFileFilter.trim()}” within the global filter.
                                    {:else}
                                        No files match “{detailFileFilter.trim()}”.
                                    {/if}
                                </p>
                            {/if}
                        {:else if detail.kind === 'base'}
                            <p class="muted">Base commit: history initialized.</p>
                        {:else if detail.kind === 'archive'}
                            <p class="muted">Archive root: the state before the retention window.</p>
                        {:else if detail.kind === 'snapshot'}
                            <p class="muted">No file changes.</p>
                        {/if}
                    </div>

                    <div class="snapshot-diff">
                        <div class="diff-bar">
                            <button
                                type="button"
                                class="icon-btn icon-btn--inline"
                                aria-expanded={filesOpen}
                                aria-label={filesOpen ? 'Hide the file list' : 'Show the file list'}
                                use:tooltip={filesOpen ? 'Hide the file list' : 'Show the file list'}
                                onclick={() => (filesOpen = !filesOpen)}
                            >
                                <span class="chevron-toggle" class:chevron-toggle--open={filesOpen}>
                                    <Icon name="chevron" size={14} />
                                </span>
                            </button>
                            <span class="faint">
                                {detail.files.length}
                                {detail.files.length === 1 ? 'file' : 'files'}
                            </span>
                        </div>
                        {#if selectedFiles.length > 0}
                            <div class="diff-scope">
                                <span class="faint">Diff</span>
                                <span
                                    class="diff-scope__label mono truncate"
                                    use:tooltip={selectedFiles.join('\n')}
                                >
                                    {selectedFiles.length === 1
                                        ? selectedFiles[0]
                                        : `${selectedFiles.length} files selected`}
                                </span>
                                <button
                                    type="button"
                                    class="btn btn--ghost btn--sm"
                                    onclick={() => onSelectFiles([])}
                                >
                                    All files
                                </button>
                            </div>
                        {/if}
                        {#if detailLoading && detail}
                            <p class="muted diff-note">Updating diff…</p>
                        {/if}

                        {#if detail.diff}
                            <DiffView
                                diff={detail.diff}
                                diffTool={detail.diffTool}
                                loading={detailLoading}
                                resetKey={`${detail.hash}:${selectedFiles.join(',')}`}
                            />
                        {:else if selectedFiles.length > 0}
                            <p class="muted diff-note">No textual diff for the selected files.</p>
                        {/if}
                    </div>
                </div>

                {#if revertMessage}
                    <p class="notice revert-notice">{revertMessage}</p>
                {/if}
                {#if revertError}
                    <p class="notice notice--error revert-notice">{revertError}</p>
                {/if}
            {:else}
                <p class="muted">Select a snapshot to see its files and diff.</p>
            {/if}
        </div>
    </div>
</div>

<style>
    .drawer-backdrop {
        position: fixed;
        inset: 0;
        z-index: 40;
        background: rgb(0 0 0 / 52%);
    }

    /* In the installed PWA the OS draws its window controls over the titlebar
     * area. Keep that strip free so the drawer's close button stays below the
     * controls and the titlebar remains draggable. */
    :global(html[data-wco='1']) .drawer-backdrop {
        top: env(titlebar-area-height, 0px);
    }

    :global(html[data-wco='1']) .drawer {
        top: calc(env(titlebar-area-height, 0px) + 10px);
    }

    .drawer {
        position: fixed;
        inset: 10px;
        z-index: 41;
        display: flex;
        flex-direction: column;
        width: auto;
        max-width: none;
        margin: 0 auto;
        overflow: hidden;
        background: var(--bg-elevated);
        border: 1px solid var(--line);
        border-radius: var(--radius);
        box-shadow: var(--shadow-2);
    }

    .drawer-head {
        display: flex;
        flex: none;
        align-items: flex-start;
        gap: 12px;
        padding: 15px 20px;
        border-bottom: 1px solid var(--line);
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
        color: var(--faint);
        font-size: 10.5px;
    }

    .drawer-sub__name {
        flex: 0 1 auto;
        min-width: 0;
    }

    .drawer-sub__sep {
        flex: none;
        color: var(--line-strong);
    }

    .drawer-sub__path {
        flex: 1 1 auto;
        min-width: 0;
    }

    .branch-chip {
        display: inline-flex;
        flex: none;
        gap: 4px;
        align-items: center;
        max-width: 18rem;
        height: 18px;
        padding: 0 7px;
        overflow: hidden;
        border: 0;
        border-radius: var(--radius-pill);
        background: var(--accent-soft);
        color: var(--accent);
        font-family: var(--font-mono);
        font-size: 9.5px;
        font-weight: 600;
        white-space: nowrap;
    }

    button.branch-chip {
        cursor: pointer;
    }

    button.branch-chip:hover {
        background: var(--accent);
        color: var(--bg-elevated);
    }

    button.branch-chip:focus-visible {
        outline: 2px solid var(--accent);
        outline-offset: 1px;
    }

    .branch-chip--static {
        color: var(--faint);
        background: var(--bg-muted);
    }

    .drawer-filter {
        display: flex;
        flex: none;
        align-items: center;
        gap: 8px;
        padding: 10px 20px;
        border-bottom: 1px solid var(--line);
    }

    .drawer-filter .search-wrap {
        flex: 1;
        margin: 0;
    }

    .drawer-body {
        display: grid;
        flex: 1;
        grid-template-columns: 140px minmax(0, 1fr);
        min-height: 0;
    }

    .timeline-pane {
        min-height: 0;
        padding: 8px 8px 20px;
        overflow-y: auto;
        scrollbar-gutter: stable;
        border-right: 1px solid var(--line);
    }

    .timeline-list {
        display: flex;
        flex-direction: column;
        gap: 2px;
        margin: 0;
        padding: 0;
        list-style: none;
    }

    .timeline-tools {
        display: flex;
        margin: 0 0 6px;
    }

    .timeline-all {
        width: 100%;
        justify-content: center;
        font-size: 10px;
    }

    .timeline-all.active {
        background: var(--accent-soft);
        color: var(--accent);
    }

    .timeline-entry {
        display: grid;
        grid-template-columns: minmax(0, 1fr) auto;
        gap: 6px;
        align-items: center;
        width: 100%;
        padding: 5px 6px;
        border: 0;
        border-radius: var(--radius-sm);
        background: transparent;
        color: var(--ink);
        text-align: left;
        transition: background 0.12s var(--ease);
    }

    .timeline-entry:hover {
        background: var(--bg-hover);
    }

    .timeline-entry.in-range {
        background: var(--accent-soft);
    }

    .timeline-entry.active {
        background: var(--bg-active);
        box-shadow: inset 2px 0 var(--accent);
    }

    .timeline-entry__time {
        font-size: 9.5px;
        font-variant-numeric: tabular-nums;
        white-space: nowrap;
    }

    .timeline-entry__hash {
        color: var(--faint);
        font-size: 9px;
        text-align: right;
    }

    .kind--snapshot {
        color: var(--accent);
    }

    .kind--base,
    .kind--archive {
        color: var(--faint);
    }

    .kind--commit {
        color: var(--info);
    }

    .kind--range {
        color: var(--accent);
    }

    .kind--all {
        color: var(--accent);
    }

    .timeline-empty {
        padding: 10px 4px;
    }

    .timeline-hint {
        margin: 0 0 6px;
        padding: 0 6px;
        color: var(--faint);
        font-size: 9px;
    }

    .detail-pane {
        display: flex;
        flex-direction: column;
        min-width: 0;
        min-height: 0;
        padding: 16px 20px 16px;
        overflow: hidden;
    }

    .detail-head {
        flex: none;
        max-height: 45%;
        overflow-y: auto;
    }

    .detail-head__row {
        display: flex;
        align-items: center;
        gap: 10px;
        font-size: 10.5px;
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

    .detail-head__actions {
        display: inline-flex;
        align-items: center;
        gap: 10px;
        margin-left: auto;
    }

    .diff-truncated {
        flex: none;
        height: 18px;
        padding: 0 7px;
        font-size: 9px;
    }

    .diff-tool {
        font-size: 9px;
        letter-spacing: 0.04em;
        text-transform: uppercase;
    }

    .range-bar {
        display: flex;
        flex-wrap: wrap;
        gap: 8px;
        align-items: center;
        margin: 10px 0;
        padding: 5px 6px 5px 8px;
        border: 1px solid var(--line);
        border-radius: var(--radius-sm);
        background: var(--bg);
    }

    .range-chip {
        flex: none;
        padding: 1px 7px;
        border-radius: var(--radius-pill);
        background: var(--accent-soft);
        color: var(--accent);
        font-size: 9.5px;
        font-weight: 650;
        text-transform: uppercase;
        letter-spacing: 0.04em;
    }

    .range-bar .mono {
        flex: 1;
        min-width: 0;
        font-size: 9.5px;
    }

    .range-bar .btn {
        flex: none;
    }

    .label-row {
        display: flex;
        flex-wrap: wrap;
        gap: 6px;
        align-items: center;
        margin: 0 0 12px;
    }

    .label-form {
        display: flex;
        flex: 1;
        gap: 6px;
        align-items: center;
        min-width: 0;
    }

    .label-form .input {
        flex: 1;
        height: 28px;
        font-size: 11px;
    }

    .label-chip {
        max-width: 100%;
        overflow: hidden;
        padding: 2px 8px;
        border: 1px solid transparent;
        border-radius: var(--radius-pill);
        background: var(--accent-soft);
        color: var(--accent);
        font-size: 10.5px;
        font-weight: 600;
        text-overflow: ellipsis;
        white-space: nowrap;
        cursor: pointer;
    }

    .label-chip:hover {
        border-color: var(--accent);
    }

    .label-add {
        padding-left: 0;
    }

    .label-error {
        width: 100%;
        margin: 2px 0 0;
    }

    .file-hint {
        margin: 12px 0 0;
        color: var(--faint);
        font-size: 9.5px;
    }

    .global-filter-note {
        display: flex;
        flex-wrap: wrap;
        gap: 6px;
        align-items: center;
        margin: 8px 0 0;
        color: var(--faint);
        font-size: 10px;
    }

    .global-filter-term {
        color: var(--accent);
        font-weight: 600;
    }

    .file-filter-empty {
        margin: 12px 0 0;
        font-size: 11px;
    }

    .snapshot-view {
        display: grid;
        flex: 1;
        grid-template-columns: minmax(420px, 640px) minmax(0, 1fr);
        gap: 16px;
        min-height: 0;
        align-items: stretch;
    }

    .snapshot-view--collapsed {
        grid-template-columns: minmax(0, 1fr);
    }

    .snapshot-view--collapsed .snapshot-files {
        display: none;
    }

    .snapshot-files,
    .snapshot-diff {
        min-width: 0;
        min-height: 0;
    }

    .snapshot-files {
        display: flex;
        flex-direction: column;
        overflow: hidden;
    }

    .snapshot-diff {
        display: flex;
        flex-direction: column;
        overflow: hidden;
    }

    .diff-bar {
        display: flex;
        flex: none;
        gap: 8px;
        align-items: center;
        margin: 0 0 4px;
        font-size: 10.5px;
    }

    .chevron-toggle {
        display: inline-flex;
    }

    .chevron-toggle--open {
        transform: rotate(180deg);
    }

    .detail-files {
        flex: 1;
        min-height: 0;
        margin: 12px 0;
        overflow-y: auto;
        scrollbar-gutter: stable;
        border: 1px solid var(--line);
        border-radius: var(--radius-sm);
    }

    .detail-file {
        display: flex;
        align-items: center;
        border-bottom: 1px solid var(--line);
    }

    .detail-file.active {
        background: var(--bg-active);
        box-shadow: inset 2px 0 var(--accent);
    }

    .detail-file__main {
        display: flex;
        flex: 1;
        gap: 8px;
        align-items: center;
        min-width: 0;
        padding: 4px 8px;
        border: 0;
        background: transparent;
        color: inherit;
        font-size: 12px;
        text-align: left;
        cursor: pointer;
    }

    .detail-file__main:hover {
        background: var(--bg-hover);
    }

    .detail-file__filter {
        flex: none;
        margin-right: 4px;
    }

    .detail-file__filter:hover {
        color: var(--accent);
    }

    .detail-file:last-child {
        border-bottom: 0;
    }

    .file-status {
        width: 18px;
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

    .file-status--R {
        color: var(--info);
    }

    .diff-scope {
        display: flex;
        flex: none;
        gap: 8px;
        align-items: center;
        margin: 14px 0 0;
        padding: 4px 6px 4px 8px;
        border: 1px solid var(--line);
        border-radius: var(--radius-sm);
        background: var(--bg);
        font-size: 12px;
    }

    .diff-scope__label {
        flex: 1;
        min-width: 0;
        color: var(--ink-2);
    }

    .diff-note {
        flex: none;
        margin-top: 6px;
    }

    .revert-notice {
        flex: none;
        margin: 8px 0 0;
    }

    .snapshot-diff .diff-scope {
        margin-top: 0;
    }

    @media (max-width: 860px) {
        .drawer {
            inset: 6px;
            max-width: none;
            border-radius: var(--radius-sm);
        }

        .drawer-body {
            grid-template-rows: minmax(180px, 40vh) minmax(0, 1fr);
            grid-template-columns: 1fr;
        }

        .timeline-pane {
            border-right: 0;
            border-bottom: 1px solid var(--line);
        }

        .snapshot-view {
            display: flex;
            flex-direction: column;
        }

        .snapshot-files {
            flex: none;
            max-height: 35%;
        }
    }
</style>
