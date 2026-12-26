<script lang="ts">
    import { Chip } from 'tool-roll';

    import { tooltipAttachment } from '../lib/tooltip.svelte';
    import type { Worktree } from '../lib/types';

    interface Props {
        worktree: Worktree;
    }

    const { worktree }: Props = $props();
</script>

{#if worktree.conflicts}
    <span
        class="state-chip"
        {@attach tooltipAttachment(() => (`${worktree.conflicts} unmerged ${worktree.conflicts === 1 ? 'path' : 'paths'}; resolve them in a terminal`))}
    >
        <Chip tone="danger" count={worktree.conflicts}>conflict</Chip>
    </span>
{/if}
{#if worktree.squash}
    <span
        class="state-chip"
        {@attach tooltipAttachment(() => ('A squash merge is pending; finish or abort it in the Git drawer'))}
    >
        <Chip tone="warning">squash</Chip>
    </span>
{/if}
{#if worktree.merge}
    <span
        class="state-chip"
        {@attach tooltipAttachment(() => ('A merge is in progress and must be finished in a terminal'))}
    >
        <Chip tone="warning">merge</Chip>
    </span>
{/if}
{#if worktree.rebase}
    <span
        class="state-chip"
        {@attach tooltipAttachment(() => ('A rebase is in progress and must be finished in a terminal'))}
    >
        <Chip tone="warning">rebase</Chip>
    </span>
{/if}
{#if worktree.cherryPick}
    <span
        class="state-chip"
        {@attach tooltipAttachment(() => ('A cherry-pick is in progress and must be finished in a terminal'))}
    >
        <Chip tone="warning">cherry-pick</Chip>
    </span>
{/if}

<style>
    .state-chip {
        display: inline-flex;
        flex: none;
        align-items: center;
    }
</style>
