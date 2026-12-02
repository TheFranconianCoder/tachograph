// Commit message drafts survive navigation between views and worktrees.
// A draft belongs to one worktree and is only restored while that worktree
// still has the branch it was written for.

const STORAGE_KEY = 'tachograph-commit-drafts';
const MAX_DRAFTS = 50;

interface CommitDraft {
    branch: string;
    message: string;
}

type DraftMap = Record<string, CommitDraft>;

function read(): DraftMap {
    try {
        const raw = localStorage.getItem(STORAGE_KEY);
        if (!raw) return {};
        const value: unknown = JSON.parse(raw);
        if (!value || typeof value !== 'object' || Array.isArray(value)) return {};
        const drafts: DraftMap = {};
        for (const [path, entry] of Object.entries(value as Record<string, unknown>)) {
            if (!entry || typeof entry !== 'object') continue;
            const { branch, message } = entry as Partial<CommitDraft>;
            if (typeof branch !== 'string' || typeof message !== 'string') continue;
            if (message.trim() === '') continue;
            drafts[path] = { branch, message };
        }
        return drafts;
    } catch {
        return {};
    }
}

function write(drafts: DraftMap): void {
    try {
        localStorage.setItem(STORAGE_KEY, JSON.stringify(drafts));
    } catch {
        /* storage can be unavailable */
    }
}

/** Returns the stored draft for a worktree and branch, or an empty string. */
export function loadCommitDraft(worktree: string, branch: string): string {
    if (!worktree) return '';
    const draft = read()[worktree];
    if (!draft) return '';
    // A draft written before the branch was known is still good.
    if (draft.branch !== '' && draft.branch !== branch) return '';
    return draft.message;
}

/** Stores a non-empty draft and removes the entry when the message is cleared. */
export function saveCommitDraft(worktree: string, branch: string, message: string): void {
    if (!worktree) return;
    const drafts = read();
    if (message.trim() === '') {
        if (!(worktree in drafts)) return;
        delete drafts[worktree];
        write(drafts);
        return;
    }
    delete drafts[worktree];
    drafts[worktree] = { branch, message };
    const paths = Object.keys(drafts);
    for (const path of paths.slice(0, Math.max(0, paths.length - MAX_DRAFTS))) {
        delete drafts[path];
    }
    write(drafts);
}
