<script lang="ts">
    import { onMount } from 'svelte';
    import { Events, Window as WailsWindow } from '@wailsio/runtime';
    import ProjectPanel from './components/ProjectPanel.svelte';
    import RecorderActionsCard from './components/RecorderActionsCard.svelte';
    import RootsCard from './components/RootsCard.svelte';
    import StatusCard from './components/StatusCard.svelte';
    import WorktreeSetupCard from './components/WorktreeSetupCard.svelte';
    import TimelineDrawer from './components/TimelineDrawer.svelte';
    import GitDrawer from './components/GitDrawer.svelte';
    import BranchCompareDrawer from './components/BranchCompareDrawer.svelte';
    import SettingsDialog from './components/SettingsDialog.svelte';
    import {
        Alert,
        AppLayout,
        Button,
        EmptyState,
        Icon,
        PageHeader,
        SearchInput,
        Spinner,
        ToastHost,
        Tooltip,
        toast,
    } from 'tool-roll';
    import ConfirmDialog from './components/ui/ConfirmDialog.svelte';
    import TooltipLayer from './components/ui/TooltipLayer.svelte';
    import { apiCall, errorText } from './lib/api';
    import { fetchRemote } from './lib/git';
    import {
        isTerminalOperation,
        operationExcerpt,
        operationKindLabel,
    } from './lib/operation';
    import { currentRoute, navigate, startRouter, timelineURL, gitURL, compareURL } from './lib/router';
    import type { GitOperation } from './lib/git';
    import { withMinimumSpin } from './lib/spin';
    import { rememberTheme, theme, type ThemeMode } from './lib/theme.svelte';
    import type { GitTab, GitURLState, Route } from './lib/router';
    import type { ConnectionState, Project, Status, Worktree } from './lib/types';

    type HistoryDirection = 'back' | 'forward';

    const MOUSE_BACK_EVENT = 'wails:mouse-back';
    const MOUSE_FORWARD_EVENT = 'wails:mouse-forward';

    function historyDirection(button: number): HistoryDirection | null {
        if (button === 3 || button === 8) return 'back';
        if (button === 4 || button === 9) return 'forward';
        return null;
    }

    let status = $state<Status | null>(null);
    let actionError = $state<string | null>(null);
    let rootInput = $state('');
    let patternInput = $state('');
    let filterQuery = $state('');
    let busyAction = $state('');
    const busy = $derived(busyAction !== '');
    let copiedPath = $state<string | null>(null);
    let now = $state(Date.now());
    let connection = $state<ConnectionState>('connecting');
    let loading = $state(true);
    let bootError = $state('');
    let statusReceivedAt = $state(Date.now());
    let route = $state<Route>(currentRoute());
    let settingsOpen = $state(false);
    let maximized = $state(false);
    let themeMode = $state<ThemeMode>(theme.mode);
    let refreshingStatus = $state(false);
    let refreshingProjects = $state(false);
    let projectsError = $state<string | null>(null);
    let activating = $state<Record<string, boolean>>({});

    onMount(() => {
        const stopRouter = startRouter(next => {
            route = next;
        });
        const cancelStatus = Events.On('tachograph:status', event => {
            status = event.data as Status;
            statusReceivedAt = Date.now();
            connection = 'live';
        });
        const cancelMouseBack = Events.On(MOUSE_BACK_EVENT, () => {
            navigateHistory('back');
        });
        const cancelMouseForward = Events.On(MOUSE_FORWARD_EVENT, () => {
            navigateHistory('forward');
        });
        const cancelMaximise = Events.On(Events.Types.Common.WindowMaximise, () => {
            maximized = true;
        });
        const cancelUnmaximise = Events.On(Events.Types.Common.WindowUnMaximise, () => {
            maximized = false;
        });
        const cancelRestore = Events.On(Events.Types.Common.WindowRestore, () => {
            maximized = false;
        });
        const cancelFullscreen = Events.On(Events.Types.Common.WindowFullscreen, () => {
            maximized = true;
        });
        const cancelUnfullscreen = Events.On(Events.Types.Common.WindowUnFullscreen, () => {
            maximized = false;
        });
        void WailsWindow.IsMaximised()
            .then(value => {
                maximized = value;
            })
            .catch(() => {
                maximized = false;
            });
        void loadBootstrap();
        window.addEventListener('mousedown', handleHistoryMouseDown, true);
        window.addEventListener('mouseup', handleHistoryMouseUp, true);
        window.addEventListener('auxclick', handleHistoryAuxClick, true);
        const timer = window.setInterval(() => {
            now = Date.now();
        }, 5000);
        return () => {
            stopRouter();
            cancelStatus();
            cancelMouseBack();
            cancelMouseForward();
            cancelMaximise();
            cancelUnmaximise();
            cancelRestore();
            cancelFullscreen();
            cancelUnfullscreen();
            window.removeEventListener('mousedown', handleHistoryMouseDown, true);
            window.removeEventListener('mouseup', handleHistoryMouseUp, true);
            window.removeEventListener('auxclick', handleHistoryAuxClick, true);
            window.clearInterval(timer);
        };
    });

    // The first read gates the shell so a newly opened GUI shows a small
    // loading state instead of an empty status card while the service answers.
    async function loadBootstrap(): Promise<void> {
        loading = true;
        bootError = '';
        try {
            status = await apiCall<Status>('GET', '/api/v1/status');
            statusReceivedAt = Date.now();
            connection = 'live';
        } catch (cause) {
            connection = 'offline';
            bootError = errorText(cause);
        } finally {
            loading = false;
        }
    }

    // A manual refresh reads the complete status document through Wails.
    async function readStatus(): Promise<void> {
        try {
            status = await apiCall<Status>('GET', '/api/v1/status');
            statusReceivedAt = Date.now();
            connection = 'live';
        } catch {
            connection = 'offline';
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

    // Manually waking a project's watcher also triggers an immediate snapshot
    // attempt for every worktree in it; unchanged worktrees are a no-op.
    async function activateProject(worktree: Worktree): Promise<void> {
        const path = worktree.path;
        if (!path || activating[path]) return;
        activating = { ...activating, [path]: true };
        projectsError = null;
        try {
            await request('/api/v1/worktrees/activate', {
                method: 'POST',
                body: JSON.stringify({ path }),
            });
        } catch (cause) {
            const message = cause instanceof Error ? cause.message : 'could not start watching';
            projectsError = `${worktree.path}: ${message}`;
        } finally {
            const next = { ...activating };
            delete next[path];
            activating = next;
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
                return 'Live updates via Wails events';
            case 'reconnecting':
                return 'Reconnecting to the desktop service';
            case 'offline':
                return 'Desktop service unavailable';
            default:
                return 'Connecting to the desktop service';
        }
    });

    function handleThemeChange(mode: ThemeMode): void {
        rememberTheme(mode);
    }

    function changeTheme(mode: ThemeMode): void {
        themeMode = mode;
        rememberTheme(mode);
    }

    const roots = $derived(status?.roots ?? []);
    const projects = $derived(status?.projects ?? []);
    const runningByProject = $derived.by(() => {
        const running = new Map<string, GitOperation>();
        for (const operation of status?.operations ?? []) {
            if (!isTerminalOperation(operation)) running.set(operation.project, operation);
        }
        return running;
    });

    const quietSuccessKinds = new Set([
        'stage',
        'unstage',
        'revert',
        'partial-stage',
        'partial-unstage',
        'fetch',
    ]);
    const seenTerminalOperations = new Set<string>();
    let operationWatchReady = false;

    function notifyFinishedOperation(operation: GitOperation): void {
        const label = operationKindLabel(operation.kind);
        if (operation.state === 'succeeded') {
            if (!quietSuccessKinds.has(operation.kind)) {
                toast(`${label} finished`, 'success');
            }
            return;
        }
        const detail = operationExcerpt(operation, 1, 160);
        const message = detail
            ? `${label} ${operation.state}: ${detail}`
            : `${label} ${operation.state}`;
        toast(message, operation.state === 'failed' ? 'danger' : 'warning');
    }

    $effect(() => {
        const operations = status?.operations ?? [];
        if (!operationWatchReady) {
            for (const operation of operations) {
                if (isTerminalOperation(operation)) seenTerminalOperations.add(operation.id);
            }
            if (status) operationWatchReady = true;
            return;
        }
        for (const operation of operations) {
            if (!isTerminalOperation(operation) || seenTerminalOperations.has(operation.id)) {
                continue;
            }
            seenTerminalOperations.add(operation.id);
            notifyFinishedOperation(operation);
        }
    });
    // The worktree index also covers projects hidden by Active only, so a
    // timeline deep link can still resolve them.
    const worktrees = $derived(status?.worktrees ?? []);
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
        // Active only may hide the project from the list, but a deep link still
        // opens the timeline through the unfiltered worktree index.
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

    function openTimeline(worktree: Worktree): void {
        if (!worktree.id) return;
        navigate(timelineURL(worktree.id));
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
        const method = options.method ?? 'GET';
        const body =
            typeof options.body === 'string' && options.body.trim() !== ''
                ? JSON.parse(options.body)
                : undefined;
        await apiCall(method, path, body);
    }

    async function addRoot(): Promise<void> {
        const path = rootInput.trim();
        if (!path || busy) return;
        busyAction = 'root-add';
        actionError = null;
        try {
            await request('/api/v1/roots', { method: 'POST', body: JSON.stringify({ path }) });
            rootInput = '';
        } catch (cause) {
            actionError = cause instanceof Error ? cause.message : 'could not add root';
        } finally {
            busyAction = '';
        }
    }

    async function removeRoot(path: string): Promise<void> {
        if (busy) return;
        busyAction = 'root-remove';
        actionError = null;
        try {
            await request('/api/v1/roots', { method: 'DELETE', body: JSON.stringify({ path }) });
        } catch (cause) {
            actionError = cause instanceof Error ? cause.message : 'could not remove root';
        } finally {
            busyAction = '';
        }
    }

    async function addPattern(): Promise<void> {
        const pattern = patternInput.trim();
        if (!pattern || busy) return;
        busyAction = 'pattern-add';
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
            busyAction = '';
        }
    }

    async function removePattern(pattern: string): Promise<void> {
        if (busy) return;
        busyAction = 'pattern-remove';
        actionError = null;
        try {
            await request('/api/v1/patterns', {
                method: 'DELETE',
                body: JSON.stringify({ pattern }),
            });
        } catch (cause) {
            actionError = cause instanceof Error ? cause.message : 'could not remove the pattern';
        } finally {
            busyAction = '';
        }
    }

    async function scanNow(): Promise<void> {
        if (busy) return;
        busyAction = 'scan';
        actionError = null;
        try {
            await request('/api/v1/scan', { method: 'POST' });
        } catch (cause) {
            actionError = cause instanceof Error ? cause.message : 'could not start scan';
        } finally {
            busyAction = '';
        }
    }

    async function toggleAutostart(enabled: boolean): Promise<void> {
        if (busy) return;
        busyAction = 'autostart';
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
            busyAction = '';
        }
    }

    async function toggleActiveOnly(): Promise<void> {
        if (busy) return;
        busyAction = 'active-only';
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
            busyAction = '';
        }
    }

    async function toggleRecording(): Promise<void> {
        if (busy) return;
        busyAction = 'recording';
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
            busyAction = '';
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
        return apiCall('POST', '/api/v1/lifecycle/apply');
    }

    function minimizeWindow(): void {
        void WailsWindow.Minimise().catch(() => {});
    }

    function navigateHistory(direction: HistoryDirection): void {
        if (direction === 'back') window.history.back();
        else window.history.forward();
    }

    function preventHistoryButton(event: MouseEvent): boolean {
        if (!historyDirection(event.button)) return false;
        event.preventDefault();
        event.stopPropagation();
        return true;
    }

    function handleHistoryMouseDown(event: MouseEvent): void {
        preventHistoryButton(event);
    }

    function handleHistoryMouseUp(event: MouseEvent): void {
        const direction = historyDirection(event.button);
        if (!direction) return;
        event.preventDefault();
        event.stopPropagation();
        navigateHistory(direction);
    }

    function handleHistoryAuxClick(event: MouseEvent): void {
        preventHistoryButton(event);
    }

    function toggleMaximizeWindow(): void {
        void WailsWindow.ToggleMaximise().catch(() => {});
    }

    function closeWindow(): void {
        void WailsWindow.Close().catch(() => {});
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

{#if loading}
    <div class="boot-state">
        <div class="boot-state__card">
            <div class="boot-state__row">
                <Spinner size={20} label="Loading Tachograph" />
                <span class="muted">Loading Tachograph…</span>
            </div>
        </div>
    </div>
{:else if bootError && !status}
    <div class="boot-state">
        <div class="boot-state__card boot-state__stack">
            <Alert tone="danger" title="Tachograph could not start">
                {bootError}
            </Alert>
            <div class="boot-state__row boot-state__row--start">
                <Button variant="primary" onclick={() => void loadBootstrap()}>Retry</Button>
            </div>
        </div>
    </div>
{:else}
<AppLayout
    class={status?.update?.available ? 'app-layout--update' : ''}
    brandIcon="/icon.svg"
    brandName="Tachograph"
    brandSubline="Local history recorder"
    padding="md"
    bind:theme={themeMode}
    onsettings={() => (settingsOpen = true)}
    onthemechange={handleThemeChange}
    windowControls
    {maximized}
    onminimize={minimizeWindow}
    onmaximize={toggleMaximizeWindow}
    onclose={closeWindow}
>
    <div class="page">
        <PageHeader
            title="Overview"
            eyebrow="Local history · Worktrees · Desktop"
            description="The local history recorder for every worktree. Snapshots live in a separate Git history store, one timeline per worktree."
        >
            {#snippet actions()}
                <Tooltip text="Reload the status from the local service">
                    <Button
                        variant="ghost"
                        size="sm"
                        loading={refreshingStatus}
                        onclick={() => void refreshStatus()}
                    >
                        <Icon name="refresh" size={14} />
                        Refresh status
                    </Button>
                </Tooltip>
            {/snippet}
        </PageHeader>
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
                    {lastSnapshotAt}
                    {lastScanAt}
                    {now}
                />
                <div class="column-stack">
                    <RootsCard
                        {roots}
                        patterns={status?.worktreePatterns ?? []}
                        {busy}
                        addingRoot={busyAction === 'root-add'}
                        addingPattern={busyAction === 'pattern-add'}
                        scanning={(status?.scanning ?? false) || busyAction === 'scan'}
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
                        loading={busyAction === 'recording'}
                        onToggleRecording={toggleRecording}
                    />
                </div>
            </section>

        <section class="section">
            <div class="list-head">
                <div class="head-row">
                    <h2>Projects</h2>
                    <span class="count tr-mono">
                        {filteredProjects.length}{#if filterQuery} of {projects.length}{/if} · {worktreeCount} worktrees
                    </span>
                    <span class="spacer"></span>
                    <Tooltip text="Reload the project list and fetch every configured remote">
                        <Button
                            variant="ghost"
                            size="sm"
                            loading={refreshingProjects}
                            onclick={() => void refreshProjects()}
                        >
                            <Icon name="refresh" size={14} />
                            Refresh
                        </Button>
                    </Tooltip>
                    <Tooltip
                        text="Show only projects with uncommitted changes, upstream differences, or linked worktrees"
                    >
                        <Button
                            variant={activeOnly ? 'secondary' : 'ghost'}
                            size="sm"
                            loading={busyAction === 'active-only'}
                            disabled={busy}
                            onclick={toggleActiveOnly}
                        >
                            <Icon name="filter" size={14} />
                            Active only
                        </Button>
                    </Tooltip>
                </div>
                <SearchInput
                    bind:value={filterQuery}
                    placeholder="Filter by project, path, branch or state…"
                    ariaLabel="Filter projects"
                />
            </div>

            {#if projectsError}
                <div class="projects-error"><Alert tone="danger">{projectsError}</Alert></div>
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
                            {activating}
                            runningOperation={project.id ? runningByProject.get(project.id) ?? null : null}
                            onActivateWorktree={activateProject}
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
        </div>    </div>
</AppLayout>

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
        <div class="route-notice">
            <Alert tone="warning" title="Worktree not found">
                This timeline link points to a worktree that is no longer known. It may have been
                removed or renamed.
                <div class="route-notice__actions">
                    <Button variant="secondary" size="sm" onclick={closeTimeline}>
                        Back to the overview
                    </Button>
                </div>
            </Alert>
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

<SettingsDialog
    open={settingsOpen}
    {status}
    theme={themeMode}
    {now}
    autostartBusy={busyAction === 'autostart'}
    onThemeChange={changeTheme}
    onToggleAutostart={toggleAutostart}
    onRefreshStatus={readStatus}
    onClose={() => (settingsOpen = false)}
/>

<ConfirmDialog />
<TooltipLayer />
<ToastHost />
{/if}

<style>
    .boot-state {
        display: grid;
        height: 100vh;
        place-items: center;
        padding: 24px;
    }

    .boot-state__card {
        width: min(520px, 100%);
    }

    .boot-state__row {
        display: flex;
        align-items: center;
        justify-content: center;
        gap: 8px;
    }

    .boot-state__row--start {
        justify-content: flex-start;
    }

    .boot-state__stack {
        display: flex;
        flex-direction: column;
        gap: 12px;
    }

    .projects-error {
        margin: 0 0 12px;
    }

    .route-notice {
        padding: 20px;
    }

    .route-notice__actions {
        display: flex;
        margin-top: 10px;
    }
</style>
