<script lang="ts">
    import { relativeTime } from '../lib/format';
    import { signatureInfo } from '../lib/signature';
    import { tooltipAttachment } from '../lib/tooltip.svelte';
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
        {const sig = $derived(signatureInfo(commit.signature, commit.signer))}
        {const side = $derived(markSide(commit.hash))}
        <div class="graph-item" role="listitem">
            <div
                class={["graph-row", (compact) && "graph-row--compact", (selectedHash === commit.hash) && "active", (selecting && selectedSet.has(commit.hash)) && "selected", (side === 'head') && "marked", (side !== null) && "labeled"]}
                role="button"
                tabindex="0"
                {@attach tooltipAttachment(() => (`${commit.hash}\n${commit.author} · ${relativeTime(commit.time, now)}`))}
                aria-pressed={selecting ? selectedSet.has(commit.hash) : undefined}
                onclick={(event) => rowClick(event, commit.hash)}
                onkeydown={(event) => rowKeydown(event, commit.hash)}
            >
                {#if selecting}
                    <span class={["pick", (selectedSet.has(commit.hash)) && "checked"]} aria-hidden="true">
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
                        class={[`rail-dot lane-${commit.lane % 6}`, ((commit.parents ?? []).length > 1) && "merge"]}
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
                                {@attach tooltipAttachment(() => (sig.title))}
                            >
                                <Icon name="signature" size={12} />
                            </span>
                        {/if}
                        {#each commit.refs ?? [] as ref (ref)}
                            {#if branchRef(ref)}
                                <button
                                    type="button"
                                    class={`${refClass(ref)} ref--link`}
                                    {@attach tooltipAttachment(() => (`Show ${ref} in Branches`))}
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
        border-radius: var(--tr-radius-sm);
        background: transparent;
        color: var(--tr-ink);
        text-align: left;
        cursor: pointer;
        transition: background 0.12s var(--tr-ease);
    }

    .graph-row:hover {
        background: var(--tr-bg-hover);
    }

    .graph-row:focus-visible {
        outline: 2px solid var(--tr-accent);
        outline-offset: -2px;
    }

    .graph-row.active {
        background: var(--tr-bg-active);
        box-shadow: inset 2px 0 var(--tr-accent);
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
        background: var(--tr-accent-soft);
        box-shadow: inset 2px 0 var(--tr-accent);
    }

    .graph-row.marked {
        background: var(--tr-info-soft);
        box-shadow: inset 2px 0 var(--tr-info);
    }

    /* The BASE/HEAD label is an overlay: it must never widen the row or wrap
       the top line, so marking a commit cannot move the list. */
    .mark {
        position: absolute;
        top: 4px;
        right: 6px;
        padding: 0 5px;
        border-radius: var(--tr-radius-pill);
        background: var(--tr-accent-soft);
        color: var(--tr-accent);
        font-family: var(--tr-font-mono);
        font-size: 9px;
        font-weight: 650;
        letter-spacing: 0.02em;
        text-transform: uppercase;
        white-space: nowrap;
        pointer-events: none;
    }

    .mark--head {
        background: var(--tr-info-soft);
        color: var(--tr-info);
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
        border: 1px solid var(--tr-line-strong);
        border-radius: 4px;
        background: var(--tr-bg-elevated);
        color: var(--tr-accent);
    }

    .pick.checked {
        border-color: var(--tr-accent);
        background: var(--tr-accent);
        color: var(--tr-bg-elevated);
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
        /* Rows are separate SVGs, so neighbouring vertical edges overlap at
           fractional row boundaries. An opaque colour blended against the
           panel keeps that overlap and the round caps seamless; translucent
           strokes double-composite into a brighter bump or hairline gap. */
        stroke: color-mix(in srgb, currentColor 72%, var(--tr-bg-elevated));
        stroke-width: 2;
        stroke-linecap: round;
        stroke-linejoin: round;
    }

    .rail-dot {
        position: absolute;
        top: 50%;
        width: 9px;
        height: 9px;
        border-radius: 50%;
        background: currentColor;
        box-shadow: 0 0 0 2px var(--tr-bg-elevated);
        transform: translate(-50%, -50%);
    }

    .rail-dot.merge {
        width: 11px;
        height: 11px;
        box-shadow:
            0 0 0 2px var(--tr-bg-elevated),
            inset 0 0 0 2px var(--tr-bg-elevated);
    }

    .lane-0 {
        color: var(--tr-accent);
    }

    .lane-1 {
        color: var(--tr-info);
    }

    .lane-2 {
        color: var(--tr-success);
    }

    .lane-3 {
        color: var(--tr-syn-tag);
    }

    .lane-4 {
        color: var(--tr-warning);
    }

    .lane-5 {
        color: var(--tr-syn-type);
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
        border-radius: var(--tr-radius-pill);
        background: transparent;
        font-family: var(--tr-font-mono);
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
        outline: 2px solid var(--tr-accent);
        outline-offset: 1px;
    }

    .sig {
        display: inline-flex;
        flex: none;
        align-items: center;
    }

    .sig--ok {
        color: var(--tr-success);
    }

    .sig--warn {
        color: var(--tr-warning);
    }

    .sig--bad {
        color: var(--tr-danger);
    }

    .ref--local {
        background: var(--tr-accent-soft);
        color: var(--tr-accent);
    }

    .ref--remote {
        background: var(--tr-info-soft);
        color: var(--tr-info);
    }

    .ref--tag {
        background: var(--tr-warning-soft);
        color: var(--tr-warning);
    }

    .ref--head {
        background: var(--tr-success-soft);
        color: var(--tr-success);
    }
</style>
