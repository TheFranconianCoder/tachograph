<script lang="ts">
    import { relativeTime } from '../lib/format';
    import { signatureInfo } from '../lib/signature';
    import { tooltip } from '../lib/tooltip.svelte';
    import Icon from './ui/Icon.svelte';
    import type { GraphCommit } from '../lib/git';

    interface Props {
        commits: GraphCommit[];
        tags?: string[];
        localBranches?: string[];
        selectedHash: string | null;
        compact?: boolean;
        now: number;
        onSelect: (hash: string) => void;
        onBranchSelect?: (branch: string) => void;
        selecting?: boolean;
        selectedHashes?: string[];
        onToggle?: (hash: string) => void;
        headHash?: string | null;
        onHeadToggle?: (hash: string) => void;
    }

    const {
        commits,
        tags = [],
        localBranches = [],
        selectedHash,
        compact = false,
        now,
        onSelect,
        onBranchSelect,
        selecting = false,
        selectedHashes = [],
        onToggle,
        headHash = null,
        onHeadToggle,
    }: Props = $props();

    const selectedSet = $derived(new Set(selectedHashes));

    const tagSet = $derived(new Set(tags));
    const localSet = $derived(new Set(localBranches));

    const laneWidth = 12;
    const rowHeight = 50;

    const laneCount = $derived.by(() => {
        let max = 0;
        for (const commit of commits) {
            max = Math.max(max, commit.lane);
            for (const lane of commit.parentLanes ?? []) max = Math.max(max, lane);
            for (const lane of commit.occupied ?? []) max = Math.max(max, lane);
        }
        return Math.max(max + 1, 1);
    });

    function laneX(lane: number): number {
        return lane * laneWidth + laneWidth / 2;
    }

    interface RailEdge {
        d: string;
        lane: number;
    }

    // Each row is a small SVG that connects the lanes above it to the commit
    // dot and then to the lanes of its parents. Vertical lanes stay straight;
    // merge parents leave the dot as a short curve.
    function railEdges(index: number): RailEdge[] {
        const commit = commits[index];
        const previous = index > 0 ? commits[index - 1] : null;
        const incoming = new Set(previous?.occupied ?? []);
        const outgoing = new Set(commit.occupied ?? []);
        const edges: RailEdge[] = [];
        const seen = new Set<string>();
        const add = (d: string, lane: number): void => {
            const key = `${d}:${lane}`;
            if (seen.has(key)) return;
            seen.add(key);
            edges.push({ d, lane });
        };
        const middle = rowHeight / 2;
        const currentX = laneX(commit.lane);

        for (const lane of incoming) {
            if (outgoing.has(lane)) {
                // The commit's own lane is completed by its first parent below.
                // Drawing the full line here would paint the lower half twice.
                const end = lane === commit.lane ? middle : rowHeight;
                add(`M ${laneX(lane)} 0 L ${laneX(lane)} ${end}`, lane);
                continue;
            }
            if (lane === commit.lane) {
                add(`M ${currentX} 0 L ${currentX} ${middle}`, commit.lane);
                continue;
            }
            // A second lane can expect the same commit after a duplicate parent.
            // Let it end at the dot instead of cutting off at the row edge.
            const startX = laneX(lane);
            const control = middle * 0.55;
            add(
                `M ${startX} 0 C ${startX} ${control}, ${currentX} ${control}, ${currentX} ${middle}`,
                lane
            );
        }
        for (const target of commit.parentLanes ?? []) {
            const targetX = laneX(target);
            if (target === commit.lane) {
                add(`M ${currentX} ${middle} L ${targetX} ${rowHeight}`, target);
                continue;
            }
            const control = middle + (rowHeight - middle) * 0.55;
            add(
                `M ${currentX} ${middle} C ${currentX} ${control}, ${targetX} ${control}, ${targetX} ${rowHeight}`,
                target
            );
        }
        return edges;
    }

    function refClass(ref: string): string {
        if (tagSet.has(ref)) return 'ref ref--tag';
        if (localSet.has(ref)) return 'ref ref--local';
        if (ref === 'HEAD') return 'ref ref--head';
        if (ref.includes('/')) return 'ref ref--remote';
        return 'ref ref--local';
    }

    function branchRef(ref: string): boolean {
        return Boolean(onBranchSelect) && !selecting && ref !== 'HEAD' && !tagSet.has(ref);
    }

    function rowClick(event: MouseEvent, hash: string): void {
        if (selecting && onToggle) {
            onToggle(hash);
            return;
        }
        if ((event.ctrlKey || event.metaKey) && onHeadToggle) {
            onHeadToggle(hash);
            return;
        }
        onSelect(hash);
    }

    function rowKeydown(event: KeyboardEvent, hash: string): void {
        if (event.target !== event.currentTarget) return;
        if (event.key !== 'Enter' && event.key !== ' ') return;
        event.preventDefault();
        if (event.ctrlKey || event.metaKey) {
            if (onHeadToggle) onHeadToggle(hash);
            return;
        }
        if (selecting && onToggle) {
            onToggle(hash);
            return;
        }
        onSelect(hash);
    }

    function markSide(hash: string): 'base' | 'head' | null {
        if (!headHash) return null;
        if (hash === selectedHash) return 'base';
        if (hash === headHash) return 'head';
        return null;
    }
</script>

<div class="graph" role="list">
    {#each commits as commit, index (commit.hash)}
        {@const sig = signatureInfo(commit.signature, commit.signer)}
        {@const side = markSide(commit.hash)}
        <div class="graph-item" role="listitem">
            <div
                class="graph-row"
                class:graph-row--compact={compact}
                class:active={selectedHash === commit.hash}
                class:selected={selecting && selectedSet.has(commit.hash)}
                class:marked={side === 'head'}
                class:labeled={side !== null}
                role="button"
                tabindex="0"
                use:tooltip={`${commit.hash}\n${commit.author} · ${relativeTime(commit.time, now)}`}
                aria-pressed={selecting ? selectedSet.has(commit.hash) : undefined}
                onclick={(event) => rowClick(event, commit.hash)}
                onkeydown={(event) => rowKeydown(event, commit.hash)}
            >
                {#if selecting}
                    <span class="pick" class:checked={selectedSet.has(commit.hash)} aria-hidden="true">
                        {#if selectedSet.has(commit.hash)}
                            <Icon name="check" size={10} />
                        {/if}
                    </span>
                {/if}
                <span class="rail" style={`width:${laneCount * laneWidth}px`}>
                    <svg
                        class="rail-svg"
                        viewBox={`0 0 ${laneCount * laneWidth} ${rowHeight}`}
                        preserveAspectRatio="none"
                        aria-hidden="true"
                    >
                        {#each railEdges(index) as edge (`${edge.lane}:${edge.d}`)}
                            <path
                                class={`rail-edge lane-${edge.lane % 6}`}
                                d={edge.d}
                                vector-effect="non-scaling-stroke"
                            ></path>
                        {/each}
                    </svg>
                    <span
                        class={`rail-dot lane-${commit.lane % 6}`}
                        class:merge={(commit.parents ?? []).length > 1}
                        style={`left:${laneX(commit.lane)}px`}
                    ></span>
                </span>
                <span class="graph-row__body">
                    <span class="graph-row__top">
                        <span class="mono faint">{commit.hash.slice(0, 8)}</span>
                        {#if sig}
                            <span
                                class={`sig sig--${sig.tone}`}
                                role="img"
                                aria-label={sig.title}
                                use:tooltip={sig.title}
                            >
                                <Icon name="signature" size={12} />
                            </span>
                        {/if}
                        {#each commit.refs ?? [] as ref (ref)}
                            {#if branchRef(ref)}
                                <button
                                    type="button"
                                    class={`${refClass(ref)} ref--link`}
                                    use:tooltip={`Show ${ref} in Branches`}
                                    onclick={(event) => {
                                        event.stopPropagation();
                                        onBranchSelect?.(ref);
                                    }}
                                >
                                    {ref}
                                </button>
                            {:else}
                                <span class={refClass(ref)}>{ref}</span>
                            {/if}
                        {/each}
                        <span class="mono faint graph-row__time">{relativeTime(commit.time, now)}</span>
                    </span>
                    <span class="graph-row__subject truncate">{commit.subject}</span>
                    <span class="graph-row__author faint truncate">{commit.author}</span>
                </span>
                {#if side}
                    <span class={`mark mark--${side}`}>{side}</span>
                {/if}
            </div>
        </div>
    {/each}
</div>

<style>
    .graph {
        display: flex;
        flex-direction: column;
        gap: 0;
    }

    .graph-item {
        display: flex;
        flex-direction: column;
    }

    .graph-row {
        position: relative;
        display: flex;
        gap: 8px;
        align-items: stretch;
        width: 100%;
        min-height: 50px;
        padding: 0 6px;
        border: 0;
        border-radius: var(--radius-sm);
        background: transparent;
        color: var(--ink);
        text-align: left;
        cursor: pointer;
        transition: background 0.12s var(--ease);
    }

    .graph-row:hover {
        background: var(--bg-hover);
    }

    .graph-row:focus-visible {
        outline: 2px solid var(--accent);
        outline-offset: -2px;
    }

    .graph-row.active {
        background: var(--bg-active);
        box-shadow: inset 2px 0 var(--accent);
    }

    /* Compact keeps the same row structure and height as the expanded graph;
       only the text becomes invisible. The lane rail stays visible. */
    .graph-row--compact .rail {
        max-width: 96px;
        overflow: hidden;
    }

    .graph-row--compact .graph-row__subject,
    .graph-row--compact .graph-row__author {
        visibility: hidden;
    }

    .graph-row--compact .graph-row__time,
    .graph-row--compact .ref {
        display: none;
    }

    .graph-row.selected {
        background: var(--accent-soft);
        box-shadow: inset 2px 0 var(--accent);
    }

    .graph-row.marked {
        background: var(--info-soft);
        box-shadow: inset 2px 0 var(--info);
    }

    /* The BASE/HEAD label is an overlay: it must never widen the row or wrap
       the top line, so marking a commit cannot move the list. */
    .mark {
        position: absolute;
        top: 4px;
        right: 6px;
        padding: 0 5px;
        border-radius: var(--radius-pill);
        background: var(--accent-soft);
        color: var(--accent);
        font-family: var(--font-mono);
        font-size: 9px;
        font-weight: 650;
        letter-spacing: 0.02em;
        text-transform: uppercase;
        white-space: nowrap;
        pointer-events: none;
    }

    .mark--head {
        background: var(--info-soft);
        color: var(--info);
    }

    .graph-row.labeled .graph-row__time {
        visibility: hidden;
    }

    .graph-row--compact .mark {
        top: auto;
        bottom: 2px;
    }

    .pick {
        display: flex;
        flex: none;
        align-items: center;
        justify-content: center;
        width: 15px;
        height: 15px;
        margin-top: 7px;
        border: 1px solid var(--line-strong);
        border-radius: 4px;
        background: var(--bg-elevated);
        color: var(--accent);
    }

    .pick.checked {
        border-color: var(--accent);
        background: var(--accent);
        color: var(--bg-elevated);
    }

    .rail {
        position: relative;
        flex: none;
        align-self: stretch;
        min-height: 50px;
    }

    .rail-svg {
        position: absolute;
        inset: 0;
        width: 100%;
        height: 100%;
        overflow: visible;
    }

    .rail-edge {
        fill: none;
        stroke: currentColor;
        stroke-width: 2;
        stroke-linecap: round;
        stroke-linejoin: round;
        opacity: 0.72;
    }

    .rail-dot {
        position: absolute;
        top: 50%;
        width: 9px;
        height: 9px;
        border-radius: 50%;
        background: currentColor;
        box-shadow: 0 0 0 2px var(--bg-elevated);
        transform: translate(-50%, -50%);
    }

    .rail-dot.merge {
        width: 11px;
        height: 11px;
        box-shadow:
            0 0 0 2px var(--bg-elevated),
            inset 0 0 0 2px var(--bg-elevated);
    }

    .lane-0 {
        color: var(--accent);
    }

    .lane-1 {
        color: var(--info);
    }

    .lane-2 {
        color: var(--success);
    }

    .lane-3 {
        color: var(--ansi-magenta);
    }

    .lane-4 {
        color: var(--warning);
    }

    .lane-5 {
        color: var(--ansi-cyan);
    }

    .graph-row__body {
        display: flex;
        flex: 1;
        flex-direction: column;
        min-width: 0;
        gap: 1px;
        padding: 4px 0;
    }

    .graph-row__top {
        display: flex;
        flex-wrap: wrap;
        gap: 6px;
        align-items: center;
        font-size: 9.5px;
    }

    .graph-row__time {
        margin-left: auto;
        font-size: 9px;
    }

    .graph-row__subject {
        font-size: 12.5px;
        line-height: 1.35;
    }

    .graph-row__author {
        font-size: 9.5px;
    }

    .ref {
        display: inline-flex;
        align-items: center;
        padding: 0 5px;
        border: 0;
        border-radius: var(--radius-pill);
        background: transparent;
        font-family: var(--font-mono);
        font-size: 9px;
        font-weight: 600;
        letter-spacing: 0.02em;
        white-space: nowrap;
    }

    .ref--link {
        cursor: pointer;
    }

    .ref--link:hover {
        box-shadow: inset 0 0 0 1px currentColor;
    }

    .ref--link:focus-visible {
        outline: 2px solid var(--accent);
        outline-offset: 1px;
    }

    .sig {
        display: inline-flex;
        flex: none;
        align-items: center;
    }

    .sig--ok {
        color: var(--success);
    }

    .sig--warn {
        color: var(--warning);
    }

    .sig--bad {
        color: var(--danger);
    }

    .ref--local {
        background: var(--accent-soft);
        color: var(--accent);
    }

    .ref--remote {
        background: var(--info-soft);
        color: var(--info);
    }

    .ref--tag {
        background: var(--warning-soft);
        color: var(--warning);
    }

    .ref--head {
        background: var(--success-soft);
        color: var(--success);
    }
</style>
