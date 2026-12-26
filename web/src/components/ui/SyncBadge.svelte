<script lang="ts">
    import { Chip } from 'tool-roll';

    import { tooltipAttachment } from '../../lib/tooltip.svelte';

    interface Props {
        ahead: number;
        behind: number;
        upstream?: string;
        onOpen?: () => void;
    }

    let { ahead, behind, upstream, onOpen }: Props = $props();

    const title = $derived.by(() => {
        const parts: string[] = [];
        if (ahead > 0) parts.push(`${ahead} ${ahead === 1 ? 'commit' : 'commits'} to push`);
        if (behind > 0) parts.push(`${behind} ${behind === 1 ? 'commit' : 'commits'} to pull`);
        const counts = upstream ? `${parts.join(' · ')} (${upstream})` : parts.join(' · ');
        return onOpen ? `${counts} · open the sync view` : counts;
    });
</script>

{#if ahead > 0 || behind > 0}
    <span class="sync-badge" {@attach tooltipAttachment(() => (title))}>
        <Chip
            tone="warning"
            mono
            onclick={onOpen}
            title={onOpen ? undefined : title}
        >
            {#if ahead > 0}↑{ahead}{/if}{ahead > 0 && behind > 0 ? ' ' : ''}{#if behind > 0}↓{behind}{/if}
        </Chip>
    </span>
{/if}

<style>
    .sync-badge {
        display: inline-flex;
        flex: none;
        align-items: center;
    }
</style>
