import { apiCall } from './api';

export interface TimelineEntry {
    hash: string;
    time: string;
    kind: string;
    subject: string;
    branch?: string;
    head?: string;
    label?: string;
}

export interface TimelinePage {
    entries: TimelineEntry[];
    hasMore: boolean;
}

export interface SnapshotFile {
    path: string;
    oldPath?: string;
    status: string;
}

export interface SnapshotDetail {
    hash: string;
    parent?: string;
    time: string;
    kind: string;
    subject: string;
    label?: string;
    from?: string;
    count?: number;
    files: SnapshotFile[];
    file?: string;
    diff?: string;
    diffTool?: string;
    truncated?: boolean;
}

export async function fetchTimeline(
    path: string,
    limit = 50,
    offset = 0,
    file = ''
): Promise<TimelinePage> {
    const params = new URLSearchParams({
        path,
        limit: String(limit),
        offset: String(offset),
    });
    if (file) params.set('file', file);
    return apiCall<TimelinePage>('GET', `/api/v1/timeline?${params}`);
}

export async function fetchRange(
    path: string,
    from: string,
    to: string,
    files: string[] = [],
    theme = 'dark'
): Promise<SnapshotDetail> {
    const params = new URLSearchParams({ path, from, to, theme });
    for (const file of files) params.append('file', file);
    return apiCall<SnapshotDetail>('GET', `/api/v1/range?${params}`);
}

export async function fetchWorktreeDiff(
    path: string,
    files: string[] = [],
    theme = 'dark'
): Promise<SnapshotDetail> {
    const params = new URLSearchParams({ path, theme });
    for (const file of files) params.append('file', file);
    return apiCall<SnapshotDetail>('GET', `/api/v1/worktree-diff?${params}`);
}

export async function fetchSnapshot(
    path: string,
    hash: string,
    files: string[] = [],
    theme = 'dark'
): Promise<SnapshotDetail> {
    const params = new URLSearchParams({ path, hash, theme });
    for (const file of files) params.append('file', file);
    return apiCall<SnapshotDetail>('GET', `/api/v1/snapshot?${params}`);
}

export interface RevertResult {
    restored: string[];
    deleted: string[];
    unchanged: string[];
    skipped: string[];
}

export async function revertSnapshots(
    path: string,
    from: string,
    to: string,
    files: string[] = []
): Promise<RevertResult> {
    return apiCall<RevertResult>('POST', '/api/v1/revert', { path, from, to, files });
}

export async function setSnapshotLabel(
    path: string,
    hash: string,
    label: string
): Promise<string> {
    const payload = await apiCall<{ label?: string }>('PUT', '/api/v1/snapshot/label', {
        path,
        hash,
        label,
    });
    return payload.label ?? '';
}
