<script lang="ts">
    import Icon from '../ui/Icon.svelte';
    import { cycleTheme, themeIcon, themeLabel } from '../../lib/theme.svelte';
    import { tooltip } from '../../lib/tooltip.svelte';
    import type { ConnectionState } from '../../lib/types';

    interface Props {
        connection: ConnectionState;
        connectionTitle: string;
        onRefresh: () => void;
        refreshing: boolean;
    }

    const { connection, connectionTitle, onRefresh, refreshing }: Props = $props();
</script>

<header class="topbar">
    <div class="brand">
        <img class="brand-mark" src="/icon.svg" alt="" width="24" height="24" />
        <span class="brand-name">Tachograph</span>
    </div>
    <div class="topbar-actions">
        <span class={`connection connection--${connection}`} use:tooltip={connectionTitle}>
            <span class="connection__dot"></span>
            {connection}
        </span>
        <button
            class="icon-btn"
            use:tooltip={'Reload the status from the local service'}
            aria-label="Refresh status"
            aria-busy={refreshing}
            disabled={refreshing}
            onclick={onRefresh}
        >
            <Icon name="refresh" size={17} class={refreshing ? 'spin' : ''} />
        </button>
        <button
            class="icon-btn"
            use:tooltip={themeLabel()}
            aria-label={themeLabel()}
            onclick={cycleTheme}
        >
            <Icon name={themeIcon()} size={17} />
        </button>
    </div>
</header>
