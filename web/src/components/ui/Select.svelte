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

<div class={className}>
    <ToolRollSelect
        {value}
        options={mapped}
        {placeholder}
        {disabled}
        ariaLabel={ariaLabel}
        {onchange}
    />
</div>
