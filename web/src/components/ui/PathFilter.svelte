<script lang="ts">
    import type { Attachment } from 'svelte/attachments';

    import { SearchInput } from 'tool-roll';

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

    const filterKeys: Attachment<HTMLDivElement> = node => {
        function onkeydown(event: KeyboardEvent): void {
            if (event.key !== 'Escape' || !value) return;
            event.preventDefault();
            onchange('');
        }
        node.addEventListener('keydown', onkeydown);
        return () => node.removeEventListener('keydown', onkeydown);
    };
</script>

<div class="path-filter" role="search" {@attach filterKeys}>
    <SearchInput
        {value}
        oninput={onchange}
        {placeholder}
        {ariaLabel}
        {disabled}
        class="path-filter__search"
    />
    {#if value && shown !== undefined && total !== undefined}
        <span class="path-filter__count tr-mono tr-faint">{shown}/{total}</span>
    {/if}
</div>

<style>
    .path-filter {
        display: flex;
        flex: none;
        gap: 6px;
        align-items: center;
        padding: 6px 10px;
        border-bottom: 1px solid var(--tr-line);
    }

    .path-filter :global(.path-filter__search) {
        flex: 1;
        min-width: 0;
    }

    .path-filter :global(.path-filter__search .tr-search__input) {
        height: 28px;
        font-size: 11px;
    }

    .path-filter__count {
        flex: none;
        font-family: var(--tr-font-mono);
        font-size: 9.5px;
    }
</style>
