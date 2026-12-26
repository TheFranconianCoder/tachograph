<script lang="ts">
    import { tooltipAttachment } from '../../lib/tooltip.svelte';

    interface Props {
        dirty: boolean;
    }

    const { dirty }: Props = $props();
</script>

<span
    class={["dirty-marker", (dirty) && "is-dirty"]}
    role={dirty ? 'img' : undefined}
    {@attach tooltipAttachment(() => (dirty ? 'Uncommitted changes in the worktree' : ''))}
    aria-label={dirty ? 'Uncommitted changes in the worktree' : undefined}
>
    <span class="dirty-marker__dot"></span>
</span>

<style>
    .dirty-marker {
        display: inline-grid;
        flex: none;
        width: 8px;
        height: 8px;
        place-items: center;
    }

    .dirty-marker__dot {
        width: 6px;
        height: 6px;
        border-radius: 50%;
        background: var(--tr-warning);
        visibility: hidden;
    }

    .dirty-marker.is-dirty .dirty-marker__dot {
        visibility: visible;
    }
</style>
