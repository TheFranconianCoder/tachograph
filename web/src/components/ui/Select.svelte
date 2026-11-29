<script lang="ts">
    import { tick } from 'svelte';
    import Icon from './Icon.svelte';

    interface Option {
        value: string;
        label: string;
        hint?: string;
    }

    interface Props {
        value: string;
        options: Option[];
        onchange: (value: string) => void;
        ariaLabel?: string;
        placeholder?: string;
        disabled?: boolean;
        class?: string;
    }

    const {
        value,
        options,
        onchange,
        ariaLabel = 'Select',
        placeholder = 'Select…',
        disabled = false,
        class: cls = '',
    }: Props = $props();

    const listID = `select-${Math.random().toString(36).slice(2)}`;

    let open = $state(false);
    let active = $state(0);
    let container: HTMLDivElement | undefined = $state();
    let menu: HTMLUListElement | undefined = $state();

    const selected = $derived(options.find(option => option.value === value) ?? null);
    const activeID = $derived(open && active >= 0 ? `${listID}-${active}` : undefined);

    function toggle(): void {
        if (disabled) return;
        if (open) {
            close();
            return;
        }
        openMenu();
    }

    function openMenu(): void {
        if (disabled || options.length === 0) return;
        const index = options.findIndex(option => option.value === value);
        active = index >= 0 ? index : 0;
        open = true;
        void tick().then(scrollActive);
    }

    function close(): void {
        open = false;
    }

    function pick(index: number): void {
        const option = options[index];
        if (!option) return;
        close();
        if (option.value !== value) onchange(option.value);
    }

    function move(delta: number): void {
        if (options.length === 0) return;
        active = (active + delta + options.length) % options.length;
        void tick().then(scrollActive);
    }

    function scrollActive(): void {
        const element = menu?.querySelector<HTMLElement>('[data-active="true"]');
        element?.scrollIntoView({ block: 'nearest' });
    }

    function onkeydown(event: KeyboardEvent): void {
        if (disabled) return;
        switch (event.key) {
            case 'ArrowDown':
                event.preventDefault();
                if (open) move(1);
                else openMenu();
                return;
            case 'ArrowUp':
                event.preventDefault();
                if (open) move(-1);
                else openMenu();
                return;
            case 'Home':
                if (!open) return;
                event.preventDefault();
                active = 0;
                void tick().then(scrollActive);
                return;
            case 'End':
                if (!open) return;
                event.preventDefault();
                active = options.length - 1;
                void tick().then(scrollActive);
                return;
            case 'Enter':
            case ' ':
                event.preventDefault();
                if (open) pick(active);
                else openMenu();
                return;
            case 'Escape':
                if (open) {
                    event.preventDefault();
                    close();
                }
                return;
            case 'Tab':
                close();
                return;
        }
    }

    function onclick(event: MouseEvent): void {
        if (!open) return;
        if (container && event.target instanceof Node && container.contains(event.target)) return;
        close();
    }
</script>

<svelte:window onclick={onclick} />

<div class={`select ${cls}`} bind:this={container}>
    <button
        type="button"
        class="select-trigger"
        class:open
        role="combobox"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={listID}
        aria-label={ariaLabel}
        aria-activedescendant={activeID}
        {disabled}
        onclick={toggle}
        onkeydown={onkeydown}
    >
        <span class="select-value truncate">{selected?.label ?? placeholder}</span>
        {#if selected?.hint}
            <span class="select-hint">{selected.hint}</span>
        {/if}
        <span class="select-chevron"><Icon name="chevron" size={13} /></span>
    </button>

    {#if open}
        <ul class="select-menu" bind:this={menu} id={listID} role="listbox" aria-label={ariaLabel}>
            {#each options as option, index (option.value + ':' + index)}
                <li
                    id={`${listID}-${index}`}
                    class="select-option"
                    class:active={index === active}
                    class:selected={option.value === value}
                    role="option"
                    tabindex="-1"
                    aria-selected={option.value === value}
                    data-active={index === active}
                    onpointerenter={() => (active = index)}
                    onclick={(event) => {
                        event.preventDefault();
                        event.stopPropagation();
                        pick(index);
                    }}
                    onkeydown={(event) => {
                        if (event.key === 'Enter' || event.key === ' ') {
                            event.preventDefault();
                            pick(index);
                        }
                    }}
                >
                    <span class="select-option-label truncate">{option.label}</span>
                    {#if option.hint}
                        <span class="select-hint">{option.hint}</span>
                    {/if}
                </li>
            {/each}
        </ul>
    {/if}
</div>

<style>
    .select {
        position: relative;
        min-width: 0;
    }

    .select-trigger {
        display: flex;
        gap: 6px;
        align-items: center;
        width: 100%;
        height: 34px;
        padding: 0 8px 0 10px;
        border: 1px solid var(--line-strong);
        border-radius: var(--radius-sm);
        background: var(--bg-elevated);
        color: var(--ink);
        font-size: 13px;
        text-align: left;
        transition:
            border-color 0.14s var(--ease),
            box-shadow 0.14s var(--ease);
    }

    .select-trigger:hover:not(:disabled) {
        border-color: var(--line-strong);
        background: var(--bg-hover);
    }

    .select-trigger.open,
    .select-trigger:focus-visible {
        border-color: var(--accent);
        outline: none;
        box-shadow: 0 0 0 3px var(--accent-soft);
    }

    .select-trigger:disabled {
        opacity: 0.55;
    }

    .select-value {
        flex: 1;
        min-width: 0;
    }

    .select-hint {
        flex: none;
        padding: 0 5px;
        border-radius: var(--radius-pill);
        background: var(--bg-muted);
        color: var(--faint);
        font-family: var(--font-mono);
        font-size: 9px;
        letter-spacing: 0.03em;
        text-transform: uppercase;
        white-space: nowrap;
    }

    .select-chevron {
        display: inline-flex;
        flex: none;
        color: var(--faint);
        transform: rotate(90deg);
        transition: transform 0.12s var(--ease);
    }

    .select-trigger.open .select-chevron {
        transform: rotate(-90deg);
    }

    .select-menu {
        position: absolute;
        top: calc(100% + 4px);
        left: 0;
        z-index: 50;
        width: max-content;
        min-width: 100%;
        max-width: min(460px, calc(100vw - 32px));
        max-height: 280px;
        margin: 0;
        padding: 4px;
        overflow-y: auto;
        list-style: none;
        border: 1px solid var(--line);
        border-radius: var(--radius-sm);
        background: var(--bg-elevated);
        box-shadow: var(--shadow-2);
        scrollbar-gutter: stable;
    }

    .select-option {
        display: flex;
        gap: 8px;
        align-items: center;
        padding: 6px 8px;
        border-radius: var(--radius-xs, 4px);
        color: var(--ink-2);
        cursor: pointer;
        font-size: 12.5px;
    }

    .select-option.active {
        background: var(--bg-hover);
        color: var(--ink);
    }

    .select-option.selected {
        color: var(--accent);
    }

    .select-option.selected::before {
        content: '';
        width: 2px;
        height: 14px;
        flex: none;
        border-radius: 1px;
        background: var(--accent);
    }

    .select-option-label {
        flex: 1;
        min-width: 0;
    }
</style>
