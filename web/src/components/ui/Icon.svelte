<script lang="ts">
    import { Icon as ToolRollIcon, type IconName } from 'tool-roll';

    interface Props {
        name: string;
        size?: number;
        class?: string;
    }

    let { name, size = 16, class: className = '' }: Props = $props();

    // Tachograph's historical icon names map onto the shared Tool Roll set.
    const aliases: Record<string, IconName> = {
        chevron: 'chevron-right',
        dot: 'more',
        git: 'branch',
        signature: 'shield-check',
    };

    const resolved = $derived<IconName>(aliases[name] ?? (name as IconName));
</script>

<ToolRollIcon name={resolved} {size} class={className} />
