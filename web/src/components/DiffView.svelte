<script lang="ts">
    import { parseAnsiLine } from '../lib/ansi';
    import type { AnsiToken } from '../lib/ansi';
    import { maxDiffLines } from '../lib/diff';

    interface Props {
        diff?: string;
        diffTool?: string;
        loading?: boolean;
        emptyText?: string;
        /** Changes when the selected file, commit or side changes. */
        resetKey?: string;
    }

    const {
        diff = '',
        diffTool = '',
        loading = false,
        emptyText = 'No textual diff.',
        resetKey = '',
    }: Props = $props();

    let pane: HTMLPreElement | undefined = $state();
    let lastResetKey: string | undefined;

    // A new selection starts at the top, even when two selections happen to
    // render the same patch. A refresh of the same selection keeps the scroll
    // position.
    $effect(() => {
        const key = resetKey;
        if (key === lastResetKey) return;
        lastResetKey = key;
        if (pane) pane.scrollTop = 0;
    });

    interface DiffRow {
        kind: '' | 'add' | 'del' | 'hunk';
        tokens: AnsiToken[];
    }

    function lineKind(line: string): DiffRow['kind'] {
        if (line.startsWith('@@')) return 'hunk';
        if (line.startsWith('+') && !line.startsWith('+++')) return 'add';
        if (line.startsWith('-') && !line.startsWith('---')) return 'del';
        return '';
    }

    const diffRows = $derived.by((): DiffRow[] => {
        const text = diff ?? '';
        if (!text) return [];
        let lines = text.split('\n');
        if (lines.length > maxDiffLines) lines = lines.slice(0, maxDiffLines);
        if (diffTool === 'difft' || diffTool === 'delta') {
            return lines.map(line => ({ kind: '', tokens: parseAnsiLine(line) }));
        }
        return lines.map(line => ({
            kind: lineKind(line),
            tokens: [{ text: line, className: '' }],
        }));
    });
</script>

{#if diff}
    <pre class="diff tr-selectable" aria-busy={loading} bind:this={pane}>{#each diffRows as row, index (index)}<span class={row.kind}>{#each row.tokens as token}<span class={token.className} style={token.style}>{token.text}</span>{/each}</span>{/each}</pre>
{:else}
    <p class="muted diff-note">{emptyText}</p>
{/if}

<style>
    .diff {
        flex: 1;
        min-height: 0;
        margin: 6px 0 0;
        padding: 12px;
        overflow: auto;
        scrollbar-gutter: stable;
        border: 1px solid var(--tr-line);
        border-radius: var(--tr-radius-sm);
        background: var(--tr-bg);
        color: var(--tr-ink-2);
        font-family: var(--tr-font-mono);
        font-size: 12px;
        line-height: 1.5;
    }

    .diff > span {
        display: block;
        white-space: pre;
    }

    .diff .add {
        color: var(--tr-success);
    }

    .diff .del {
        color: var(--tr-danger);
    }

    .diff .hunk {
        color: var(--tr-info);
    }

    .diff-note {
        flex: none;
        margin: 6px 0 0;
    }
</style>
