<script lang="ts">
    import { onMount } from 'svelte';
    import { Alert, Button, Chip, IconButton, Tooltip } from 'tool-roll';
    import DiffView from './DiffView.svelte';
    import Icon from './ui/Icon.svelte';
    import HighlightPath from './ui/HighlightPath.svelte';
    import PathFilter from './ui/PathFilter.svelte';
    import Select from './ui/Select.svelte';
    import { fetchCommitDetail, fetchCompare, fetchInventory, withSelectedRef } from '../lib/git';
    import type { GitCommitDetail, GitCompare, GitInventory } from '../lib/git';
    import { diffTruncated } from '../lib/diff';
    import { matchesPathFilter } from '../lib/filter';
    import { absoluteTime, relativeTime } from '../lib/format';
    import { signatureInfo } from '../lib/signature';
    import { copyText } from '../lib/clipboard';
    import { compareURL } from '../lib/router';
    import { forgeCompareLink } from '../lib/forge';
    import { withMinimumSpin } from '../lib/spin';
    import { resolvedTheme } from '../lib/theme.svelte';
    import { tooltipAttachment } from '../lib/tooltip.svelte';

    interface CompareState {
        base?: string | null;
        head?: string | null;
        files?: string[];
        commit?: string | null;
        mode?: 'feature' | 'both';
        filter?: string;
        detailFilter?: string;
        detailFile?: string | null;
    }

    interface Props {
        projectID: string;
        commit: string | null;
        base: string | null;
        head: string | null;
        files: string[];
        mode?: 'feature' | 'both';
        filter: string;
        detailFilter: string;
        detailFile: string | null;
        now: number;
        onClose: () => void;
        onBack: () => void;
        onChange: (state: CompareState) => void;
    }

    const {
        projectID,
        commit,
        base,
        head,
        files,
        mode: initialMode = 'feature',
        filter: routeFilter,
        detailFilter: routeDetailFilter,
        detailFile: routeDetailFile,
        now,
        onClose,
        onBack,
        onChange,
    }: Props = $props();

    let inventory = $state<GitInventory | null>(null);
    let compare = $state<GitCompare | null>(null);
    let error = $state<string | null>(null);
    let loading = $state(false);
    let mode = $state<'feature' | 'both'>('feature');
    let detail = $state<GitCommitDetail | null>(null);
    let detailError = $state<string | null>(null);
    let detailLoading = $state(false);
    let commitSidebarOpen = $state(true);
    let filesOpen = $state(true);
    let copiedLink = $state(false);
    let revision = $state(0);
    let refreshing = $state(false);

    const mainBranch = $derived(inventory?.branches.find(branch => branch.main)?.name ?? '');
    const defaultHead = $derived.by(() => {
        const current = inventory?.branches.find(branch => branch.current && !branch.main)?.name;
        if (current) return current;
        const local = inventory?.branches.find(branch => !branch.remote && !branch.main)?.name;
        return local ?? mainBranch;
    });
    const effectiveBase = $derived(base || mainBranch);
    const effectiveHead = $derived(head || defaultHead);
    const compareRefOptions = $derived([
        ...(inventory?.branches ?? []).map(branch => ({
            value: branch.name,
            label: branch.name,
            hint: branch.remote ? 'remote' : undefined,
        })),
        ...(inventory?.tags ?? []).map(tag => ({ value: tag, label: tag, hint: 'tag' })),
    ]);
    const compareBaseOptions = $derived(withSelectedRef(compareRefOptions, effectiveBase));
    const compareHeadOptions = $derived([
        ...withSelectedRef(compareRefOptions, effectiveHead),
        { value: '@WORKTREE', label: 'Working tree', hint: 'uncommitted' },
    ]);
    const selectedFile = $derived(files[0] ?? '');
    const detailFiles = $derived(
        (detail?.files ?? []).filter(file => matchesPathFilter(file, routeDetailFilter))
    );
    const compareFiles = $derived(
        (compare?.files ?? []).filter(file => matchesPathFilter(file, routeFilter))
    );
    const headBranch = $derived(
        inventory?.branches.find(branch => branch.name === effectiveHead && !branch.remote) ?? null
    );
    const forgeRemote = $derived.by(() => {
        const upstreamRemote = headBranch?.upstream?.split('/')[0];
        if (upstreamRemote) return upstreamRemote;
        const remotes = inventory?.remotes ?? [];
        if (remotes.includes('origin')) return 'origin';
        return remotes[0] ?? '';
    });
    const forgeLink = $derived(
        effectiveHead === '@WORKTREE' || !headBranch
            ? null
            : forgeCompareLink(
                  inventory?.remoteUrls?.[forgeRemote],
                  effectiveBase,
                  effectiveHead,
                  inventory?.remotes ?? []
              )
    );

    $effect(() => {
        mode = initialMode;
    });

    async function loadInventory(): Promise<void> {
        try {
            inventory = await fetchInventory(projectID);
        } catch (cause) {
            error = cause instanceof Error ? cause.message : 'could not load the project';
        }
    }

    // Refresh re-reads the project inventory and forces the active comparison
    // and commit detail to load again from the backend.
    async function refresh(): Promise<void> {
        if (refreshing) return;
        refreshing = true;
        try {
            await withMinimumSpin(
                (async () => {
                    revision++;
                    await loadInventory();
                })()
            );
        } finally {
            refreshing = false;
        }
    }

    onMount(() => {
        const previousOverflow = document.body.style.overflow;
        document.body.style.overflow = 'hidden';
        void loadInventory();
        return () => {
            document.body.style.overflow = previousOverflow;
        };
    });

    $effect(() => {
        const baseRef = effectiveBase;
        const headRef = effectiveHead;
        const compareMode = mode;
        const file = selectedFile;
        const appearance = resolvedTheme();
        revision;
        if (!baseRef || !headRef) return;
        loading = true;
        error = null;
        let cancelled = false;
        void (async () => {
            try {
                const result = await fetchCompare(projectID, baseRef, headRef, compareMode, file ? [file] : [], appearance);
                if (!cancelled) compare = result;
            } catch (cause) {
                if (!cancelled) error = cause instanceof Error ? cause.message : 'could not compare the refs';
            } finally {
                if (!cancelled) loading = false;
            }
        })();
        return () => {
            cancelled = true;
        };
    });

    $effect(() => {
        const hash = commit;
        const file = routeDetailFile;
        const appearance = resolvedTheme();
        revision;
        if (!hash) {
            detail = null;
            detailError = null;
            detailLoading = false;
            return;
        }
        detailLoading = true;
        detailError = null;
        let cancelled = false;
        void (async () => {
            try {
                const result = await fetchCommitDetail(projectID, hash, file ? [file] : [], appearance);
                if (!cancelled) detail = result;
            } catch (cause) {
                if (!cancelled) detailError = cause instanceof Error ? cause.message : 'could not load the commit';
            } finally {
                if (!cancelled) detailLoading = false;
            }
        })();
        return () => {
            cancelled = true;
        };
    });

    function setBase(value: string): void {
        onChange({ base: value, head: effectiveHead, files, commit: null, mode });
    }

    function setHead(value: string): void {
        onChange({ base: effectiveBase, head: value, files, commit: null, mode });
    }

    function selectFile(path: string): void {
        const next = selectedFile === path ? [] : [path];
        onChange({ base: effectiveBase, head: effectiveHead, files: next, commit, mode });
    }

    function selectCommit(hash: string): void {
        onChange({ base: effectiveBase, head: effectiveHead, files, commit: hash, mode });
    }

    function closeCommit(): void {
        onChange({ base: effectiveBase, head: effectiveHead, files, commit: null, mode });
    }

    function selectDetailFile(path: string): void {
        onChange({ detailFile: routeDetailFile === path ? null : path });
    }

    function switchMode(next: 'feature' | 'both'): void {
        mode = next;
        onChange({ base: effectiveBase, head: effectiveHead, files, commit, mode: next });
    }

    async function copyCompareLink(): Promise<void> {
        const url = `${window.location.origin}${compareURL(projectID, {
            base: effectiveBase,
            head: effectiveHead,
            files,
            commit,
            mode,
            filter: routeFilter,
            detailFilter: routeDetailFilter,
        })}`;
        if (!(await copyText(url))) return;
        copiedLink = true;
        window.setTimeout(() => (copiedLink = false), 1500);
    }
</script>

<svelte:window
    onkeydown={(event) => {
        if (event.key === 'Escape') onClose();
    }}
/>

<div class="drawer-backdrop" role="presentation" onclick={onClose}></div>

<div class="drawer" role="dialog" aria-modal="true" aria-label="Compare refs">
    <header class="drawer-head">
        <div class="drawer-heading">
            <Tooltip text="Back to the previous view">
                <span class="back-icon">
                    <IconButton
                        icon="chevron-right"
                        label="Back to the previous view"
                        onclick={onBack}
                    />
                </span>
            </Tooltip>
            <div class="drawer-title">
                <h2>Compare</h2>
                <p class="drawer-sub mono">
                    <span class="drawer-sub__name truncate">{inventory?.project.name ?? projectID}</span>
                    <span class="drawer-sub__sep" aria-hidden="true">·</span>
                    <span class="drawer-sub__path truncate">{inventory?.project.commonDir ?? projectID}</span>
                </p>
            </div>
        </div>
        <div class="header-compare">
            <div class="field">
                <span class="field-label">Base</span>
                <Select value={effectiveBase} options={compareBaseOptions} onchange={setBase} ariaLabel="Compare base" />
            </div>
            <div class="field">
                <span class="field-label">Head</span>
                <Select value={effectiveHead} options={compareHeadOptions} onchange={setHead} ariaLabel="Compare head" />
            </div>
            <div class="mode-switch" role="group" aria-label="Compare mode">
                <Button
                    variant="ghost"
                    size="sm"
                    class={mode === 'feature' ? 'active' : ''}
                    onclick={() => switchMode('feature')}
                >
                    Feature
                </Button>
                <Button
                    variant="ghost"
                    size="sm"
                    class={mode === 'both' ? 'active' : ''}
                    onclick={() => switchMode('both')}
                >
                    Both
                </Button>
            </div>
        </div>
        <div class="drawer-actions">
            <Tooltip text="Reload the comparison">
                <Button
                    variant="ghost"
                    size="sm"
                    class="icon-action"
                    loading={loading || detailLoading || refreshing}
                    ariaLabel="Refresh the comparison"
                    onclick={() => void refresh()}
                >
                    <Icon name="refresh" size={16} />
                </Button>
            </Tooltip>
            <Tooltip text={copiedLink ? 'Link copied' : 'Copy link to this comparison'}>
                <IconButton
                    icon={copiedLink ? 'check' : 'copy'}
                    label="Copy link to this comparison"
                    onclick={() => void copyCompareLink()}
                />
            </Tooltip>
            <IconButton icon="close" label="Close compare" onclick={onClose} />
        </div>
    </header>

    <div class="drawer-body">
        {#if error}
            <Alert tone="danger">{error}</Alert>
        {/if}

        {#if compare}
            <div class="summary">
                <Chip tone="accent">{compare.base.name} … {compare.worktree ? 'Working tree' : compare.head.name}</Chip>
                <Chip>ahead {compare.ahead}</Chip>
                <Chip>behind {compare.behind}</Chip>
                {#if compare.worktree}
                    <Chip tone="warning">working tree</Chip>
                {/if}
                {#if compare.mergeBase}
                    <span class="chip-wrap" {@attach tooltipAttachment(() => (compare?.mergeBase ?? ''))}>
                        <Chip mono>base {compare.mergeBase.slice(0, 8)}</Chip>
                    </span>
                {/if}
                {#if compare.unrelated}
                    <Chip tone="warning">unrelated histories</Chip>
                {/if}
                {#if compare.truncated}
                    <Chip tone="warning">truncated</Chip>
                {/if}
                {#if forgeLink}
                    <a
                        class="link-btn"
                        href={forgeLink.url}
                        target="_blank"
                        rel="noreferrer"
                        {@attach tooltipAttachment(() => (`Open on ${forgeLink.provider}`))}
                    >
                        <Icon name="pull-request" size={13} />
                        {forgeLink.label}
                    </a>
                {/if}
            </div>

            <div class="compare-grid">
                <section class="pane">
                    <div class="pane-head">
                        <span class="faint">{compare.commits.length} commits</span>
                    </div>
                    <div class="commit-list">
                        <button
                            type="button"
                            class={["commit-row commit-row--all", (!commit) && "active"]}
                            onclick={closeCommit}
                        >
                            <span class="mono faint">ALL</span>
                            <span class="truncate">Comparison · {compare.files.length} files</span>
                            <span class="faint commit-time">{compare.ahead}↑ {compare.behind}↓</span>
                        </button>
                        {#each compare.commits as item (item.hash)}
                            {const sig = $derived(signatureInfo(item.signature, item.signer))}
                            <button
                                type="button"
                                class={["commit-row", (commit === item.hash) && "active"]}
                                onclick={() => selectCommit(item.hash)}
                            >
                                <span class="commit-hash">
                                    <span class="mono faint">{item.hash.slice(0, 8)}</span>
                                    {#if sig}
                                        <span
                                            class={`sig sig--${sig.tone}`}
                                            role="img"
                                            aria-label={sig.title}
                                            {@attach tooltipAttachment(() => (sig.title))}
                                        >
                                            <Icon name="signature" size={11} />
                                        </span>
                                    {/if}
                                </span>
                                <span class="truncate">{item.subject}</span>
                                <span class="faint commit-time">{relativeTime(item.time, now)}</span>
                            </button>
                        {/each}
                    </div>
                    {#if compare.commits.length === 0}
                        <p class="muted pane-note">No unique commits.</p>
                    {/if}
                </section>

                <section class="pane diff-pane">
                    {#if commit}
                        {const detailSignature = $derived(detail
                            ? signatureInfo(detail.signature, detail.signer, detail.signatureKey)
                            : null)}
                        <div class={["commit-view", (!commitSidebarOpen) && "commit-view--collapsed"]}>
                            {#if commitSidebarOpen}
                                <aside class="commit-side">
                                    <header class="commit-detail-head">
                                        <h3>{detail?.subject ?? commit.slice(0, 8)}</h3>
                                        {#if detail}
                                            <p class="muted mono">
                                                {detail.author ?? ''} ·
                                                <span {@attach tooltipAttachment(() => (detail ? absoluteTime(detail.time) : ''))}>{relativeTime(detail.time, now)}</span>
                                                {#if detailSignature}
                                                    <span
                                                        class="sig-chip"
                                                        role="img"
                                                        aria-label={detailSignature.title}
                                                        {@attach tooltipAttachment(() => (detailSignature.title))}
                                                    >
                                                        <Chip
                                                            tone={detailSignature.tone === 'ok'
                                                                ? 'success'
                                                                : detailSignature.tone === 'warn'
                                                                  ? 'warning'
                                                                  : 'danger'}
                                                        >
                                                            <Icon name="signature" size={11} />
                                                            {detailSignature.label}
                                                        </Chip>
                                                    </span>
                                                {/if}
                                            </p>
                                        {/if}
                                    </header>
                                    {#if detail}
                                        {#if detail.body}
                                            <pre class="commit-body tr-selectable">{detail.body}</pre>
                                        {/if}
                                        {#if detail.files.length > 0}
                                            <PathFilter
                                                value={routeDetailFilter}
                                                onchange={(value) => onChange({ detailFilter: value })}
                                                shown={detailFiles.length}
                                                total={detail.files.length}
                                                placeholder="Filter files…"
                                                ariaLabel="Filter commit files"
                                            />
                                            {#if detailFiles.length > 0}
                                                <div class="file-list">
                                                    {#each detailFiles as file (file.path)}
                                                        <button
                                                            type="button"
                                                            class={["file-row", (routeDetailFile === file.path) && "active"]}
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
                                                <p class="muted file-filter-empty">
                                                    No files match “{routeDetailFilter.trim()}”.
                                                </p>
                                            {/if}
                                        {/if}
                                    {/if}
                                </aside>
                            {/if}

                            <div class="commit-diff">
                                <div class="pane-head">
                                    <button
                                        type="button"
                                        class="icon-toggle"
                                        aria-expanded={commitSidebarOpen}
                                        aria-label={commitSidebarOpen ? 'Hide commit details' : 'Show commit details'}
                                        {@attach tooltipAttachment(() => (commitSidebarOpen ? 'Hide the commit sidebar' : 'Show the commit sidebar'))}
                                        onclick={() => (commitSidebarOpen = !commitSidebarOpen)}
                                    >
                                        <span class={["chevron-toggle", (commitSidebarOpen) && "chevron-toggle--open"]}>
                                            <Icon name="chevron" size={14} />
                                        </span>
                                    </button>
                                    {#if !commitSidebarOpen}
                                        <span class="faint mono">commit {commit.slice(0, 8)}</span>
                                        {#if detail}
                                            <span class="truncate">{detail.subject}</span>
                                        {/if}
                                    {:else if routeDetailFile}
                                        <span class="mono truncate">{routeDetailFile}</span>
                                    {/if}
                                    {#if routeDetailFile}
                                        <Button variant="ghost" size="sm" onclick={() => selectDetailFile(routeDetailFile)}>
                                            All files
                                        </Button>
                                    {/if}
                                    <Button variant="ghost" size="sm" onclick={closeCommit}>
                                        Back to comparison
                                    </Button>
                                    <span class="diff-meta">
                                        {#if detail && diffTruncated(detail.diff, detail.truncated)}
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
                                        {#if detail?.diffTool}
                                            <span class="diff-tool mono faint">{detail.diffTool}</span>
                                        {/if}
                                    </span>
                                </div>
                                {#if detailLoading && !detail}
                                    <p class="muted pane-note">Loading commit…</p>
                                {:else if detailError}
                                    <Alert tone="danger">{detailError}</Alert>
                                {:else if detail}
                                    <div class="diff-selectable tr-selectable">
                                        <DiffView
                                            diff={detail.diff}
                                            diffTool={detail.diffTool}
                                            loading={detailLoading}
                                            emptyText={routeDetailFile ? 'No textual diff for this file.' : 'No textual diff.'}
                                            resetKey={`${commit ?? ''}:${routeDetailFile ?? ''}`}
                                        />
                                    </div>
                                {/if}
                            </div>
                        </div>
                    {:else}
                        <div class={["compare-view", (!filesOpen) && "compare-view--collapsed"]}>
                            <div class="file-column">
                                <div class="pane-head">
                                    <span class="faint">{compare.files.length} files</span>
                                    {#if selectedFile}
                                        <Button variant="ghost" size="sm" onclick={() => selectFile(selectedFile)}>
                                            All files
                                        </Button>
                                    {/if}
                                </div>
                                {#if compare.files.length > 0}
                                    <PathFilter
                                        value={routeFilter}
                                        onchange={(value) => onChange({ filter: value })}
                                        shown={compareFiles.length}
                                        total={compare.files.length}
                                        placeholder="Filter comparison files…"
                                        ariaLabel="Filter comparison files"
                                    />
                                    {#if compareFiles.length > 0}
                                        <div class="file-list">
                                            {#each compareFiles as file (file.path)}
                                                <button
                                                    type="button"
                                                    class={["file-row", (selectedFile === file.path) && "active"]}
                                                    onclick={() => selectFile(file.path)}
                                                >
                                                    <span class={`file-status file-status--${file.status}`}>{file.status}</span>
                                                    <HighlightPath
                                                        text={file.oldPath ? `${file.oldPath} → ${file.path}` : file.path}
                                                        query={routeFilter}
                                                    />
                                                </button>
                                            {/each}
                                        </div>
                                    {:else}
                                        <p class="muted file-filter-empty">
                                            No files match “{routeFilter.trim()}”.
                                        </p>
                                    {/if}
                                {/if}
                            </div>
                            <div class="diff-column">
                                <div class="pane-head">
                                    <button
                                        type="button"
                                        class="icon-toggle"
                                        aria-expanded={filesOpen}
                                        aria-label={filesOpen ? 'Hide the file list' : 'Show the file list'}
                                        {@attach tooltipAttachment(() => (filesOpen ? 'Hide the file list' : 'Show the file list'))}
                                        onclick={() => (filesOpen = !filesOpen)}
                                    >
                                        <span class={["chevron-toggle", (filesOpen) && "chevron-toggle--open"]}>
                                            <Icon name="chevron" size={14} />
                                        </span>
                                    </button>
                                    {#if selectedFile}
                                        <span class="faint">Diff</span>
                                        <span class="mono truncate">{selectedFile}</span>
                                    {:else}
                                        <span class="faint">Comparison diff</span>
                                    {/if}
                                    <span class="diff-meta">
                                        {#if diffTruncated(compare.diff, compare.truncated)}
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
                                        {#if compare.diffTool}
                                            <span class="diff-tool mono faint">{compare.diffTool}</span>
                                        {/if}
                                    </span>
                                </div>
                                <div class="diff-selectable tr-selectable">
                                    <DiffView
                                        diff={compare.diff}
                                        diffTool={compare.diffTool}
                                        loading={loading}
                                        emptyText={selectedFile ? 'No textual diff for this file.' : 'No differences.'}
                                        resetKey={`${effectiveBase}:${effectiveHead}:${mode}:${selectedFile}`}
                                    />
                                </div>
                            </div>
                        </div>
                    {/if}
                </section>
            </div>
        {:else if loading}
            <p class="muted">Comparing…</p>
        {/if}
    </div>
</div>

<style>
    .drawer-backdrop {
        position: fixed;
        inset: 0;
        z-index: 40;
        background: rgb(0 0 0 / 52%);
        backdrop-filter: blur(3px);
    }

    /* The backdrop covers the titlebar so it blurs with the page; the drawer
     * itself stays below the window controls overlay. */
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

    .drawer-heading {
        display: flex;
        grid-column: 1;
        gap: 10px;
        align-items: center;
        min-width: 0;
    }

    .drawer-actions {
        display: flex;
        grid-column: 3;
        gap: 8px;
        align-items: center;
        justify-self: end;
    }

    .drawer-actions :global(.tr-btn.icon-action) {
        width: 30px;
        height: 30px;
        padding: 0;
    }

    .back-icon {
        display: inline-flex;
    }

    .back-icon :global(svg) {
        transform: rotate(180deg);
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
        flex: 0 1 220px;
        grid-template-columns: 2.5rem minmax(0, 1fr);
        column-gap: 6px;
        align-items: center;
        width: 220px;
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

    .mode-switch {
        display: flex;
        gap: 2px;
    }

    .mode-switch :global(.tr-btn.active) {
        background: var(--tr-accent-soft);
        color: var(--tr-accent);
    }

    .drawer-body {
        display: flex;
        flex: 1;
        flex-direction: column;
        min-height: 0;
        padding: 12px 20px 16px;
        overflow: hidden;
    }

    .summary {
        display: flex;
        flex: none;
        flex-wrap: wrap;
        gap: 6px;
        margin-bottom: 10px;
    }

    .chip-wrap {
        display: inline-flex;
        flex: none;
        align-items: center;
    }

    .link-btn {
        display: inline-flex;
        align-items: center;
        gap: 6px;
        height: 27px;
        min-width: 0;
        max-width: 100%;
        padding: 0 9px;
        border: 0;
        border-radius: var(--tr-radius-sm);
        color: var(--tr-muted);
        font-size: 12px;
        font-weight: 520;
        white-space: nowrap;
        text-decoration: none;
        transition:
            background 0.14s var(--tr-ease),
            color 0.14s var(--tr-ease);
    }

    .link-btn:hover {
        background: var(--tr-bg-hover);
        color: var(--tr-ink);
    }

    .link-btn:focus-visible {
        outline: 2px solid var(--tr-accent);
        outline-offset: 2px;
    }

    .compare-grid {
        display: grid;
        flex: 1;
        grid-template-columns: minmax(240px, 320px) minmax(0, 1fr);
        gap: 18px;
        min-height: 0;
    }

    .commit-view,
    .compare-view {
        display: grid;
        flex: 1;
        grid-template-columns: minmax(420px, 640px) minmax(0, 1fr);
        gap: 18px;
        min-height: 0;
        align-items: stretch;
    }

    .commit-view--collapsed,
    .compare-view--collapsed {
        grid-template-columns: minmax(0, 1fr);
    }

    .compare-view--collapsed .file-column {
        display: none;
    }

    .diff-selectable {
        display: flex;
        flex: 1;
        flex-direction: column;
        min-height: 0;
    }

    .commit-side,
    .commit-diff,
    .file-column,
    .diff-column {
        min-width: 0;
        min-height: 0;
    }

    .commit-side,
    .commit-diff,
    .file-column,
    .diff-column {
        display: flex;
        flex-direction: column;
        overflow: hidden;
    }

    .diff-truncated {
        display: inline-flex;
        flex: none;
        align-items: center;
    }

    .diff-truncated :global(.tr-chip) {
        display: inline-flex;
        gap: 5px;
        align-items: center;
        height: 18px;
        padding: 0 7px;
        font-size: 9px;
    }

    .chevron-toggle {
        display: inline-flex;
    }

    .chevron-toggle--open {
        transform: rotate(180deg);
    }

    .icon-toggle {
        display: inline-flex;
        flex: none;
        align-items: center;
        justify-content: center;
        width: 22px;
        height: 22px;
        padding: 0;
        border: 0;
        border-radius: var(--tr-radius-sm);
        background: transparent;
        color: var(--tr-muted);
        transition:
            background 0.14s var(--tr-ease),
            color 0.14s var(--tr-ease);
    }

    .icon-toggle:hover {
        background: var(--tr-bg-hover);
        color: var(--tr-ink);
    }

    .icon-toggle:focus-visible {
        outline: 2px solid var(--tr-accent);
        outline-offset: 2px;
    }

    .commit-body {
        flex: none;
        max-width: 80ch;
        max-height: 34%;
        overflow: auto;
        margin: 0 0 10px;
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

    .pane {
        display: flex;
        flex-direction: column;
        min-width: 0;
        min-height: 0;
    }

    .pane-head {
        display: flex;
        flex: none;
        flex-wrap: wrap;
        gap: 8px;
        align-items: center;
        padding: 0 0 6px;
        font-size: 10.5px;
    }

    .pane-note {
        padding: 4px 0;
    }

    .file-filter-empty {
        padding: 6px 0;
        font-size: 11px;
    }

    .commit-list,
    .file-list {
        display: flex;
        flex: 1;
        flex-direction: column;
        min-height: 0;
        overflow-y: auto;
        scrollbar-gutter: stable;
        border: 1px solid var(--tr-line);
        border-radius: var(--tr-radius-sm);
    }

    .commit-row {
        display: grid;
        grid-template-columns: auto minmax(0, 1fr) auto;
        gap: 8px;
        align-items: center;
        padding: 4px 8px;
        border: 0;
        border-bottom: 1px solid var(--tr-line);
        background: transparent;
        color: inherit;
        font-size: 12px;
        text-align: left;
    }

    .commit-row:last-child,
    .file-row:last-child {
        border-bottom: 0;
    }

    .commit-row:hover,
    .file-row:hover {
        background: var(--tr-bg-hover);
    }

    .commit-time {
        font-size: 9.5px;
    }

    .commit-hash {
        display: inline-flex;
        gap: 4px;
        align-items: center;
    }

    .sig {
        display: inline-flex;
        align-items: center;
    }

    .sig--ok {
        color: var(--tr-success);
    }

    .sig--warn {
        color: var(--tr-warning);
    }

    .sig--bad {
        color: var(--tr-danger);
    }

    .sig-chip {
        display: inline-flex;
        align-items: center;
        margin-left: 6px;
        white-space: nowrap;
    }

    .sig-chip :global(.tr-chip) {
        display: inline-flex;
        gap: 3px;
        align-items: center;
        height: 18px;
        padding: 0 6px;
        font-family: var(--tr-font-sans);
        font-size: 9.5px;
        font-weight: 600;
    }

    .file-row {
        display: flex;
        gap: 8px;
        align-items: center;
        padding: 3px 8px;
        border: 0;
        border-bottom: 1px solid var(--tr-line);
        background: transparent;
        color: inherit;
        font-size: 12px;
        text-align: left;
    }

    .file-row.active {
        background: var(--tr-bg-active);
        box-shadow: inset 2px 0 var(--tr-accent);
    }

    .file-status {
        width: 16px;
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

    .diff-meta {
        display: inline-flex;
        flex: none;
        gap: 8px;
        align-items: center;
        margin-left: auto;
    }

    .diff-tool {
        font-size: 9px;
        letter-spacing: 0.04em;
        text-transform: uppercase;
    }

    .commit-row.active {
        background: var(--tr-bg-active);
        box-shadow: inset 2px 0 var(--tr-accent);
    }

    .commit-detail-head {
        flex: none;
        padding: 2px 0 8px;
    }

    .commit-detail-head h3 {
        margin: 2px 0 4px;
        font-size: 14px;
        font-weight: 600;
        line-height: 1.35;
        overflow-wrap: anywhere;
    }

    .commit-detail-head p {
        margin: 0 0 6px;
        font-size: 10.5px;
    }

    @media (max-width: 1280px) {
        .drawer-head {
            grid-template-areas:
                'title actions'
                'compare compare';
            grid-template-columns: minmax(0, 1fr) auto;
        }

        .drawer-heading {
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

    @media (max-width: 860px) {
        .drawer {
            inset: 6px;
            max-width: none;
            border-radius: var(--tr-radius-sm);
        }

        .compare-grid {
            grid-template-columns: 1fr;
            grid-template-rows: minmax(0, 35%) minmax(0, 1fr);
        }

        .commit-view {
            grid-template-columns: 1fr;
            grid-template-rows: minmax(0, 45%) minmax(0, 1fr);
        }

        .compare-view {
            grid-template-columns: 1fr;
            grid-template-rows: minmax(0, 40%) minmax(0, 1fr);
        }

        .commit-side {
            overflow-y: auto;
        }
    }
</style>
