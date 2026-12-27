<script lang="ts">
    import { Select as ToolRollSelect, type SelectOption } from 'tool-roll';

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

    let {
        value,
        options,
        onchange,
        ariaLabel = 'Select',
        placeholder = 'Select…',
        disabled = false,
        class: className = '',
    }: Props = $props();

    const mapped = $derived(
        options.map(option => ({
            value: option.value,
            label: option.label,
            meta: option.hint,
        })) as SelectOption[]
    );
</script>

<div class={`tr-select-adapter ${className}`}>
    <ToolRollSelect
        {value}
        options={mapped}
        {placeholder}
        {disabled}
        ariaLabel={ariaLabel}
        {onchange}
    />
</div>

<style>
    .tr-select-adapter :global(.tr-select-menu__trigger) {
        position: relative;
        display: block;
        padding-right: 30px;
        overflow: hidden;
        line-height: 32px;
        text-align: left;
        text-overflow: ellipsis;
        white-space: nowrap;
    }

    .tr-select-adapter :global(.tr-select-menu__trigger .tr-select-menu__chevron) {
        position: absolute;
        top: 50%;
        right: 9px;
        margin-top: -6.5px;
    }

    /* Keep option labels and hints readable even under narrow triggers. */
    .tr-select-adapter :global(.tr-select-menu__popover) {
        min-width: 240px;
    }
</style>
