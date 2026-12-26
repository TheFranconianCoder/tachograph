<script lang="ts">
    import {
        Card,
        Chip,
        Stat,
        StatGrid,
        StatusTile,
        Tooltip,
    } from 'tool-roll';

    import { relativeTime } from '../lib/format';
    import type { ConnectionState, Status } from '../lib/types';

    interface Props {
        status: Status | null;
        connection: ConnectionState;
        connectionTitle: string;
        uptime: string;
        totalSnapshots: number;
        worktreeCount: number;
        projectCount: number;
        lastSnapshotAt: string;
        lastScanAt: string;
        now: number;
    }

    const {
        status,
        connection,
        connectionTitle,
        uptime,
        totalSnapshots,
        worktreeCount,
        projectCount,
        lastSnapshotAt,
        lastScanAt,
        now,
    }: Props = $props();

    const recorderCounts = $derived.by(() => {
        const counts = { watching: 0, polling: 0, idle: 0 };
        for (const project of status?.projects ?? []) {
            for (const worktree of project.worktrees) {
                const state = worktree.watcher || worktree.state || 'ready';
                if (state === 'watching') counts.watching += 1;
                else if (state === 'polling') counts.polling += 1;
                else if (state === 'idle') counts.idle += 1;
            }
        }
        return counts;
    });

    const connectionTone = $derived.by(() => {
        if (connection === 'offline') return 'danger' as const;
        if (connection === 'live') return 'success' as const;
        return 'warning' as const;
    });

    const recordingTone = $derived.by((): 'success' | 'warning' | 'danger' => {
        if (status?.paused) return 'warning';
        return status?.recording ? 'success' : 'danger';
    });
    const recordingLabel = $derived(
        status?.paused ? 'paused' : status?.recording ? 'on' : 'off'
    );
</script>

<Card title="Status" class="status-panel">
    {#snippet actions()}
        <Tooltip text={connectionTitle}>
            <Chip tone={connectionTone} mono dot>{connection}</Chip>
        </Tooltip>
    {/snippet}

    <StatGrid columns={4}>
        <Stat label="Snapshots" value={String(totalSnapshots)} labelPosition="below" />
        <Stat label="Worktrees" value={String(worktreeCount)} labelPosition="below" />
        <Stat label="Projects" value={String(projectCount)} labelPosition="below" />
        <Stat
            label="Last snapshot"
            value={lastSnapshotAt ? relativeTime(lastSnapshotAt, now) : '—'}
            labelPosition="below"
        />
    </StatGrid>

    <div class="state-strip">
        <StatGrid columns={3} ariaLabel="Recorder states">
            <Tooltip text="watchexec is active for these worktrees">
                <StatusTile label="Watching" value={String(recorderCounts.watching)} tone="success" />
            </Tooltip>
            <Tooltip text="These worktrees are checked by polling">
                <StatusTile label="Polling" value={String(recorderCounts.polling)} tone="info" />
            </Tooltip>
            <Tooltip text="Hibernated worktrees poll at the maximum interval">
                <StatusTile label="Idle" value={String(recorderCounts.idle)} tone="neutral" />
            </Tooltip>
        </StatGrid>
    </div>

    <div class="status-facts" aria-label="Status details">
        <Chip>
            <span class="status-fact__label">Uptime</span>
            <span class="status-fact__value tr-mono">{uptime}</span>
        </Chip>
        <Chip tone={recordingTone} dot>
            <span class="status-fact__label">Recording</span>
            <span class="status-fact__value tr-mono">{recordingLabel}</span>
        </Chip>
        <Chip>
            <span class="status-fact__label">Last scan</span>
            <span class="status-fact__value tr-mono">
                {lastScanAt ? relativeTime(lastScanAt, now) : 'never'}
            </span>
        </Chip>
    </div>
</Card>

<style>
    .state-strip {
        margin-top: 10px;
    }

    .state-strip :global(.tr-tooltip-anchor) {
        width: 100%;
    }

    .status-facts {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: 6px;
        margin-top: 10px;
    }

    .status-fact__label {
        color: var(--tr-muted);
    }

    .status-fact__value {
        margin-left: 5px;
        color: var(--tr-ink-2);
    }

    :global(.tr-chip:not(.tr-chip--neutral)) .status-fact__label,
    :global(.tr-chip:not(.tr-chip--neutral)) .status-fact__value {
        color: inherit;
    }
</style>
