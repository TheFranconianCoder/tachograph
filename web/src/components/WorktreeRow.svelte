<script lang="ts">
    import Icon from './ui/Icon.svelte';
    import Lamp from './ui/Lamp.svelte';
    import DirtyMarker from './ui/DirtyMarker.svelte';
    import SyncBadge from './ui/SyncBadge.svelte';
    import GitStateChips from './GitStateChips.svelte';
    import { forgeCompareLink } from '../lib/forge';
    import {
        baseName,
        changeTitle,
        formatCount,
        lifecycleTitle,
        progressTitle,
        relativeTime,
        watcherTitle,
    } from '../lib/format';
    import { tooltip } from '../lib/tooltip.svelte';
    import type { Worktree } from '../lib/types';

    interface Props {
        worktree: Worktree;
        now: number;
        copiedPath: string | null;
        copyPath: (path: string) => void;
        activating: boolean;
        onActivateWorktree: () => void;
        onOpenTimeline: (worktree: Worktree) => void;
        onOpenChanges: (worktree: Worktree) => void;
        onOpenSync: () => void;
        onOpenBranch: () => void;
        remoteUrls?: Record<string, string>;
        baseBranch?: string;
    }

    const {
        worktree,
        now,
        copiedPath,
        copyPath,
        activating,
        onActivateWorktree,
        onOpenTimeline,
        onOpenChanges,
        onOpenSync,
        onOpenBranch,
        remoteUrls = {},
        baseBranch = '',
    }: Props = $props();

    const forgeRemote = $derived.by(() => {
        const upstreamRemote = worktree.upstream?.split('/')[0];
        if (upstreamRemote) return upstreamRemote;
        const remotes = Object.keys(remoteUrls);
        if (remotes.includes('origin')) return 'origin';
        return remotes[0] ?? '';
    });
    const prLink = $derived(
        baseBranch && worktree.branch && worktree.branch !== 'detached' && worktree.branch !== baseBranch
            ? forgeCompareLink(
                  remoteUrls[forgeRemote],
                  baseBranch,
                  worktree.branch,
                  Object.keys(remoteUrls)
              )
            : null
    );

    const state = $derived(worktree.watcher || worktree.state || 'ready');
    const lifecycle = $derived(
        worktree.setupState === 'error'
            ? 'error'
            : worktree.setupState === 'ok'
              ? 'ok'
              : 'none'
    );
    const snaps = $derived(worktree.snapshots ?? 0);
    const branchAvailable = $derived(Boolean(worktree.branch) && worktree.branch !== 'detached');
    const branchTitle = $derived(
        branchAvailable ? `Show ${worktree.branch} in Branches` : 'Detached HEAD has no branch'
    );
</script>

<li class="worktree-row">
    <DirtyMarker dirty={worktree.dirty ?? false} />
    <div class="worktree-row__main">
        <span class="worktree-row__name truncate" use:tooltip={worktree.path}>
            {baseName(worktree.path)}
        </span>
        <span class="worktree-row__branch mono truncate" use:tooltip={worktree.branch}>
            {worktree.branch}
        </span>
        <GitStateChips {worktree} />
        <button
            type="button"
            class="icon-btn icon-btn--inline"
            class:copied={copiedPath === worktree.path}
            use:tooltip={copiedPath === worktree.path ? 'Copied' : 'Copy worktree path'}
            aria-label="Copy worktree path"
            onclick={() => copyPath(worktree.path)}
        >
            <Icon name={copiedPath === worktree.path ? 'check' : 'copy'} size={13} />
        </button>
        <button
            type="button"
            class="icon-btn icon-btn--inline"
            use:tooltip={'Review and commit changes in this worktree'}
            aria-label="Review changes"
            onclick={() => onOpenChanges(worktree)}
        >
            <Icon name="edit" size={13} />
        </button>
        {#if prLink}
            <a
                class="icon-btn icon-btn--inline"
                href={prLink.url}
                target="_blank"
                rel="noreferrer"
                aria-label={`Open ${prLink.provider} ${prLink.shortLabel}`}
                use:tooltip={`Open ${prLink.provider} ${prLink.shortLabel}`}
            >
                <Icon name="pull-request" size={13} />
            </a>
        {/if}
        <SyncBadge
            ahead={worktree.ahead ?? 0}
            behind={worktree.behind ?? 0}
            upstream={worktree.upstream}
            onOpen={onOpenSync}
        />
        <button
            type="button"
            class="icon-btn icon-btn--inline"
            use:tooltip={branchTitle}
            aria-label={branchTitle}
            disabled={!branchAvailable}
            onclick={onOpenBranch}
        >
            <Icon name="git" size={13} />
        </button>
    </div>

    <span class="worktree-row__meta mono faint" use:tooltip={progressTitle(worktree)}>
        {#if worktree.stats}
            <span class="worktree-row__stats" use:tooltip={changeTitle(worktree.stats)}>
                <span class="diff-added">+{formatCount(worktree.stats.added)}</span>
                <span class="diff-deleted">-{formatCount(worktree.stats.deleted)}</span>
            </span>
            <span class="diff-sep">·</span>
        {/if}
        {snaps} {snaps === 1 ? 'snap' : 'snaps'}
        {#if worktree.lastSnapshot}
            · {relativeTime(worktree.lastSnapshot, now)}
        {/if}
        <button
            type="button"
            class="icon-btn icon-btn--inline"
            use:tooltip={worktree.id ? 'Open timeline' : 'Timeline unavailable'}
            aria-label="Open timeline"
            disabled={!worktree.id}
            onclick={() => onOpenTimeline(worktree)}
        >
            <Icon name="clock" size={13} />
        </button>
    </span>

    <Lamp state={lifecycle} title={lifecycleTitle(worktree)} />

    <span class={`worktree-state worktree-state--${state}`}>
        <span class="worktree-state__label" use:tooltip={watcherTitle(worktree)}>
            <span class="worktree-state__dot"></span>
            {state}
        </span>
        {#if state === 'idle'}
            <button
                type="button"
                class="icon-btn icon-btn--inline worktree-state__play"
                use:tooltip={'Start watching this project and record changes immediately'}
                aria-label="Start watching this project"
                disabled={activating}
                aria-busy={activating}
                onclick={onActivateWorktree}
            >
                <Icon name="play" size={10} class={activating ? 'spin' : ''} />
            </button>
        {/if}
    </span>
</li>
