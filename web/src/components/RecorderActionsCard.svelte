<script lang="ts">
    import { Button, Card, Icon } from 'tool-roll';

    import type { Status } from '../lib/types';

    interface Props {
        status: Status | null;
        busy: boolean;
        loading: boolean;
        onToggleRecording: () => void;
    }

    const { status, busy, loading, onToggleRecording }: Props = $props();
</script>

<Card padding="sm">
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
</Card>
