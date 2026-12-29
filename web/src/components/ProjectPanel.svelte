<script lang="ts">
    import { Button, Card, Chip, Icon, IconButton, Tooltip } from 'tool-roll';

    import Lamp from './ui/Lamp.svelte';
    import DirtyMarker from './ui/DirtyMarker.svelte';
    import SyncBadge from './ui/SyncBadge.svelte';
    import WorktreeRow from './WorktreeRow.svelte';
    import GitStateChips from './GitStateChips.svelte';
    import { lifecycleTitle, relativeTime, watcherTitle } from '../lib/format';
    import { operationKindLabel } from '../lib/operation';
    import { tooltipAttachment } from '../lib/tooltip.svelte';
    import type { GitOperation } from '../lib/git';
    import type { Project, Worktree } from '../lib/types';

    interface Props {
        project: Project;
        now: number;
        copiedPath: string | null;
        copyPath: (path: string) => void;
        activating: Record<string, boolean>;
        runningOperation?: GitOperation | null;
        onActivateWorktree: (worktree: Worktree) => void;
        onOpenTimeline: (worktree: Worktree) => void;
        onOpenGit: (project: Project) => void;
        onOpenSync: (project: Project, worktree: Worktree) => void;
        onOpenBranch: (project: Project, branch: string) => void;
        onOpenChanges: (project: Project, worktree: Worktree) => void;
    }

    const {
        project,
        now,
        copiedPath,
        copyPath,
        activating,
        runningOperation = null,
        onActivateWorktree,
        onOpenTimeline,
        onOpenGit,
        onOpenSync,
        onOpenBranch,
        onOpenChanges,
    }: Props = $props();

    // The project header IS the main worktree row. Linked worktrees follow as
    // their own rows, so the main directory does not appear twice.
    const main = $derived(
        project.worktrees.find(worktree => worktree.path === project.mainWorktree) ??
            project.worktrees[0] ??
            null
    );
    const linked = $derived(
        main
            ? project.worktrees.filter(worktree => worktree.path !== main.path)
            : project.worktrees
    );

    const state = $derived(main ? main.watcher || main.state || 'ready' : 'ready');
    const lifecycle = $derived(
        !main || main.setupState === 'none' || !main.setupState
            ? 'none'
            : main.setupState === 'error'
              ? 'error'
              : 'ok'
    );
    const snaps = $derived(main?.snapshots ?? 0);
</script>

<Card padding="none" class="project-panel">
    <div class={["project-head", (linked.length === 0) && "project-head--only"]}>
        <DirtyMarker dirty={main?.dirty ?? false} />
        <div class="worktree-row__main">
            <h2
                {@attach tooltipAttachment(() => (main
                    ? `${main.path} · ${project.worktrees.length} worktrees`
                    : project.name))}
            >
                {project.name}
            </h2>
            {#if main}
                <span class="worktree-row__branch mono" {@attach tooltipAttachment(() => (main.branch))}>
                    {main.branch}
                </span>
                <Tooltip
                    text={copiedPath === main.path ? 'Copied' : 'Copy worktree path'}
                >
                    <IconButton
                        icon={copiedPath === main.path ? 'check' : 'copy'}
                        label="Copy worktree path"
                        size="sm"
                        onclick={() => copyPath(main.path)}
                    />
                </Tooltip>
            {/if}
            {#if project.historyRepo}
                <Tooltip
                    text={copiedPath === project.historyRepo
                        ? 'Copied'
                        : 'Copy history repository path'}
                >
                    <IconButton
                        icon={copiedPath === project.historyRepo ? 'check' : 'layers'}
                        label="Copy history repository path"
                        size="sm"
                        onclick={() => copyPath(project.historyRepo!)}
                    />
                </Tooltip>
            {/if}
            <Tooltip
                text={main
                    ? 'Review and commit changes in this worktree'
                    : 'Changes are unavailable without a worktree'}
            >
                <IconButton
                    icon="edit"
                    label="Review changes"
                    size="sm"
                    disabled={!main}
                    onclick={() => main && onOpenChanges(project, main)}
                />
            </Tooltip>
            <Tooltip text={project.id ? 'Open the project history' : 'History is unavailable'}>
                <IconButton
                    icon="history"
                    label="Open project history"
                    size="sm"
                    disabled={!project.id}
                    onclick={() => onOpenGit(project)}
                />
            </Tooltip>
            <Tooltip
                text={project.id && main?.branch
                    ? `Show ${main.branch} in Branches`
                    : 'Branches are unavailable'}
            >
                <IconButton
                    icon="branch"
                    label="Open project branches"
                    size="sm"
                    disabled={!project.id || !main || !main.branch || main.branch === 'detached'}
                    onclick={() => main && onOpenBranch(project, main.branch)}
                />
            </Tooltip>
            {#if main}
                <GitStateChips worktree={main} />
                <SyncBadge
                    ahead={main.ahead ?? 0}
                    behind={main.behind ?? 0}
                    upstream={main.upstream}
                    onOpen={() => onOpenSync(project, main)}
                />
            {/if}
            {#if runningOperation}
                <span
                    class="project-operation"
                    role="status"
                    aria-live="polite"
                    {@attach tooltipAttachment(() =>
                        `${operationKindLabel(runningOperation.kind)} is ${runningOperation.state} in this project`)}
                >
                    <Chip tone="accent" dot>
                        {operationKindLabel(runningOperation.kind)} {runningOperation.state}
                    </Chip>
                </span>
            {/if}
        </div>

        {#if main}
            <span class="worktree-row__meta mono faint">
                {snaps} {snaps === 1 ? 'snap' : 'snaps'}
                {#if main.lastSnapshot}
                    · {relativeTime(main.lastSnapshot, now)}
                {/if}
                <Tooltip text={main.id ? 'Open timeline' : 'Timeline unavailable'}>
                    <IconButton
                        icon="clock"
                        label="Open timeline"
                        size="sm"
                        disabled={!main.id}
                        onclick={() => onOpenTimeline(main)}
                    />
                </Tooltip>
            </span>

            <Lamp state={lifecycle} title={lifecycleTitle(main)} />

            <span class={`worktree-state worktree-state--${state}`}>
                <Tooltip text={watcherTitle(main)}>
                    <span class="worktree-state__label">
                        <span class="worktree-state__dot"></span>
                        {state}
                    </span>
                </Tooltip>
                {#if main && state === 'idle'}
                    <Tooltip text="Start watching this project and record changes immediately">
                        <Button
                            variant="ghost"
                            size="sm"
                            class="state-play"
                            loading={Boolean(activating[main.path])}
                            ariaLabel="Start watching this project"
                            onclick={() => onActivateWorktree(main)}
                        >
                            <Icon name="play" size={13} />
                        </Button>
                    </Tooltip>
                {/if}
            </span>
        {:else}
            <span class="project-head__meta mono faint">no worktrees</span>
        {/if}
    </div>

    {#if linked.length > 0}
        <ul class="worktree-list">
            {#each linked as worktree (worktree.path)}
                <WorktreeRow
                    {worktree}
                    {now}
                    {copiedPath}
                    {copyPath}
                    activating={Boolean(activating[worktree.path])}
                    onActivateWorktree={() => onActivateWorktree(worktree)}
                    {onOpenTimeline}
                    onOpenChanges={(target: Worktree) => onOpenChanges(project, target)}
                    onOpenSync={() => onOpenSync(project, worktree)}
                    onOpenBranch={() => onOpenBranch(project, worktree.branch)}
                    remoteUrls={project.remoteUrls}
                    baseBranch={main?.branch ?? ''}
                />
            {/each}
        </ul>
    {/if}
</Card>

<style>
    .worktree-row__main :global(.tr-tooltip-anchor),
    .worktree-row__meta :global(.tr-tooltip-anchor) {
        align-self: center;
    }

    .worktree-state :global(.tr-btn.state-play) {
        width: 25px;
        height: 25px;
        padding: 0;
    }

    .project-operation {
        display: inline-flex;
        flex: none;
        align-items: center;
    }
</style>
