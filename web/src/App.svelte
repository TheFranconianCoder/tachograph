<script lang="ts">
    import { onMount } from 'svelte';
    import ActivityTable from './components/ActivityTable.svelte';
    import ProjectPanel from './components/ProjectPanel.svelte';
    import RecorderActionsCard from './components/RecorderActionsCard.svelte';
    import RootsCard from './components/RootsCard.svelte';
    import StatusCard from './components/StatusCard.svelte';
    import WorktreeSetupCard from './components/WorktreeSetupCard.svelte';
    import TimelineDrawer from './components/TimelineDrawer.svelte';
    import GitDrawer from './components/GitDrawer.svelte';
    import BranchCompareDrawer from './components/BranchCompareDrawer.svelte';
    import Topbar from './components/layout/Topbar.svelte';
    import ConfirmDialog from './components/ui/ConfirmDialog.svelte';
    import EmptyState from './components/ui/EmptyState.svelte';
    import Icon from './components/ui/Icon.svelte';
    import TooltipLayer from './components/ui/TooltipLayer.svelte';
    import { EventStream } from './lib/events/event-stream';
    import { relativeTime } from './lib/format';
    import { fetchRemote } from './lib/git';
    import { currentRoute, navigate, startRouter, timelineURL, gitURL, compareURL } from './lib/router';
    import { withMinimumSpin } from './lib/spin';
    import { claimAsPrimary, claimWindow, focusPrimaryWindow } from './lib/single-window';
    import { tooltip } from './lib/tooltip.svelte';
    import type { GitTab, GitURLState, Route } from './lib/router';
    import type { ConnectionState, Project, Status, Worktree } from './lib/types';

    let status = $state<Status | null>(null);
    let actionError = $state<string | null>(null);
    let rootInput = $state('');
    let patternInput = $state('');
    let filterQuery = $state('');
    let busy = $state(false);
    let copiedPath = $state<string | null>(null);
    let now = $state(Date.now());
    let connection = $state<ConnectionState>('connecting');
    let statusReceivedAt = $state(Date.now());
    let route = $state<Route>(currentRoute());
    let duplicateWindow = $state(false);
    let refreshingStatus = $state(false);
    let refreshingProjects = $state(false);
    let projectsError = $state<string | null>(null);

    const stream = new EventStream({
        url: '/api/v1/events',
        onFrame: frame => {
            if (frame.type !== 'status') return;
            status = frame.data as Status;
            statusReceivedAt = Date.now();
        },
        onState: state => {
            connection = state;
        },
    });

    onMount(() => {
        claimWindow(() => {
            duplicateWindow = true;
            window.close();
        });
        const stopRouter = startRouter(next => {
            route = next;
        });
        stream.start();
        const timer = window.setInterval(() => {
            now = Date.now();
        }, 5000);
        const wake = (): void => stream.wake();
        const visibility = (): void => {
            if (document.visibilityState === 'visible') stream.wake();
        };
        window.addEventListener('focus', wake);
        window.addEventListener('online', wake);
        document.addEventListener('visibilitychange', visibility);
        return () => {
            stopRouter();
            window.clearInterval(timer);
            window.removeEventListener('focus', wake);
            window.removeEventListener('online', wake);
            document.removeEventListener('visibilitychange', visibility);
            stream.stop();
        };
    });

    // A manual refresh reads the complete status document directly. If the read
    // fails, rebuilding the event stream asks for a fresh snapshot instead.
    async function readStatus(): Promise<void> {
        try {
            const response = await fetch('/api/v1/status', {
                headers: { accept: 'application/json' },
                cache: 'no-store',
            });
            if (!response.ok) {
                throw new Error(`status request failed with ${response.status}`);
            }
            status = (await response.json()) as Status;
            statusReceivedAt = Date.now();
        } catch {
            stream.restart();
        }
    }

    async function refreshStatus(): Promise<void> {
        if (refreshingStatus) return;
        refreshingStatus = true;
        try {
            await withMinimumSpin(readStatus());
        } finally {
            refreshingStatus = false;
        }
    }

    // The home refresh is the explicit remote reconciliation: it re-reads the
    // status document and starts one fetch per project that has a remote. The
    // fetch runs as a Git operation, so the project list updates when it ends.
    async function refreshProjects(): Promise<void> {
        if (refreshingProjects) return;
        refreshingProjects = true;
        projectsError = null;
        try {
            await withMinimumSpin(
                (async () => {
                    await readStatus();
                    const targets = projects.filter(
                        project =>
                            project.mainWorktree &&
                            project.remoteUrls &&
                            Object.keys(project.remoteUrls).length > 0
                    );
                    const failures: string[] = [];
                    await Promise.allSettled(
                        targets.map(async project => {
                            try {
                                await fetchRemote(project.mainWorktree);
                            } catch (cause) {
                                const message =
                                    cause instanceof Error
                                        ? cause.message
                                        : 'the fetch could not be started';
                                failures.push(`${project.name}: ${message}`);
                            }
                        })
                    );
                    projectsError = failures.length > 0 ? failures.join(' · ') : null;
                })()
            );
        } finally {
            refreshingProjects = false;
        }
    }

    const uptime = $derived.by(() => {
        if (!status) return '—';
        const elapsed = Math.max(0, Math.floor((now - statusReceivedAt) / 1000));
        const total = status.uptimeSeconds + elapsed;
        const hours = Math.floor(total / 3600);
        const minutes = Math.floor((total % 3600) / 60);
        const seconds = total % 60;
        if (hours > 0) return `${hours}h ${minutes}m`;
        if (minutes > 0) return `${minutes}m ${seconds}s`;
        return `${seconds}s`;
    });

    const connectionTitle = $derived.by(() => {
        switch (connection) {
            case 'live':
                return 'Live updates via SSE';
            case 'reconnecting':
                return 'Reconnecting to the local service';
            case 'offline':
                return 'Browser offline';
            default:
                return 'Connecting to the local service';
        }
    });

    const roots = $derived(status?.roots ?? []);
    const projects = $derived(status?.projects ?? []);
    // The worktree index also covers projects hidden by Active only, so
    // activity rows keep their project and branch labels.
    const worktrees = $derived(status?.worktrees ?? []);
    const activities = $derived(status?.activity ?? []);
    const activeOnly = $derived(status?.activeOnly ?? false);
    const worktreeCount = $derived(projects.reduce((sum, project) => sum + project.worktrees.length, 0));
    const totalSnapshots = $derived(
        projects.reduce(
            (total, project) =>
                total + project.worktrees.reduce((sum, worktree) => sum + (worktree.snapshots ?? 0), 0),
            0
        )
    );

    const lastSnapshotAt = $derived.by(() => {
        const times = projects
            .flatMap(project => project.worktrees.map(worktree => worktree.lastSnapshot))
            .filter((value): value is string => Boolean(value))
            .sort();
        return times.length === 0 ? '' : times[times.length - 1];
    });
    const lastScanAt = $derived(status?.lastScan ?? '');

    // The API already orders projects and worktrees by newest snapshot; the
    // filter only narrows the list and keeps that order.
    const timelineTarget = $derived.by((): { worktree: Worktree; project: Project | null } | null => {
        if (route.name !== 'timeline') return null;
        const worktreeID = route.worktreeID;
        for (const project of projects) {
            for (const worktree of project.worktrees) {
                if (worktree.id === worktreeID) {
                    return { worktree, project };
                }
            }
        }
        // Active only may hide the project from the list, but its activity
        // rows still open the timeline through the unfiltered worktree index.
        const ref = worktrees.find(worktree => worktree.id === worktreeID);
        if (!ref) return null;
        return {
            worktree: {
                id: ref.id,
                path: ref.path,
                branch: ref.branch,
                head: '',
                state: 'ready',
                snapshots: ref.snapshots,
            },
            project: null,
        };
    });
    const timelineWorktree = $derived(timelineTarget?.worktree ?? null);
    const timelineProject = $derived(timelineTarget?.project?.name ?? '');

    const worktreeIDs = $derived.by(() => {
        const ids = new Map<string, string>();
        for (const worktree of worktrees) {
            if (worktree.id) ids.set(worktree.path, worktree.id);
        }
        return ids;
    });

    const worktreeProjects = $derived.by(() => {
        const names = new Map<string, string>();
        for (const worktree of worktrees) {
            names.set(worktree.path, worktree.project);
        }
        return names;
    });

    const worktreeBranches = $derived.by(() => {
        const branches = new Map<string, string>();
        for (const worktree of worktrees) {
            branches.set(worktree.path, worktree.branch);
        }
        return branches;
    });

    function openTimeline(worktree: Worktree): void {
        if (!worktree.id) return;
        navigate(timelineURL(worktree.id));
    }

    function openActivityTimeline(path: string): void {
        const id = worktreeIDs.get(path);
        if (id) navigate(timelineURL(id));
    }

    function selectSnapshot(hash: string | null): void {
        if (route.name !== 'timeline') return;
        navigate(
            timelineURL(route.worktreeID, hash, [], null, false, route.filter, route.detailFilter)
        );
    }

    function selectRange(from: string, to: string): void {
        if (route.name !== 'timeline') return;
        navigate(
            timelineURL(route.worktreeID, to, [], from, false, route.filter, route.detailFilter)
        );
    }

    function toggleAll(): void {
        if (route.name !== 'timeline') return;
        navigate(
            timelineURL(
                route.worktreeID,
                null,
                [],
                null,
                !route.all,
                route.filter,
                route.detailFilter
            )
        );
    }

    function selectFiles(files: string[]): void {
        if (route.name !== 'timeline' || (!route.hash && !route.all)) return;
        navigate(
            timelineURL(
                route.worktreeID,
                route.hash,
                files,
                route.from,
                route.all,
                route.filter,
                route.detailFilter
            )
        );
    }

    function selectTimelineFilter(filter: string): void {
        if (route.name !== 'timeline') return;
        navigate(
            timelineURL(
                route.worktreeID,
                route.hash,
                route.files,
                route.from,
                route.all,
                filter,
                route.detailFilter
            ),
            true
        );
    }

    function selectTimelineDetailFilter(detailFilter: string): void {
        if (route.name !== 'timeline') return;
        navigate(
            timelineURL(
                route.worktreeID,
                route.hash,
                route.files,
                route.from,
                route.all,
                route.filter,
                detailFilter
            ),
            true
        );
    }

    function closeTimeline(): void {
        navigate('/', true);
    }

    function openGit(project: Project): void {
        if (!project.id) return;
        navigate(gitURL(project.id));
    }

    function openGitChanges(project: Project, worktree: Worktree): void {
        if (!project.id) return;
        navigate(gitURL(project.id, { tab: 'changes', worktree: worktree.path }));
    }

    function openTimelineChanges(): void {
        const target = timelineTarget;
        if (!target?.project?.id) return;
        openGitChanges(target.project, target.worktree);
    }

    function openGitSync(project: Project, worktree: Worktree): void {
        if (!project.id) return;
        navigate(gitURL(project.id, { tab: 'branches', worktree: worktree.path }));
    }

    function openGitBranch(project: Project, branch: string): void {
        if (!project.id || !branch || branch === 'detached') return;
        navigate(gitURL(project.id, { tab: 'branches', branch }));
    }

    function openWorktreeChanges(path: string): void {
        if (route.name !== 'git') return;
        navigate(gitURL(route.projectID, { tab: 'changes', worktree: path }));
    }

    function closeOverlay(): void {
        navigate('/', true);
    }

    function backFromCompare(): void {
        if (route.name !== 'compare') return;
        if (route.from) {
            navigate(route.from, true);
            return;
        }
        // A reloaded or shared Compare link has no prior drawer state; rebuild
        // the History view from both commit sides when they are hashes.
        const base = commitRef(route.base);
        const head = commitRef(route.head);
        if (base || head) {
            navigate(
                gitURL(route.projectID, {
                    tab: 'history',
                    commit: base ?? head,
                    headCommit: base && head && base !== head ? head : null,
                }),
                true
            );
            return;
        }
        navigate(gitURL(route.projectID, { tab: 'branches' }), true);
    }

    function commitRef(value: string | null): string | null {
        if (!value) return null;
        return /^[0-9a-f]{7,40}$/i.test(value) ? value : null;
    }

    function gitState(overrides: Partial<GitURLState> = {}): GitURLState {
        if (route.name !== 'git') return overrides;
        return {
            tab: route.tab,
            commit: route.commit,
            worktree: route.worktree,
            branch: route.branch,
            base: route.base,
            head: route.head,
            headCommit: route.headCommit,
            filter: route.filter,
            detailFilter: route.detailFilter,
            file: route.file,
            staged: route.staged,
            detailFile: route.detailFile,
            combineMode: route.combineMode,
            combine: route.combine,
            ...overrides,
        };
    }

    function selectGitTab(tab: GitTab): void {
        if (route.name !== 'git') return;
        navigate(gitURL(route.projectID, gitState({ tab })));
    }

    function selectGitBranch(branch: string): void {
        if (route.name !== 'git') return;
        navigate(gitURL(route.projectID, gitState({ tab: 'branches', branch })));
    }

    function forgetGitWorktree(path: string, replacement: string | null = null): void {
        if (route.name !== 'git' || route.worktree !== path) return;
        // A merge cleanup hands over the worktree that received the merge;
        // otherwise the view falls back to the project's default checkout
        // instead of keeping a dead path in the URL.
        navigate(
            gitURL(
                route.projectID,
                gitState({ worktree: replacement, file: null, staged: false })
            ),
            true
        );
    }

    function selectGitCommit(hash: string | null): void {
        if (route.name !== 'git') return;
        navigate(
            gitURL(
                route.projectID,
                gitState({ commit: hash, headCommit: null, detailFile: null, combineMode: false, combine: [] })
            )
        );
    }

    function selectGitCompareRefs(base: string, head: string): void {
        if (route.name !== 'git') return;
        navigate(gitURL(route.projectID, gitState({ base, head })), true);
    }

    function selectGitHeadCommit(hash: string | null): void {
        if (route.name !== 'git') return;
        navigate(gitURL(route.projectID, gitState({ headCommit: hash })), true);
    }

    function selectGitFilter(filter: string): void {
        if (route.name !== 'git') return;
        navigate(gitURL(route.projectID, gitState({ filter })), true);
    }

    function selectGitDetailFilter(detailFilter: string): void {
        if (route.name !== 'git') return;
        navigate(gitURL(route.projectID, gitState({ detailFilter })), true);
    }

    function selectGitFile(file: string | null, staged: boolean, replace = false): void {
        if (route.name !== 'git') return;
        navigate(gitURL(route.projectID, gitState({ file, staged: Boolean(file && staged) })), replace);
    }

    function selectGitDetailFile(detailFile: string | null): void {
        if (route.name !== 'git') return;
        navigate(gitURL(route.projectID, gitState({ detailFile })));
    }

    function selectGitCombineMode(enabled: boolean): void {
        if (route.name !== 'git') return;
        navigate(gitURL(route.projectID, gitState({ combineMode: enabled, combine: [] })));
    }

    function selectGitCombineSelection(combine: string[]): void {
        if (route.name !== 'git') return;
        navigate(gitURL(route.projectID, gitState({ combine })));
    }

    function openCompare(base: string, head: string, mode: 'feature' | 'both' = 'feature'): void {
        if (route.name !== 'git' && route.name !== 'compare') return;
        const from = route.name === 'git' ? gitURL(route.projectID, gitState()) : route.from;
        navigate(
            compareURL(route.projectID, {
                base,
                head,
                mode: route.name === 'compare' ? route.mode : mode,
                from,
            })
        );
    }

    function changeCompare(state: {
        base?: string | null;
        head?: string | null;
        files?: string[];
        commit?: string | null;
        mode?: 'feature' | 'both';
        filter?: string;
        detailFilter?: string;
        detailFile?: string | null;
    }): void {
        if (route.name !== 'compare') return;
        const contextChanged =
            state.base !== undefined ||
            state.head !== undefined ||
            state.files !== undefined ||
            state.commit !== undefined ||
            state.mode !== undefined;
        const filterOnly =
            (state.filter !== undefined || state.detailFilter !== undefined) &&
            !contextChanged &&
            state.detailFile === undefined;
        navigate(
            compareURL(route.projectID, {
                base: state.base !== undefined ? state.base : route.base,
                head: state.head !== undefined ? state.head : route.head,
                files: state.files !== undefined ? state.files : route.files,
                commit: state.commit !== undefined ? state.commit : route.commit,
                mode: state.mode !== undefined ? state.mode : route.mode,
                from: route.from,
                filter: state.filter !== undefined ? state.filter : route.filter,
                detailFilter:
                    state.detailFilter !== undefined ? state.detailFilter : route.detailFilter,
                detailFile:
                    state.detailFile !== undefined
                        ? state.detailFile
                        : contextChanged
                          ? null
                          : route.detailFile,
            }),
            filterOnly
        );
    }

    const filteredProjects = $derived.by(() => {
        const query = filterQuery.trim().toLowerCase();
        if (!query) return projects;
        return projects.filter(project => {
            const haystack = [
                project.name,
                project.commonDir,
                project.mainWorktree,
                ...project.worktrees.flatMap(worktree => [
                    worktree.path,
                    worktree.branch,
                    worktree.state,
                    worktree.watcher ?? '',
                    worktree.setup ?? '',
                    worktree.dirty ? 'dirty' : '',
                ]),
            ]
                .join(' ')
                .toLowerCase();
            return haystack.includes(query);
        });
    });

    async function request(path: string, options: RequestInit = {}): Promise<void> {
        const response = await fetch(path, {
            headers: { 'content-type': 'application/json', accept: 'application/json' },
            ...options,
        });
        if (!response.ok) {
            const payload = (await response.json().catch(() => null)) as { error?: string } | null;
            throw new Error(payload?.error ?? `request failed with ${response.status}`);
        }
    }

    async function addRoot(): Promise<void> {
        const path = rootInput.trim();
        if (!path || busy) return;
        busy = true;
        actionError = null;
        try {
            await request('/api/v1/roots', { method: 'POST', body: JSON.stringify({ path }) });
            rootInput = '';
        } catch (cause) {
            actionError = cause instanceof Error ? cause.message : 'could not add root';
        } finally {
            busy = false;
        }
    }

    async function removeRoot(path: string): Promise<void> {
        if (busy) return;
        busy = true;
        actionError = null;
        try {
            await request('/api/v1/roots', { method: 'DELETE', body: JSON.stringify({ path }) });
        } catch (cause) {
            actionError = cause instanceof Error ? cause.message : 'could not remove root';
        } finally {
            busy = false;
        }
    }

    async function addPattern(): Promise<void> {
        const pattern = patternInput.trim();
        if (!pattern || busy) return;
        busy = true;
        actionError = null;
        try {
            await request('/api/v1/patterns', {
                method: 'POST',
                body: JSON.stringify({ pattern }),
            });
            patternInput = '';
        } catch (cause) {
            actionError = cause instanceof Error ? cause.message : 'could not add the pattern';
        } finally {
            busy = false;
        }
    }

    async function removePattern(pattern: string): Promise<void> {
        if (busy) return;
        busy = true;
        actionError = null;
        try {
            await request('/api/v1/patterns', {
                method: 'DELETE',
                body: JSON.stringify({ pattern }),
            });
        } catch (cause) {
            actionError = cause instanceof Error ? cause.message : 'could not remove the pattern';
        } finally {
            busy = false;
        }
    }

    async function scanNow(): Promise<void> {
        if (busy) return;
        busy = true;
        actionError = null;
        try {
            await request('/api/v1/scan', { method: 'POST' });
        } catch (cause) {
            actionError = cause instanceof Error ? cause.message : 'could not start scan';
        } finally {
            busy = false;
        }
    }

    async function toggleAutostart(enabled: boolean): Promise<void> {
        if (busy) return;
        busy = true;
        actionError = null;
        try {
            await request('/api/v1/autostart', {
                method: 'PUT',
                body: JSON.stringify({ enabled }),
            });
        } catch (cause) {
            actionError =
                cause instanceof Error ? cause.message : 'could not change autostart';
        } finally {
            busy = false;
        }
    }

    async function toggleActiveOnly(): Promise<void> {
        if (busy) return;
        busy = true;
        actionError = null;
        try {
            await request('/api/v1/projects/active-only', {
                method: 'PUT',
                body: JSON.stringify({ enabled: !activeOnly }),
            });
        } catch (cause) {
            actionError =
                cause instanceof Error ? cause.message : 'could not change the project filter';
        } finally {
            busy = false;
        }
    }

    async function toggleRecording(): Promise<void> {
        if (busy) return;
        busy = true;
        actionError = null;
        try {
            const path = status?.paused
                ? '/api/v1/recording/resume'
                : '/api/v1/recording/pause';
            await request(path, { method: 'POST' });
        } catch (cause) {
            actionError =
                cause instanceof Error ? cause.message : 'could not change recording state';
        } finally {
            busy = false;
        }
    }

    async function saveWorktreeSetup(copy: string[], overwrite: boolean): Promise<void> {
        await request('/api/v1/lifecycle', {
            method: 'PUT',
            body: JSON.stringify({ copy, overwrite }),
        });
    }

    async function applyWorktreeSetup(): Promise<{
        worktrees: number;
        copied: number;
        errors: string[];
    }> {
        const response = await fetch('/api/v1/lifecycle/apply', {
            method: 'POST',
            headers: { accept: 'application/json' },
        });
        if (!response.ok) {
            const payload = (await response.json().catch(() => null)) as { error?: string } | null;
            throw new Error(payload?.error ?? `request failed with ${response.status}`);
        }
        return (await response.json()) as {
            worktrees: number;
            copied: number;
            errors: string[];
        };
    }

    async function copyPath(path: string): Promise<void> {
        try {
            if (!navigator.clipboard) throw new Error('clipboard is not available');
            await navigator.clipboard.writeText(path);
            copiedPath = path;
            window.setTimeout(() => {
                if (copiedPath === path) copiedPath = null;
            }, 1600);
        } catch (cause) {
            actionError = cause instanceof Error ? cause.message : 'could not copy path';
        }
    }
</script>

<div class="shell">
    <Topbar
        {connection}
        {connectionTitle}
        onRefresh={refreshStatus}
        refreshing={refreshingStatus}
    />

    <main class="page">
        <section class="page-head">
            <p class="eyebrow">Local history · Worktrees · Desktop</p>
            <h1>Tachograph</h1>
            <p class="sub">
                The local history recorder for every worktree. Recording is active: watchexec events
                trigger snapshots immediately, with adaptive polling as the fallback.
            </p>
        </section>

        <div class="content">
            <section class="grid">
                <StatusCard
                    {status}
                    {connection}
                    {connectionTitle}
                    {uptime}
                    {totalSnapshots}
                    {worktreeCount}
                    projectCount={projects.length}
                    rootsCount={roots.length}
                    {lastSnapshotAt}
                    {lastScanAt}
                    {now}
                />
                <div class="column-stack">
                    <RootsCard
                        {roots}
                        patterns={status?.worktreePatterns ?? []}
                        {busy}
                        scanning={status?.scanning ?? false}
                        bind:rootInput
                        bind:patternInput
                        {actionError}
                        scanError={status?.scanError ?? null}
                        onAdd={addRoot}
                        onRemove={removeRoot}
                        onAddPattern={addPattern}
                        onRemovePattern={removePattern}
                        onScan={scanNow}
                    />
                    <WorktreeSetupCard
                        setup={status?.worktreeSetup ?? null}
                        onSave={saveWorktreeSetup}
                        onApply={applyWorktreeSetup}
                    />
                    <RecorderActionsCard
                        {status}
                        {busy}
                        onToggleRecording={toggleRecording}
                        onToggleAutostart={toggleAutostart}
                    />
                </div>
            </section>

        <section class="section">
            <div class="section-head">
                <h2>Activity</h2>
                <span class="count">{activities.length} worktrees</span>
            </div>
            {#if activities.length === 0}
                <EmptyState
                    icon="clock"
                    title="No new recorder events since start."
                    text="Existing snapshots are shown in the project cards; new snapshots and errors appear here."
                />
            {:else}
                <ActivityTable
                    {activities}
                    {now}
                    {worktreeIDs}
                    {worktreeProjects}
                    {worktreeBranches}
                    onOpenTimeline={openActivityTimeline}
                />
            {/if}
        </section>

        <section class="section">
            <div class="list-head">
                <div class="head-row">
                    <h2>Projects</h2>
                    <span class="count">
                        {filteredProjects.length}{#if filterQuery} of {projects.length}{/if} · {worktreeCount} worktrees
                    </span>
                    <span class="spacer"></span>
                    <button
                        type="button"
                        class="btn btn--ghost btn--sm"
                        disabled={refreshingProjects}
                        aria-busy={refreshingProjects}
                        use:tooltip={'Reload the project list and fetch every configured remote'}
                        onclick={() => void refreshProjects()}
                    >
                        <Icon name="refresh" size={14} class={refreshingProjects ? 'spin' : ''} />
                        Refresh
                    </button>
                    <button
                        type="button"
                        class="btn btn--ghost btn--sm"
                        class:active={activeOnly}
                        aria-pressed={activeOnly}
                        disabled={busy}
                        use:tooltip={
                            'Show only projects with uncommitted changes, upstream differences, or linked worktrees'
                        }
                        onclick={toggleActiveOnly}
                    >
                        <Icon name="filter" size={14} />
                        Active only
                    </button>
                    {#if filterQuery}
                        <button
                            type="button"
                            class="btn btn--ghost btn--sm"
                            onclick={() => (filterQuery = '')}
                        >
                            <Icon name="close" size={14} />
                            Clear
                        </button>
                    {/if}
                </div>
                <div class="search-wrap">
                    <Icon name="search" size={15} />
                    <input
                        class="input input--search"
                        type="search"
                        placeholder="Filter by project, path, branch or state…"
                        bind:value={filterQuery}
                        aria-label="Filter projects"
                    />
                </div>
            </div>

            {#if projectsError}
                <p class="notice notice--error projects-error">{projectsError}</p>
            {/if}

            {#if projects.length === 0}
                {#if activeOnly}
                    <EmptyState
                        icon="filter"
                        title="No active projects."
                        text="No project has uncommitted changes, upstream differences, or linked worktrees."
                    />
                {:else}
                    <EmptyState
                        icon="layers"
                        title="No projects discovered yet."
                        text="Add a root above and run a scan. Tachograph looks for Git repositories and resolves every worktree with git worktree list."
                    />
                {/if}
            {:else if filteredProjects.length === 0}
                <EmptyState
                    icon="search"
                    title={`No projects match “${filterQuery.trim()}”.`}
                    text="The filter checks project name, paths, branches and states."
                />
            {:else}
                <div class="project-list">
                    {#each filteredProjects as project (project.commonDir || project.name)}
                        <ProjectPanel
                            {project}
                            {now}
                            {copiedPath}
                            {copyPath}
                            onOpenTimeline={openTimeline}
                            onOpenGit={openGit}
                            onOpenSync={openGitSync}
                            onOpenBranch={openGitBranch}
                            onOpenChanges={openGitChanges}
                        />
                    {/each}
                </div>
            {/if}
        </section>
        </div>
    </main>

    <footer class="footer">
        <span>Local-first</span>
        <span>127.0.0.1 only</span>
        <span>No telemetry</span>
    </footer>

    {#if duplicateWindow}
        <div
            class="single-window"
            role="alertdialog"
            aria-modal="true"
            aria-label="Tachograph is already open"
        >
            <div class="single-window__card">
                <p class="eyebrow">Single window</p>
                <h2>Tachograph is already open</h2>
                <p class="muted">
                    Only one UI window can be active. Focus the existing window, or close this tab
                    manually.
                </p>
                <div class="single-window__actions">
                    <button
                        type="button"
                        class="btn btn--primary btn--sm"
                        onclick={() => {
                            focusPrimaryWindow();
                            window.close();
                        }}
                    >
                        Focus existing window
                    </button>
                    <button
                        type="button"
                        class="btn btn--ghost btn--sm"
                        onclick={() => {
                            claimAsPrimary();
                            duplicateWindow = false;
                        }}
                    >
                        Use this window
                    </button>
                </div>
            </div>
        </div>
    {/if}

    {#if timelineWorktree}
        {#key timelineWorktree.path}
            <TimelineDrawer
                worktree={timelineWorktree}
                projectName={timelineProject}
                selectedHash={route.name === 'timeline' ? route.hash : null}
                selectedFrom={route.name === 'timeline' ? route.from : null}
                selectedFiles={route.name === 'timeline' ? route.files : []}
                all={route.name === 'timeline' ? route.all : false}
                filter={route.name === 'timeline' ? route.filter : ''}
                detailFilter={route.name === 'timeline' ? route.detailFilter : ''}
                onSelect={selectSnapshot}
                onSelectRange={selectRange}
                onToggleAll={toggleAll}
                onSelectFiles={selectFiles}
                onSetFilter={selectTimelineFilter}
                onSetDetailFilter={selectTimelineDetailFilter}
                onOpenChanges={timelineTarget?.project?.id ? openTimelineChanges : undefined}
                onClose={closeTimeline}
            />
        {/key}
    {:else if route.name === 'timeline' && status}
        <div class="route-notice" role="alert">
            <h2>Worktree not found</h2>
            <p class="muted">
                This timeline link points to a worktree that is no longer known. It may have been
                removed or renamed.
            </p>
            <button type="button" class="btn btn--secondary btn--sm" onclick={closeTimeline}>
                Back to the overview
            </button>
        </div>
    {/if}

    {#if route.name === 'git'}
        <GitDrawer
            projectID={route.projectID}
            tab={route.tab}
            commit={route.commit}
            worktree={route.worktree}
            branch={route.branch}
            base={route.base}
            head={route.head}
            headCommit={route.headCommit}
            filter={route.filter}
            detailFilter={route.detailFilter}
            file={route.file}
            staged={route.staged}
            detailFile={route.detailFile}
            combineMode={route.combineMode}
            combineSelection={route.combine}
            operations={status?.operations ?? []}
            graphLimit={status?.git?.graphLimit ?? 200}
            allowUnrelatedHistories={status?.git?.allowUnrelatedHistories ?? false}
            {now}
            onClose={closeOverlay}
            onTab={selectGitTab}
            onSelectBranch={selectGitBranch}
            onSelectCommit={selectGitCommit}
            onSelectCompareRefs={selectGitCompareRefs}
            onSelectHeadCommit={selectGitHeadCommit}
            onSelectFilter={selectGitFilter}
            onSelectDetailFilter={selectGitDetailFilter}
            onSelectFile={selectGitFile}
            onSelectDetailFile={selectGitDetailFile}
            onSetCombineMode={selectGitCombineMode}
            onSetCombineSelection={selectGitCombineSelection}
            onCompare={openCompare}
            onOpenWorktreeChanges={openWorktreeChanges}
            onWorktreeRemoved={forgetGitWorktree}
        />
    {:else if route.name === 'compare'}
        <BranchCompareDrawer
            projectID={route.projectID}
            commit={route.commit}
            base={route.base}
            head={route.head}
            files={route.files}
            mode={route.mode}
            filter={route.filter}
            detailFilter={route.detailFilter}
            detailFile={route.detailFile}
            {now}
            onClose={closeOverlay}
            onBack={backFromCompare}
            onChange={changeCompare}
        />
    {/if}
</div>

<ConfirmDialog />
<TooltipLayer />

<style>
    .projects-error {
        margin: 0 0 12px;
    }

    .single-window {
        position: fixed;
        inset: 0;
        z-index: 60;
        display: grid;
        place-items: center;
        padding: 20px;
        background: rgb(0 0 0 / 55%);
    }

    .single-window__card {
        width: min(420px, 100%);
        padding: 18px 20px;
        border: 1px solid var(--line);
        border-radius: var(--radius);
        background: var(--bg-elevated);
        box-shadow: var(--shadow-2);
    }

    .single-window__card h2 {
        margin: 4px 0 6px;
        font-size: 16px;
        font-weight: 650;
    }

    .single-window__card p {
        margin: 0 0 14px;
        font-size: 12.5px;
        line-height: 1.55;
    }

    .single-window__actions {
        display: flex;
        flex-wrap: wrap;
        gap: 8px;
        justify-content: flex-end;
    }
</style>
