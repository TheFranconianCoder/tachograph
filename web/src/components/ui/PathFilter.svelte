<script lang="ts">
    import Icon from './Icon.svelte';

    interface Props {
        value: string;
        onchange: (value: string) => void;
        placeholder?: string;
        ariaLabel?: string;
        shown?: number;
        total?: number;
        disabled?: boolean;
    }

    let {
        value,
        onchange,
        placeholder = 'Filter files…',
        ariaLabel = 'Filter files',
        shown,
        total,
        disabled = false,
    }: Props = $props();

    function onkeydown(event: KeyboardEvent): void {
        if (event.key !== 'Escape' || !value) return;
        event.preventDefault();
        onchange('');
    }
</script>

<div class="path-filter">
    <div class="search-wrap">
        <Icon name="search" size={13} />
        <input
            class="input input--search"
            type="search"
            {placeholder}
            aria-label={ariaLabel}
            {value}
            {disabled}
            oninput={(event) => onchange(event.currentTarget.value)}
            onkeydown={onkeydown}
        />
    </div>
    {#if value && shown !== undefined && total !== undefined}
        <span class="path-filter__count faint">{shown}/{total}</span>
    {/if}
    {#if value}
        <button
            type="button"
            class="icon-btn icon-btn--inline"
            aria-label="Clear file filter"
            onclick={() => onchange('')}
        >
            <Icon name="close" size={13} />
        </button>
    {/if}
</div>

<style>
    .path-filter {
        display: flex;
        flex: none;
        gap: 6px;
        align-items: center;
        padding: 6px 10px;
        border-bottom: 1px solid var(--line);
    }

    .search-wrap {
        flex: 1;
        min-width: 0;
        margin: 0;
    }

    .path-filter :global(.input--search) {
        height: 28px;
        font-size: 11px;
    }

    .path-filter__count {
        flex: none;
        font-family: var(--font-mono);
        font-size: 9.5px;
    }
</style>
