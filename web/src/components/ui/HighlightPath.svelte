<script lang="ts">
    import { highlightParts } from '../../lib/filter';
    import { tooltipAttachment } from '../../lib/tooltip.svelte';

    interface Props {
        text: string;
        query?: string;
    }

    let { text, query = '' }: Props = $props();

    const parts = $derived(highlightParts(text, query));
</script>

<span class="mono truncate" {@attach tooltipAttachment(() => (text))}>
    {#each parts as part}{#if part.match}<mark class="filter-match">{part.text}</mark>{:else}{part.text}{/if}{/each}
</span>

<style>
    .filter-match {
        padding: 0 1px;
        border-radius: 2px;
        background: var(--tr-accent-soft);
        color: var(--tr-accent);
    }
</style>
