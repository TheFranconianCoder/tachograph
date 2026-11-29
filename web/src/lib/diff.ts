/** The diff renderer bounds one view to this many lines. */
export const maxDiffLines = 3000;

/** True when the server or the client line bound truncated the patch. */
export function diffTruncated(diff: string | undefined, truncated: boolean | undefined): boolean {
    if (truncated) return true;
    return (diff ?? '').split('\n').length > maxDiffLines;
}
