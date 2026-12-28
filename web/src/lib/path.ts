export type WidthMeasure = (text: string) => number;

const ELLIPSIS = '…';
const RENAME_SEPARATOR = ' → ';
const MIN_KEPT = 2;

function segmentValue(original: string, kept: number): string {
    if (kept >= original.length) return original;
    const left = Math.ceil(kept / 2);
    const right = Math.floor(kept / 2);
    const suffix = right > 0 ? original.slice(original.length - right) : '';
    return `${original.slice(0, left)}${ELLIPSIS}${suffix}`;
}

function nextKept(original: string, current: number): number | null {
    if (original.length <= 3) return null;
    if (current >= original.length) return original.length - 2;
    if (current > MIN_KEPT) return current - 1;
    return null;
}

function middleTruncate(text: string, maxWidth: number, measure: WidthMeasure): string {
    if (!text || measure(text) <= maxWidth) return text;
    if (text.length <= 3) return text;
    let kept = text.length;
    while (kept > 0) {
        const next = nextKept(text, kept);
        if (next === null) break;
        kept = next;
        const candidate = segmentValue(text, kept);
        if (measure(candidate) <= maxWidth) return candidate;
    }
    return segmentValue(text, Math.min(kept, MIN_KEPT));
}

function compactSinglePath(path: string, maxWidth: number, measure: WidthMeasure): string {
    if (!path) return path;
    if (maxWidth <= 0) return ELLIPSIS;
    if (measure(path) <= maxWidth) return path;
    const parts = path.split('/');
    const filename = parts[parts.length - 1];
    if (parts.length === 1) return middleTruncate(filename, maxWidth, measure);

    const filenameWidth = measure(filename);
    const slashWidth = measure('/');
    if (
        filenameWidth > maxWidth ||
        filenameWidth + slashWidth + measure(ELLIPSIS) > maxWidth
    ) {
        return middleTruncate(filename, maxWidth, measure);
    }

    const directories = parts.slice(0, -1).map(original => ({
        original,
        kept: original.length,
        value: original,
    }));
    const values = (): string[] => directories.map(segment => segment.value);
    const render = (segments: string[]): string => `${segments.join('/')}/${filename}`;
    const widthOf = (segments: string[]): number => measure(render(segments));

    while (widthOf(values()) > maxWidth) {
        let candidate = -1;
        let candidateWidth = -1;
        let candidateNext = 0;
        for (let index = 0; index < directories.length; index += 1) {
            const next = nextKept(directories[index].original, directories[index].kept);
            if (next === null) continue;
            const width = measure(directories[index].value);
            if (width > candidateWidth) {
                candidate = index;
                candidateWidth = width;
                candidateNext = next;
            }
        }
        if (candidate === -1) break;
        directories[candidate].kept = candidateNext;
        directories[candidate].value = segmentValue(
            directories[candidate].original,
            candidateNext
        );
    }

    const shortened = values();
    if (widthOf(shortened) <= maxWidth) return render(shortened);

    if (shortened.length > 2) {
        const compact = [...shortened];
        let ellipsisIndex = Math.floor(compact.length / 2);
        compact[ellipsisIndex] = ELLIPSIS;
        while (widthOf(compact) > maxWidth && compact.length > 3) {
            const removeIndex =
                ellipsisIndex > 1
                    ? ellipsisIndex - 1
                    : ellipsisIndex < compact.length - 2
                      ? ellipsisIndex + 1
                      : -1;
            if (removeIndex === -1) break;
            compact.splice(removeIndex, 1);
            if (removeIndex < ellipsisIndex) ellipsisIndex -= 1;
        }
        if (widthOf(compact) <= maxWidth) return render(compact);
    }
    if (shortened.length > 1) {
        const compact = [shortened[0], ELLIPSIS];
        if (widthOf(compact) <= maxWidth) return render(compact);
    }

    const prefix = `${ELLIPSIS}/`;
    if (measure(`${prefix}${filename}`) <= maxWidth) return `${prefix}${filename}`;
    const prefixWidth = measure(prefix);
    if (maxWidth > prefixWidth) {
        return `${prefix}${middleTruncate(filename, maxWidth - prefixWidth, measure)}`;
    }
    return middleTruncate(filename, maxWidth, measure);
}

/**
 * Compacts a path to fit a pixel width. The filename stays intact while it fits;
 * directory components are shortened from the middle so their first and last
 * characters remain. Rename arrows are compacted per side.
 */
export function compactPath(text: string, maxWidth: number, measure: WidthMeasure): string {
    if (!text || maxWidth <= 0) return text;
    if (measure(text) <= maxWidth) return text;
    if (text.includes(RENAME_SEPARATOR)) {
        const [left, right, ...rest] = text.split(RENAME_SEPARATOR);
        if (rest.length === 0) {
            const separatorWidth = measure(RENAME_SEPARATOR);
            const budget = Math.max(0, maxWidth - separatorWidth);
            const leftWidth = measure(left);
            const rightWidth = measure(right);
            const leftBudget = Math.min(
                leftWidth,
                Math.max(budget / 2, budget - rightWidth)
            );
            const compactLeft = compactSinglePath(left, leftBudget, measure);
            const compactRight = compactSinglePath(
                right,
                Math.max(0, budget - measure(compactLeft)),
                measure
            );
            return `${compactLeft}${RENAME_SEPARATOR}${compactRight}`;
        }
    }
    return compactSinglePath(text, maxWidth, measure);
}
