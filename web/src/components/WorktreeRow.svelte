<script lang="ts">
    import { Button, Icon, IconButton, Tooltip } from 'tool-roll';
    import Lamp from './ui/Lamp.svelte';
    import DirtyMarker from './ui/DirtyMarker.svelte';
    import SyncBadge from './ui/SyncBadge.svelte';
    import GitStateChips from './GitStateChips.svelte';
    import { forgeCompareLink } from '../lib/forge';
    import {
        baseName,
        formatCount,
        lifecycleTitle,
        relativeTime,
        watcherTitle,
    } from '../lib/format';
    import { tooltipAttachment } from '../lib/tooltip.svelte';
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
        <span class="worktree-row__name" {@attach tooltipAttachment(() => (worktree.path))}>
            {baseName(worktree.path)}
        </span>
        <span class="worktree-row__branch mono" {@attach tooltipAttachment(() => (worktree.branch))}>
            {worktree.branch}
        </span>
        <GitStateChips {worktree} />
        <Tooltip text={copiedPath === worktree.path ? 'Copied' : 'Copy worktree path'}>
            <IconButton
                icon={copiedPath === worktree.path ? 'check' : 'copy'}
                label="Copy worktree path"
                size="sm"
                onclick={() => copyPath(worktree.path)}
            />
        </Tooltip>
        <Tooltip text="Review and commit changes in this worktree">
            <IconButton
                icon="edit"
                label="Review changes"
                size="sm"
                onclick={() => onOpenChanges(worktree)}
            />
        </Tooltip>
        {#if prLink}
            <Tooltip text={`Open ${prLink.provider} ${prLink.shortLabel}`}>
                <a
                    class="pr-link"
                    href={prLink.url}
                    target="_blank"
                    rel="noreferrer"
                    aria-label={`Open ${prLink.provider} ${prLink.shortLabel}`}
                >
                    <Icon name="pull-request" size={13} />
                </a>
            </Tooltip>
        {/if}
        <SyncBadge
            ahead={worktree.ahead ?? 0}
            behind={worktree.behind ?? 0}
            upstream={worktree.upstream}
            onOpen={onOpenSync}
        />
        <Tooltip text={branchTitle}>
            <IconButton
                icon="branch"
                label="Open project branches"
                size="sm"
                disabled={!branchAvailable}
                onclick={onOpenBranch}
            />
        </Tooltip>
    </div>

    <span class="worktree-row__meta mono faint">
        {#if worktree.stats}
            <span class="worktree-row__stats">
                <span class="diff-added">+{formatCount(worktree.stats.added)}</span>
                <span class="diff-deleted">-{formatCount(worktree.stats.deleted)}</span>
            </span>
            <span class="diff-sep">·</span>
        {/if}
        {snaps} {snaps === 1 ? 'snap' : 'snaps'}
        {#if worktree.lastSnapshot}
            · {relativeTime(worktree.lastSnapshot, now)}
        {/if}
        <Tooltip text={worktree.id ? 'Open timeline' : 'Timeline unavailable'}>
            <IconButton
                icon="clock"
                label="Open timeline"
                size="sm"
                disabled={!worktree.id}
                onclick={() => onOpenTimeline(worktree)}
            />
        </Tooltip>
    </span>

    <Lamp state={lifecycle} title={lifecycleTitle(worktree)} />

    <span class={`worktree-state worktree-state--${state}`}>
        <Tooltip text={watcherTitle(worktree)}>
            <span class="worktree-state__label">
                <span class="worktree-state__dot"></span>
                {state}
            </span>
        </Tooltip>
        {#if state === 'idle'}
            <Tooltip text="Start watching this project and record changes immediately">
                <Button
                    variant="ghost"
                    size="sm"
                    class="state-play"
                    loading={activating}
                    ariaLabel="Start watching this project"
                    onclick={onActivateWorktree}
                >
                    <Icon name="play" size={13} />
                </Button>
            </Tooltip>
        {/if}
    </span>
</li>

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

    .pr-link {
        display: inline-flex;
        align-items: center;
        justify-content: center;
        align-self: center;
        width: 25px;
        height: 25px;
        flex: none;
        border-radius: var(--tr-radius-sm);
        color: var(--tr-faint);
        transition:
            background 0.14s var(--tr-ease),
            color 0.14s var(--tr-ease);
    }

    .pr-link:hover {
        background: var(--tr-bg-hover);
        color: var(--tr-ink);
    }

    .pr-link:focus-visible {
        outline: 2px solid var(--tr-accent);
        outline-offset: 2px;
    }
</style>
