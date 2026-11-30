// Client-side routes. The Go server serves index.html for unknown paths
// without a file extension, so these URLs survive a reload and can be shared.

export type GitTab = 'changes' | 'history' | 'branches';

export type Route =
    | { name: 'home' }
    | {
          name: 'timeline';
          worktreeID: string;
          hash: string | null;
          from: string | null;
          files: string[];
          all: boolean;
          filter: string;
          detailFilter: string;
      }
    | {
          name: 'git';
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
          combine: string[];
      }
    | {
          name: 'compare';
          projectID: string;
          commit: string | null;
          base: string | null;
          head: string | null;
          files: string[];
          mode: 'feature' | 'both';
          from: string | null;
          filter: string;
          detailFilter: string;
          detailFile: string | null;
      };

const timelinePattern = /^\/timeline\/([0-9a-f]{6,40})(?:\/([0-9a-f]{7,40}))?\/?$/;
const gitPattern = /^\/git\/([0-9a-f]{12})\/?$/;
const comparePattern = /^\/compare\/([0-9a-f]{12})(?:\/([0-9a-f]{7,40}))?\/?$/;

export function parseRoute(pathname: string, search = ''): Route {
    const params = new URLSearchParams(search);

    const gitMatch = gitPattern.exec(pathname);
    if (gitMatch) {
        const tab = params.get('tab');
        const commit = params.get('commit');
        const worktree = params.get('worktree');
        const branch = params.get('branch');
        const base = params.get('base');
        const head = params.get('head');
        const headCommit = params.get('headCommit');
        const file = params.get('file');
        const detailFile = params.get('detailFile');
        const combine = params.getAll('combine').filter(Boolean);
        return {
            name: 'git',
            projectID: gitMatch[1],
            tab: tab === 'branches' || tab === 'changes' ? tab : 'history',
            commit: commit && commit.trim() ? commit.trim() : null,
            worktree: worktree && worktree.trim() ? worktree.trim() : null,
            branch: branch && branch.trim() ? branch.trim() : null,
            base: base && base.trim() ? base.trim() : null,
            head: head && head.trim() ? head.trim() : null,
            headCommit:
                headCommit && /^[0-9a-f]{7,40}$/i.test(headCommit.trim())
                    ? headCommit.trim()
                    : null,
            filter: params.get('filter')?.trim() ?? '',
            detailFilter: params.get('detailFilter')?.trim() ?? '',
            file: file && file.trim() ? file.trim() : null,
            staged: params.get('staged') === '1',
            detailFile: detailFile && detailFile.trim() ? detailFile.trim() : null,
            combineMode: params.get('combineMode') === '1',
            combine,
        };
    }

    const compareMatch = comparePattern.exec(pathname);
    if (compareMatch) {
        const projectID = compareMatch[1];
        const base = params.get('base');
        const head = params.get('head');
        const from = params.get('from');
        const detailFile = params.get('detailFile');
        const gitPrefix = `/git/${projectID}`;
        const files = params
            .getAll('file')
            .map(value => value.trim())
            .filter(Boolean);
        return {
            name: 'compare',
            projectID,
            commit: compareMatch[2] ?? null,
            base: base && base.trim() ? base.trim() : null,
            head: head && head.trim() ? head.trim() : null,
            files,
            mode: params.get('mode') === 'both' ? 'both' : 'feature',
            from: from === gitPrefix || from?.startsWith(`${gitPrefix}?`) ? from : null,
            filter: params.get('filter')?.trim() ?? '',
            detailFilter: params.get('detailFilter')?.trim() ?? '',
            detailFile: detailFile && detailFile.trim() ? detailFile.trim() : null,
        };
    }

    const timelineMatch = timelinePattern.exec(pathname);
    if (!timelineMatch) return { name: 'home' };
    const from = params.get('from');
    const files = params
        .getAll('file')
        .map(value => value.trim())
        .filter(Boolean);
    return {
        name: 'timeline',
        worktreeID: timelineMatch[1],
        hash: timelineMatch[2] ?? null,
        from: from && from.trim() ? from : null,
        files,
        all: params.get('all') === '1',
        filter: params.get('filter')?.trim() ?? '',
        detailFilter: params.get('detailFilter')?.trim() ?? '',
    };
}

export function timelineURL(
    worktreeID: string,
    hash?: string | null,
    files: string[] = [],
    from?: string | null,
    all = false,
    filter = '',
    detailFilter = ''
): string {
    const base = hash ? `/timeline/${worktreeID}/${hash}` : `/timeline/${worktreeID}`;
    const params = new URLSearchParams();
    if (from) params.set('from', from);
    if (all) params.set('all', '1');
    if (filter) params.set('filter', filter);
    if (detailFilter) params.set('detailFilter', detailFilter);
    for (const file of files) params.append('file', file);
    const query = params.toString();
    return query ? `${base}?${query}` : base;
}

export interface GitURLState {
    tab?: GitTab;
    commit?: string | null;
    worktree?: string | null;
    branch?: string | null;
    base?: string | null;
    head?: string | null;
    headCommit?: string | null;
    filter?: string;
    detailFilter?: string;
    file?: string | null;
    staged?: boolean;
    detailFile?: string | null;
    combineMode?: boolean;
    combine?: string[];
}

export function gitURL(projectID: string, state: GitURLState = {}): string {
    const tab = state.tab ?? 'history';
    const params = new URLSearchParams();
    if (tab !== 'history') params.set('tab', tab);
    if (state.commit) params.set('commit', state.commit);
    if (state.worktree) params.set('worktree', state.worktree);
    if (state.branch) params.set('branch', state.branch);
    if (state.base) params.set('base', state.base);
    if (state.head) params.set('head', state.head);
    if (state.headCommit) params.set('headCommit', state.headCommit);
    if (state.filter) params.set('filter', state.filter);
    if (state.detailFilter) params.set('detailFilter', state.detailFilter);
    if (state.file) params.set('file', state.file);
    if (state.staged) params.set('staged', '1');
    if (state.detailFile) params.set('detailFile', state.detailFile);
    if (state.combineMode) params.set('combineMode', '1');
    for (const hash of state.combine ?? []) params.append('combine', hash);
    const query = params.toString();
    const base = `/git/${projectID}`;
    return query ? `${base}?${query}` : base;
}

export interface CompareURLState {
    base?: string | null;
    head?: string | null;
    files?: string[];
    commit?: string | null;
    mode?: 'feature' | 'both';
    from?: string | null;
    filter?: string;
    detailFilter?: string;
    detailFile?: string | null;
}

export function compareURL(projectID: string, state: CompareURLState = {}): string {
    const base = state.commit ? `/compare/${projectID}/${state.commit}` : `/compare/${projectID}`;
    const params = new URLSearchParams();
    if (state.base) params.set('base', state.base);
    if (state.head) params.set('head', state.head);
    if (state.mode === 'both') params.set('mode', 'both');
    if (state.from) params.set('from', state.from);
    if (state.filter) params.set('filter', state.filter);
    if (state.detailFilter) params.set('detailFilter', state.detailFilter);
    if (state.detailFile) params.set('detailFile', state.detailFile);
    for (const file of state.files ?? []) params.append('file', file);
    const query = params.toString();
    return query ? `${base}?${query}` : base;
}

export function currentRoute(): Route {
    return parseRoute(window.location.pathname, window.location.search);
}

type Listener = (route: Route) => void;
const listeners = new Set<Listener>();

/** Subscribes to route changes and reports the current route immediately. */
export function startRouter(listener: Listener): () => void {
    listeners.add(listener);
    const handle = (): void => {
        listener(currentRoute());
    };
    window.addEventListener('popstate', handle);
    listener(currentRoute());
    return () => {
        listeners.delete(listener);
        window.removeEventListener('popstate', handle);
    };
}

/** Pushes or replaces a URL and notifies every subscriber. */
export function navigate(url: string, replace = false): void {
    if (window.location.pathname + window.location.search === url) return;
    if (replace) {
        window.history.replaceState(null, '', url);
    } else {
        window.history.pushState(null, '', url);
    }
    for (const listener of listeners) listener(currentRoute());
}
