<script lang="ts">
    import { tooltip } from '../lib/tooltip.svelte';
    import type { Worktree } from '../lib/types';

    interface Props {
        worktree: Worktree;
    }

    const { worktree }: Props = $props();
</script>

{#if worktree.conflicts}
    <span
        class="chip chip--danger state-chip"
        use:tooltip={`${worktree.conflicts} unmerged ${worktree.conflicts === 1 ? 'path' : 'paths'}; resolve them in a terminal`}
    >
        conflict {worktree.conflicts}
    </span>
{/if}
{#if worktree.squash}
    <span class="chip chip--warn state-chip" use:tooltip={'A squash merge is pending; finish or abort it in the Git drawer'}>
        squash
    </span>
{/if}
{#if worktree.merge}
    <span class="chip chip--warn state-chip" use:tooltip={'A merge is in progress and must be finished in a terminal'}>
        merge
    </span>
{/if}
{#if worktree.rebase}
    <span class="chip chip--warn state-chip" use:tooltip={'A rebase is in progress and must be finished in a terminal'}>
        rebase
    </span>
{/if}
{#if worktree.cherryPick}
    <span class="chip chip--warn state-chip" use:tooltip={'A cherry-pick is in progress and must be finished in a terminal'}>
        cherry-pick
    </span>
{/if}

<style>
    .state-chip {
        font-size: 9px;
        font-weight: 600;
    }
</style>
