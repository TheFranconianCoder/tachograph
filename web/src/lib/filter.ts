export interface FilterablePath {
    path: string;
    oldPath?: string;
}

export interface HighlightPart {
    text: string;
    match: boolean;
}

function basename(path: string): string {
    const index = path.lastIndexOf('/');
    return index >= 0 ? path.slice(index + 1) : path;
}

/** Case-insensitive substring match on the full path or just the file name. */
export function matchesPathFilter(file: FilterablePath, query: string): boolean {
    const needle = query.trim().toLowerCase();
    if (!needle) return true;
    for (const path of [file.path, file.oldPath]) {
        if (!path) continue;
        if (path.toLowerCase().includes(needle)) return true;
        if (basename(path).toLowerCase().includes(needle)) return true;
    }
    return false;
}

/** Splits text into plain and matching parts for the filter highlight. */
export function highlightParts(text: string, query: string): HighlightPart[] {
    const needle = query.trim();
    if (!needle) return [{ text, match: false }];
    const lower = text.toLowerCase();
    const target = needle.toLowerCase();
    const parts: HighlightPart[] = [];
    let index = 0;
    while (index < text.length) {
        const found = lower.indexOf(target, index);
        if (found < 0) {
            parts.push({ text: text.slice(index), match: false });
            break;
        }
        if (found > index) parts.push({ text: text.slice(index, found), match: false });
        parts.push({ text: text.slice(found, found + target.length), match: true });
        index = found + target.length;
    }
    return parts.length > 0 ? parts : [{ text, match: false }];
}
