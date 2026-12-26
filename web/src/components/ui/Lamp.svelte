<script lang="ts">
    import { Lamp as ToolRollLamp, type LampState } from 'tool-roll';

    import { tooltipAttachment } from '../../lib/tooltip.svelte';

    type StatusLampState = 'ok' | 'error' | 'none' | 'watching' | 'polling' | 'idle' | 'paused';

    interface Props {
        state: StatusLampState;
        title: string;
    }

    let { state, title }: Props = $props();

    const mapped = $derived.by((): LampState => {
        switch (state) {
            case 'ok':
                return 'ok';
            case 'watching':
                return 'active';
            case 'polling':
                return 'info';
            case 'paused':
                return 'warning';
            case 'error':
                return 'error';
            default:
                return 'idle';
        }
    });
</script>

<span class="lamp status-lamp" {@attach tooltipAttachment(() => (title))}>
    <ToolRollLamp state={mapped} label={title} pulse={state === 'watching'} />
</span>

<style>
    .status-lamp {
        display: inline-flex;
        flex: none;
        align-items: center;
    }
</style>
