<script lang="ts">
    import Icon from './ui/Icon.svelte';
    import Lamp from './ui/Lamp.svelte';
    import DirtyMarker from './ui/DirtyMarker.svelte';
    import SyncBadge from './ui/SyncBadge.svelte';
    import WorktreeRow from './WorktreeRow.svelte';
    import GitStateChips from './GitStateChips.svelte';
    import { lifecycleTitle, progressTitle, relativeTime, watcherTitle } from '../lib/format';
    import { tooltip } from '../lib/tooltip.svelte';
    import type { Project, Worktree } from '../lib/types';

    interface Props {
        project: Project;
        now: number;
        copiedPath: string | null;
        copyPath: (path: string) => void;
        activating: Record<string, boolean>;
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

<section class="panel project-panel">
    <div class="panel-head project-head" class:project-head--only={linked.length === 0}>
        <DirtyMarker dirty={main?.dirty ?? false} />
        <div class="worktree-row__main">
            <h2
                class="truncate"
                use:tooltip={main
                    ? `${main.path} · ${project.worktrees.length} worktrees`
                    : project.name}
            >
                {project.name}
            </h2>
            {#if main}
                <span class="worktree-row__branch mono truncate" use:tooltip={main.branch}>
                    {main.branch}
                </span>
                <button
                    type="button"
                    class="icon-btn icon-btn--inline"
                    class:copied={copiedPath === main.path}
                    use:tooltip={copiedPath === main.path ? 'Copied' : 'Copy worktree path'}
                    aria-label="Copy worktree path"
                    onclick={() => copyPath(main.path)}
                >
                    <Icon name={copiedPath === main.path ? 'check' : 'copy'} size={13} />
                </button>
            {/if}
            {#if project.historyRepo}
                <button
                    type="button"
                    class="icon-btn icon-btn--inline"
                    class:copied={copiedPath === project.historyRepo}
                    use:tooltip={copiedPath === project.historyRepo
                        ? 'Copied'
                        : 'Copy history repository path'}
                    aria-label="Copy history repository path"
                    onclick={() => copyPath(project.historyRepo!)}
                >
                    <Icon name={copiedPath === project.historyRepo ? 'check' : 'layers'} size={13} />
                </button>
            {/if}
            <button
                type="button"
                class="icon-btn icon-btn--inline"
                use:tooltip={main
                    ? 'Review and commit changes in this worktree'
                    : 'Changes are unavailable without a worktree'}
                aria-label="Review changes"
                disabled={!main}
                onclick={() => main && onOpenChanges(project, main)}
            >
                <Icon name="edit" size={13} />
            </button>
            <button
                type="button"
                class="icon-btn icon-btn--inline"
                use:tooltip={project.id ? 'Open the project history' : 'History is unavailable'}
                aria-label="Open project history"
                disabled={!project.id}
                onclick={() => onOpenGit(project)}
            >
                <Icon name="history" size={13} />
            </button>
            <button
                type="button"
                class="icon-btn icon-btn--inline"
                use:tooltip={project.id && main?.branch ? `Show ${main.branch} in Branches` : 'Branches are unavailable'}
                aria-label="Open project branches"
                disabled={!project.id || !main || !main.branch || main.branch === 'detached'}
                onclick={() => main && onOpenBranch(project, main.branch)}
            >
                <Icon name="git" size={13} />
            </button>
            {#if main}
                <GitStateChips worktree={main} />
                <SyncBadge
                    ahead={main.ahead ?? 0}
                    behind={main.behind ?? 0}
                    upstream={main.upstream}
                    onOpen={() => onOpenSync(project, main)}
                />
            {/if}
        </div>

        {#if main}
            <span class="worktree-row__meta mono faint" use:tooltip={progressTitle(main)}>
                {snaps} {snaps === 1 ? 'snap' : 'snaps'}
                {#if main.lastSnapshot}
                    · {relativeTime(main.lastSnapshot, now)}
                {/if}
                <button
                    type="button"
                    class="icon-btn icon-btn--inline"
                    use:tooltip={main.id ? 'Open timeline' : 'Timeline unavailable'}
                    aria-label="Open timeline"
                    disabled={!main.id}
                    onclick={() => onOpenTimeline(main)}
                >
                    <Icon name="clock" size={13} />
                </button>
            </span>

            <Lamp state={lifecycle} title={lifecycleTitle(main)} />

            <span class={`worktree-state worktree-state--${state}`}>
                <span class="worktree-state__label" use:tooltip={watcherTitle(main)}>
                    <span class="worktree-state__dot"></span>
                    {state}
                </span>
                {#if main && state === 'idle'}
                    <button
                        type="button"
                        class="icon-btn icon-btn--inline worktree-state__play"
                        use:tooltip={'Start watching this project and record changes immediately'}
                        aria-label="Start watching this project"
                        disabled={Boolean(activating[main.path])}
                        aria-busy={Boolean(activating[main.path])}
                        onclick={() => onActivateWorktree(main)}
                    >
                        <Icon name="play" size={10} class={activating[main.path] ? 'spin' : ''} />
                    </button>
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
</section>
