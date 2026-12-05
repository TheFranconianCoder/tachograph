// Typed client for the project Git endpoints. Reads are project-scoped; the
// drawer never embeds a path in a URL.

export interface GitProject {
    id: string;
    name: string;
    commonDir: string;
    mainWorktree: string;
}

export interface GitBranch {
    name: string;
    ref: string;
    commit: string;
    subject: string;
    author: string;
    time: string;
    upstream?: string;
    upstreamGone?: boolean;
    ahead?: number;
    behind?: number;
    mainAhead?: number;
    worktreePath?: string;
    current?: boolean;
    main?: boolean;
    remote?: boolean;
}

export interface GitWorktreeState {
    path: string;
    branch: string;
    time?: string;
    dirty: boolean;
    modified: boolean;
    conflicts: string[];
    squash: boolean;
    merge: boolean;
    rebase: boolean;
    cherryPick: boolean;
}

export interface GitOperation {
    id: string;
    kind: string;
    project: string;
    worktree?: string;
    state: string;
    startedAt?: string;
    finishedAt?: string;
    checkpoint?: string;
    message?: string;
    output?: string;
    commit?: string;
    exitCode?: number;
    conflicts?: string[];
    removed?: string[];
    error?: string;
    branch?: string;
    upstream?: string;
    removedRefs?: string[];
    ahead?: number;
    behind?: number;
}

export interface GitOperationOutput {
    output: string;
    truncated: boolean;
}

export interface GitChangeFile {
    path: string;
    oldPath?: string;
    status: string;
    staged: boolean;
    unstaged: boolean;
    untracked: boolean;
}

export interface GitDiff {
    patch: string;
    diffTool: string;
    truncated: boolean;
}

export interface GitIgnoreOption {
    pattern: string;
    label: string;
    hint?: string;
}

export interface GitIgnorePreview {
    file: string;
    patterns: GitIgnoreOption[];
}

export interface GitSquashPreview {
    target: string;
    source: string;
    targetHead: string;
    sourceHead: string;
    commits: GitCommit[];
    ahead: number;
    behind: number;
    clean: boolean;
    unrelated: boolean;
    canFastForward: boolean;
    suggestedMessage?: string;
    truncated?: boolean;
}

export type GitMergeMode = 'squash' | 'merge' | 'ff-only';

export interface GitAmendPreview {
    path: string;
    branch: string;
    head: string;
    parent?: string;
    subject: string;
    message: string;
    staged: number;
    unstaged: number;
    published: boolean;
    signed: boolean;
    signingConfigured: boolean;
}

export interface GitCombinePreview {
    path: string;
    branch: string;
    head: string;
    parent: string;
    commits: GitCommit[];
    suggestedMessage?: string;
    clean: boolean;
    published: boolean;
}

export interface GitInventory {
    project: GitProject;
    remotes: string[];
    remoteUrls?: Record<string, string>;
    branches: GitBranch[];
    tags?: string[];
    worktrees: GitWorktreeState[];
    operations: GitOperation[];
}

export interface GraphCommit {
    hash: string;
    parents: string[];
    refs?: string[];
    subject: string;
    author: string;
    time: string;
    signature?: string;
    signer?: string;
    lane: number;
    parentLanes?: number[];
    occupied?: number[];
    deletable?: boolean;
}

export interface GitGraph {
    refs: string[];
    tags?: string[];
    commits: GraphCommit[];
    limit: number;
    skip: number;
    hasMore: boolean;
    compressed?: boolean;
}

export interface CompareRef {
    name: string;
    hash: string;
}

export interface GitCommit {
    hash: string;
    subject: string;
    author: string;
    time: string;
    signature?: string;
    signer?: string;
    refs?: string[];
}

export interface GitFile {
    path: string;
    oldPath?: string;
    status: string;
}

export interface GitCompare {
    base: CompareRef;
    head: CompareRef;
    mergeBase?: string;
    ahead: number;
    behind: number;
    mode: string;
    worktree?: boolean;
    unrelated?: boolean;
    commits: GitCommit[];
    files: GitFile[];
    file?: string;
    diff?: string;
    diffTool?: string;
    truncated?: boolean;
}

export interface GitSafety {
    gitignoreMissing: boolean;
    stagedBinary: string[];
}

export interface GitWorktreeDeletion {
    path: string;
    branch: string;
    main: boolean;
    dirty: boolean;
    conflicts: string[];
    base?: string;
    unmerged: number;
    reason?: string;
}

export interface GitBranchDeletion {
    branch: string;
    commit: string;
    worktreePath?: string;
    merged: boolean;
    base?: string;
    unmerged: number;
    reason?: string;
}

export interface GitPushCandidate {
    path: string;
    branch: string;
    action?: 'push' | 'publish';
    upstream?: string;
    remote?: string;
    dirty: boolean;
    detached: boolean;
    ahead?: number;
    behind?: number;
    eligible: boolean;
    reason?: string;
}

export interface GitPushAllPreview {
    remotes: string[];
    worktrees: GitPushCandidate[];
}

export type GitPatchLineKind = 'context' | 'add' | 'del' | 'nonewline';

export interface GitPatchLine {
    index: number;
    kind: GitPatchLineKind;
    text: string;
    oldLine?: number;
    newLine?: number;
}

export interface GitPatchHunk {
    index: number;
    header: string;
    oldStart: number;
    oldCount: number;
    newStart: number;
    newCount: number;
    lines: GitPatchLine[];
}

export interface GitFilePatch {
    file: string;
    staged: boolean;
    fingerprint: string;
    hunks: GitPatchHunk[];
    unsupported?: string;
}

export interface GitHunkSelection {
    hunk: number;
    lines: number[];
}

export interface GitCommitDetail {
    hash: string;
    parent?: string;
    time: string;
    kind: string;
    subject: string;
    body?: string;
    author?: string;
    signature?: string;
    signer?: string;
    signatureKey?: string;
    tags?: string[];
    files: GitFile[];
    file?: string;
    diff?: string;
    diffTool?: string;
    truncated?: boolean;
}

async function errorMessage(response: Response): Promise<string> {
    const payload = (await response.json().catch(() => null)) as { error?: string } | null;
    return payload?.error ?? `request failed with ${response.status}`;
}

async function getJSON<T>(path: string, params: Record<string, string | string[]>): Promise<T> {
    const search = new URLSearchParams();
    for (const [key, value] of Object.entries(params)) {
        if (Array.isArray(value)) {
            for (const item of value) search.append(key, item);
        } else {
            search.set(key, value);
        }
    }
    const response = await fetch(`${path}?${search}`, {
        headers: { accept: 'application/json' },
        cache: 'no-store',
    });
    if (!response.ok) throw new Error(await errorMessage(response));
    return (await response.json()) as T;
}

async function postJSON<T>(path: string, body: unknown): Promise<T> {
    const response = await fetch(path, {
        method: 'POST',
        headers: { accept: 'application/json', 'content-type': 'application/json' },
        body: JSON.stringify(body),
    });
    if (!response.ok) throw new Error(await errorMessage(response));
    return (await response.json()) as T;
}

export interface RefOption {
    value: string;
    label: string;
    hint?: string;
}

// Keep a raw commit hash visible when it is the current side of a comparison.
// Other current values (a branch not loaded yet) keep their full label.
// Commits are never listed as options; only the active one is added back so
// the selector does not fall back to its placeholder.
export function withSelectedRef(options: RefOption[], value: string): RefOption[] {
    if (!value || value === '@WORKTREE') return options;
    if (options.some(option => option.value === value)) return options;
    const hash = /^[0-9a-f]{7,40}$/i.test(value);
    return [{ value, label: hash ? value.slice(0, 8) : value, hint: hash ? 'commit' : undefined }, ...options];
}

export function fetchInventory(projectID: string): Promise<GitInventory> {
    return getJSON<GitInventory>('/api/v1/git', { project: projectID });
}

export function fetchGraph(projectID: string, limit = 200, skip = 0): Promise<GitGraph> {
    return getJSON<GitGraph>('/api/v1/git/graph', {
        project: projectID,
        limit: String(limit),
        skip: String(skip),
    });
}

export function fetchCompare(
    projectID: string,
    base: string,
    head: string,
    mode: 'feature' | 'both' = 'feature',
    files: string[] = [],
    theme = 'dark'
): Promise<GitCompare> {
    return getJSON<GitCompare>('/api/v1/git/compare', {
        project: projectID,
        base,
        head,
        mode,
        theme,
        file: files,
    });
}

export function fetchCommitDetail(
    projectID: string,
    hash: string,
    files: string[] = [],
    theme = 'dark'
): Promise<GitCommitDetail> {
    return getJSON<GitCommitDetail>('/api/v1/git/commit', {
        project: projectID,
        hash,
        theme,
        file: files,
    });
}

export function fetchChanges(worktree: string): Promise<GitChangeFile[]> {
    return getJSON<GitChangeFile[]>('/api/v1/git/changes', { path: worktree });
}

export function fetchGitSafety(worktree: string): Promise<GitSafety> {
    return getJSON<GitSafety>('/api/v1/git/safety', { path: worktree });
}

export function fetchChangeDiff(
    worktree: string,
    file: string,
    staged: boolean,
    theme = 'dark'
): Promise<GitDiff> {
    return getJSON<GitDiff>('/api/v1/git/diff', {
        path: worktree,
        file,
        staged: staged ? 'true' : 'false',
        theme,
    });
}

export function stageFiles(
    worktree: string,
    files: string[],
    all = false
): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/stage', {
        path: worktree,
        files,
        all,
    });
}

export function unstageFiles(
    worktree: string,
    files: string[],
    all = false
): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/unstage', {
        path: worktree,
        files,
        all,
    });
}

export function revertFile(
    worktree: string,
    file: string,
    oldPath: string,
    staged: boolean
): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/revert', {
        path: worktree,
        file,
        oldPath,
        staged,
    });
}

export function fetchIgnorePreview(
    worktree: string,
    file: string
): Promise<GitIgnorePreview> {
    return getJSON<GitIgnorePreview>('/api/v1/git/ignore', { path: worktree, file });
}

export function ignoreFile(
    worktree: string,
    file: string,
    pattern: string
): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/ignore', {
        path: worktree,
        file,
        pattern,
    });
}

export function commitChanges(
    worktree: string,
    message: string
): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/commit', {
        path: worktree,
        message,
    });
}

export function fetchAmendPreview(worktree: string): Promise<GitAmendPreview> {
    return getJSON<GitAmendPreview>('/api/v1/git/amend', { path: worktree });
}

export interface AmendCommitOptions {
    allowPublished?: boolean;
    sign?: boolean;
    expectedHead?: string;
}

export function amendCommit(
    worktree: string,
    message: string,
    options: AmendCommitOptions = {}
): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/amend', {
        path: worktree,
        message,
        allowPublished: options.allowPublished ?? false,
        sign: options.sign ?? false,
        expectedHead: options.expectedHead ?? '',
    });
}

export function fetchSquashPreview(worktree: string, source: string): Promise<GitSquashPreview> {
    return getJSON<GitSquashPreview>('/api/v1/git/squash', { path: worktree, source });
}

export function fetchMergePreview(worktree: string, source: string): Promise<GitSquashPreview> {
    return getJSON<GitSquashPreview>('/api/v1/git/merge', { path: worktree, source });
}

export function mergeBranch(
    worktree: string,
    source: string,
    mode: GitMergeMode,
    message: string,
    allowUnrelated = false
): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/merge', {
        path: worktree,
        source,
        mode,
        message,
        allowUnrelated,
    });
}

export function abortMerge(worktree: string): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/merge/abort', { path: worktree });
}

export function squashMerge(
    worktree: string,
    source: string,
    message: string,
    allowUnrelated = false
): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/squash', {
        path: worktree,
        source,
        message,
        allowUnrelated,
    });
}

export function abortSquash(worktree: string): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/squash/abort', {
        path: worktree,
    });
}

export function fetchCombinePreview(
    worktree: string,
    commits: string[]
): Promise<GitCombinePreview> {
    return getJSON<GitCombinePreview>('/api/v1/git/combine', {
        path: worktree,
        commit: commits,
    });
}

export function combineCommits(
    worktree: string,
    commits: string[],
    message: string,
    allowPublished = false
): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/combine', {
        path: worktree,
        commits,
        message,
        allowPublished,
    });
}

export function fetchRemote(
    worktree: string,
    prune?: boolean
): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/fetch', {
        path: worktree,
        ...(prune === undefined ? {} : { prune }),
    });
}

export function pullBranch(
    worktree: string,
    strategy: 'ff-only' = 'ff-only'
): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/pull', {
        path: worktree,
        strategy,
    });
}

export function pushBranch(
    worktree: string,
    publish = false,
    remote = ''
): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/push', {
        path: worktree,
        publish,
        remote,
    });
}

export function cancelGitOperation(id: string): Promise<{ cancelled: boolean }> {
    return postJSON<{ cancelled: boolean }>('/api/v1/git/operations/cancel', { id });
}

export function fetchGitOperationOutput(id: string): Promise<GitOperationOutput> {
    return getJSON<GitOperationOutput>('/api/v1/git/operations/output', { id });
}

export function createTag(
    worktree: string,
    name: string,
    ref: string,
    message: string,
    annotated: boolean,
    push: boolean,
    remote = ''
): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/tag', {
        path: worktree,
        name,
        ref,
        message,
        annotated,
        push,
        remote,
    });
}

export function pushTag(
    worktree: string,
    name: string,
    remote = ''
): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/tag/push', {
        path: worktree,
        name,
        remote,
    });
}

export function deleteTag(
    worktree: string,
    name: string,
    remote = ''
): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/tag/delete', {
        path: worktree,
        name,
        remote,
    });
}

export function deleteOrphanCommit(
    worktree: string,
    hash: string
): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/commit/delete', {
        path: worktree,
        hash,
    });
}

export function fetchWorktreeDeletion(worktree: string): Promise<GitWorktreeDeletion> {
    return getJSON<GitWorktreeDeletion>('/api/v1/git/worktree/delete', { path: worktree });
}

export function deleteWorktree(
    worktree: string,
    force: boolean
): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/worktree/delete', {
        path: worktree,
        force,
    });
}

export function fetchBranchDeletion(
    projectID: string,
    branch: string
): Promise<GitBranchDeletion> {
    return getJSON<GitBranchDeletion>('/api/v1/git/branch/delete', {
        project: projectID,
        branch,
    });
}

export function deleteBranch(
    projectID: string,
    branch: string,
    commit: string,
    force: boolean
): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/branch/delete', {
        project: projectID,
        branch,
        commit,
        force,
    });
}

export function fetchPushAllPreview(projectID: string): Promise<GitPushAllPreview> {
    return getJSON<GitPushAllPreview>('/api/v1/git/push-all', { project: projectID });
}

export function fetchFilePatch(
    worktree: string,
    file: string,
    staged: boolean
): Promise<GitFilePatch> {
    return getJSON<GitFilePatch>('/api/v1/git/patch', {
        path: worktree,
        file,
        staged: staged ? 'true' : 'false',
    });
}

export function applyFilePatch(
    worktree: string,
    file: string,
    staged: boolean,
    fingerprint: string,
    hunks: GitHunkSelection[]
): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/patch', {
        path: worktree,
        file,
        staged,
        fingerprint,
        hunks,
    });
}

export function pushAllWorktrees(
    projectID: string,
    paths: string[]
): Promise<{ operation: GitOperation }> {
    return postJSON<{ operation: GitOperation }>('/api/v1/git/push-all', {
        project: projectID,
        paths,
    });
}
