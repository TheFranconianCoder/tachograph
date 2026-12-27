<script lang="ts">
    import { Alert, Button, Icon, IconButton, Input, Tooltip } from 'tool-roll';

    interface Props {
        roots: string[];
        patterns: string[];
        busy: boolean;
        addingRoot: boolean;
        addingPattern: boolean;
        scanning: boolean;
        rootInput: string;
        patternInput: string;
        actionError: string | null;
        scanError: string | null;
        onAdd: () => void;
        onRemove: (path: string) => void;
        onAddPattern: () => void;
        onRemovePattern: (pattern: string) => void;
        onScan: () => void;
    }

    let {
        roots,
        patterns,
        busy,
        addingRoot,
        addingPattern,
        scanning,
        rootInput = $bindable(''),
        patternInput = $bindable(''),
        actionError,
        scanError,
        onAdd,
        onRemove,
        onAddPattern,
        onRemovePattern,
        onScan,
    }: Props = $props();

    function submit(event: SubmitEvent): void {
        event.preventDefault();
        onAdd();
    }

    function submitPattern(event: SubmitEvent): void {
        event.preventDefault();
        onAddPattern();
    }
</script>

<details class="collapsible-card">
    <summary class="collapsible-card__head">
        <span class="collapsible-card__title">Roots</span>
        <span class="collapsible-card__count tr-mono">{roots.length}</span>
        <span class="collapsible-card__caret"><Icon name="chevron-right" size={14} /></span>
    </summary>
    <div class="collapsible-card__body">
        {#if roots.length === 0}
            <p class="hint">
                No roots configured. A root is a directory Tachograph scans for repositories and
                worktrees.
            </p>
        {:else}
            <ul class="path-list">
                {#each roots as root (root)}
                    <li class="path-row">
                        <span class="path-row__main">
                            <span class="path-row__value tr-mono truncate" title={root}>{root}</span>
                        </span>
                        <Tooltip text="Remove root">
                            <IconButton
                                icon="trash"
                                label="Remove root"
                                size="sm"
                                disabled={busy}
                                onclick={() => onRemove(root)}
                            />
                        </Tooltip>
                    </li>
                {/each}
            </ul>
        {/if}

        <form class="inline-form" onsubmit={submit}>
            <label class="tr-sr-only" for="tachograph-root-path">Root path</label>
            <Input
                id="tachograph-root-path"
                placeholder="/home/you/Code"
                bind:value={rootInput}
                disabled={busy}
            />
            <Button
                type="submit"
                variant="primary"
                size="sm"
                loading={addingRoot}
                disabled={busy || !rootInput.trim()}
            >
                <Icon name="plus" size={14} />
                Add
            </Button>
        </form>

        <div class="root-actions">
            <Button variant="ghost" size="sm" loading={scanning} disabled={busy} onclick={onScan}>
                <Icon name="refresh" size={14} />
                Scan now
            </Button>
        </div>

        <div class="pattern-block">
            <div class="pattern-head">
                <h3>Worktree patterns</h3>
                <span class="collapsible-card__count tr-mono">{patterns.length}</span>
            </div>
            <p class="hint">
                Globs for worktrees outside the roots, e.g. <code>~/worktrees/*</code>.
            </p>
            {#if patterns.length > 0}
                <ul class="path-list pattern-list">
                    {#each patterns as pattern (pattern)}
                        <li class="path-row">
                            <span class="path-row__main">
                                <span class="path-row__value tr-mono truncate" title={pattern}>
                                    {pattern}
                                </span>
                            </span>
                            <Tooltip text="Remove pattern">
                                <IconButton
                                    icon="trash"
                                    label="Remove pattern"
                                    size="sm"
                                    disabled={busy}
                                    onclick={() => onRemovePattern(pattern)}
                                />
                            </Tooltip>
                        </li>
                    {/each}
                </ul>
            {/if}
            <form class="inline-form" onsubmit={submitPattern}>
                <label class="tr-sr-only" for="tachograph-worktree-pattern">Worktree pattern</label>
                <Input
                    id="tachograph-worktree-pattern"
                    placeholder="~/worktrees/*"
                    bind:value={patternInput}
                    disabled={busy}
                />
                <Button
                    type="submit"
                    variant="primary"
                    size="sm"
                    loading={addingPattern}
                    disabled={busy || !patternInput.trim()}
                >
                    <Icon name="plus" size={14} />
                    Add
                </Button>
            </form>
        </div>

        {#if actionError}
            <Alert tone="danger">{actionError}</Alert>
        {/if}
        {#if scanError}
            <Alert tone="danger">{scanError}</Alert>
        {/if}
    </div>
</details>

<style>
    .collapsible-card {
        min-width: 0;
        border: 1px solid var(--tr-line);
        border-radius: var(--tr-radius-lg);
        background: var(--tr-bg-elevated);
        box-shadow: var(--tr-shadow-1);
    }

    .collapsible-card__head {
        display: flex;
        align-items: center;
        gap: 8px;
        padding: 12px 14px;
        list-style: none;
        cursor: pointer;
        user-select: none;
    }

    .collapsible-card__head::-webkit-details-marker {
        display: none;
    }

    .collapsible-card__head::marker {
        content: '';
    }

    .collapsible-card__head:hover .collapsible-card__caret,
    .collapsible-card__head:hover .collapsible-card__title {
        color: var(--tr-ink);
    }

    .collapsible-card[open] .collapsible-card__head {
        border-bottom: 1px solid var(--tr-line);
    }

    .collapsible-card__title {
        color: var(--tr-ink);
        font-size: 13px;
        font-weight: 650;
        letter-spacing: -0.01em;
    }

    .collapsible-card__count {
        color: var(--tr-faint);
        font-size: 11px;
        margin-left: auto;
    }

    .collapsible-card__caret {
        display: inline-flex;
        flex: none;
        align-items: center;
        color: var(--tr-muted);
        transition: transform 0.14s var(--tr-ease);
    }

    .collapsible-card[open] .collapsible-card__caret {
        transform: rotate(90deg);
    }

    .collapsible-card__body {
        display: flex;
        flex-direction: column;
        gap: 10px;
        padding: 14px;
    }

    .hint {
        margin: 0;
        color: var(--tr-muted);
        font-size: 12px;
        line-height: 1.5;
    }

    .hint code {
        font-family: var(--tr-font-mono);
        font-size: 10.5px;
    }

    .path-list {
        display: flex;
        flex-direction: column;
        gap: 2px;
        margin: 0;
        padding: 0;
        list-style: none;
    }

    .path-row {
        display: flex;
        align-items: center;
        gap: 8px;
        min-width: 0;
        padding: 3px 2px 3px 6px;
        border-radius: var(--tr-radius-sm);
        transition: background 0.14s var(--tr-ease);
    }

    .path-row:hover {
        background: var(--tr-bg-hover);
    }

    .path-row__main {
        display: flex;
        flex: 1 1 auto;
        min-width: 0;
    }

    .path-row__value {
        min-width: 0;
        color: var(--tr-ink-2);
        font-size: 11.5px;
    }

    .inline-form {
        display: flex;
        align-items: center;
        gap: 6px;
    }

    .root-actions {
        display: flex;
        align-items: center;
        gap: 6px;
    }

    .pattern-block {
        padding-top: 12px;
        border-top: 1px solid var(--tr-line);
    }

    .pattern-head {
        display: flex;
        align-items: baseline;
        justify-content: space-between;
        gap: 8px;
    }

    .pattern-head h3 {
        margin: 0;
        color: var(--tr-ink);
        font-size: 12px;
        font-weight: 650;
        letter-spacing: 0.02em;
    }

    .pattern-head + .hint {
        margin: 2px 0 8px;
        font-size: 11px;
        line-height: 1.45;
    }

    .pattern-list {
        margin-bottom: 8px;
    }
</style>
