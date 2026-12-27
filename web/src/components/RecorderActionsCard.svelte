<script lang="ts">
    import { Button, Icon } from 'tool-roll';

    import type { Status } from '../lib/types';

    interface Props {
        status: Status | null;
        busy: boolean;
        loading: boolean;
        onToggleRecording: () => void;
        onToggleAutostart: (enabled: boolean) => void;
    }

    const { status, busy, loading, onToggleRecording, onToggleAutostart }: Props = $props();
</script>

<section class="recorder-card">
    <Button
        variant="secondary"
        fullWidth
        loading={loading}
        disabled={!status || busy}
        onclick={onToggleRecording}
    >
        <Icon name={status?.paused ? 'play' : 'pause'} size={15} />
        {status?.paused ? 'Resume recording' : 'Pause recording'}
    </Button>

    <label class="autostart">
        <input
            type="checkbox"
            checked={status?.autostart ?? false}
            disabled={busy || !status}
            onchange={event => onToggleAutostart(event.currentTarget.checked)}
        />
        <span>Start at login</span>
        <span class="autostart-note">without opening the UI</span>
    </label>
</section>

<style>
    .recorder-card {
        display: flex;
        flex-direction: column;
        gap: 10px;
        padding: 10px 12px;
        border: 1px solid var(--tr-line);
        border-radius: var(--tr-radius-lg);
        background: var(--tr-bg-elevated);
        box-shadow: var(--tr-shadow-1);
    }

    .autostart {
        display: flex;
        align-items: center;
        gap: 7px;
        color: var(--tr-muted);
        font-size: 12px;
        cursor: pointer;
    }

    .autostart input {
        width: 14px;
        height: 14px;
        accent-color: var(--tr-accent);
    }

    .autostart-note {
        color: var(--tr-faint);
        font-size: 10.5px;
    }
</style>
