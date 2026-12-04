import type { GitOperation } from './git';

export interface Worktree {
    id?: string;
    path: string;
    branch: string;
    head: string;
    historyRepo?: string;
    placeholder?: string;
    state: string;
    setup?: string;
    setupState?: string;
    error?: string;
    watcher?: string;
    lastSnapshot?: string;
    snapshots?: number;
    intervalMs?: number;
    watcherError?: string;
    dirty?: boolean;
    upstream?: string;
    ahead?: number;
    behind?: number;
    conflicts?: number;
    squash?: boolean;
    merge?: boolean;
    rebase?: boolean;
    cherryPick?: boolean;
    stats?: ChangeStats;
}

export interface Project {
    id?: string;
    name: string;
    commonDir: string;
    mainWorktree: string;
    remoteUrls?: Record<string, string>;
    historyRepo?: string;
    lastChange?: string;
    worktrees: Worktree[];
}

/** Compact worktree lookup that also covers projects hidden by Active only. */
export interface WorktreeRef {
    id?: string;
    path: string;
    project: string;
    branch: string;
    snapshots?: number;
}

export interface ChangeStats {
    files: number;
    added: number;
    deleted: number;
}

export interface Activity {
    id?: string;
    time: string;
    kind: string;
    path?: string;
    message?: string;
    hash?: string;
    stats?: ChangeStats;
}

export interface LifecycleCopyRule {
    path: string;
    optional?: boolean;
    overwrite?: boolean;
}

export interface LifecycleRunRule {
    command: string;
    onlyIf?: string;
    timeout?: string;
}

export interface WorktreeSetup {
    copy: LifecycleCopyRule[];
    run: LifecycleRunRule[];
}

export interface GitSettings {
    pull: string;
    merge: string;
    fetchPrune: boolean;
    allowUnrelatedHistories: boolean;
    graphLimit: number;
    timeout: string;
    outputLimit: number;
    outputPreviewLimit: number;
}

export interface Status {
    name: string;
    version: string;
    uptimeSeconds: number;
    recording: boolean;
    paused: boolean;
    watcherEngine?: string;
    diffTool?: string;
    worktreeSetup?: WorktreeSetup;
    worktreePatterns?: string[];
    autostart?: boolean;
    activeOnly: boolean;
    roots: string[];
    git?: GitSettings;
    projects: Project[];
    worktrees: WorktreeRef[];
    activity: Activity[];
    operations?: GitOperation[];
    scanning: boolean;
    lastScan?: string;
    scanError?: string;
}

export type ConnectionState = 'connecting' | 'live' | 'reconnecting' | 'offline';

/** One SSE frame; the server currently sends only full `status` snapshots. */
export interface ServerFrame {
    type: string;
    at?: string;
    data?: unknown;
}
