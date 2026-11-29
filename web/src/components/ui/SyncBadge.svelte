<script lang="ts">
    import { tooltip } from '../../lib/tooltip.svelte';

    interface Props {
        ahead: number;
        behind: number;
        upstream?: string;
        onOpen?: () => void;
    }

    const { ahead, behind, upstream, onOpen }: Props = $props();

    const title = $derived.by(() => {
        const parts: string[] = [];
        if (ahead > 0) parts.push(`${ahead} ${ahead === 1 ? 'commit' : 'commits'} to push`);
        if (behind > 0) parts.push(`${behind} ${behind === 1 ? 'commit' : 'commits'} to pull`);
        const counts = upstream ? `${parts.join(' · ')} (${upstream})` : parts.join(' · ');
        return onOpen ? `${counts} · open the sync view` : counts;
    });
</script>

{#if ahead > 0 || behind > 0}
    {#if onOpen}
        <button
            type="button"
            class="sync-badge sync-badge--button mono"
            use:tooltip={title}
            aria-label={title}
            onclick={onOpen}
        >
            {#if ahead > 0}<span>↑{ahead}</span>{/if}
            {#if behind > 0}<span>↓{behind}</span>{/if}
        </button>
    {:else}
        <span class="sync-badge mono" role="img" use:tooltip={title} aria-label={title}>
            {#if ahead > 0}<span>↑{ahead}</span>{/if}
            {#if behind > 0}<span>↓{behind}</span>{/if}
        </span>
    {/if}
{/if}

<style>
    .sync-badge {
        display: inline-flex;
        align-items: baseline;
        flex: none;
        gap: 5px;
        color: var(--warning);
        font-size: 10.5px;
        font-variant-numeric: tabular-nums;
        white-space: nowrap;
    }

    .sync-badge--button {
        padding: 0 5px;
        border: 1px solid transparent;
        border-radius: var(--radius-pill);
        background: var(--warning-soft);
        cursor: pointer;
    }

    .sync-badge--button:hover {
        border-color: var(--warning);
    }
</style>
