<script lang="ts">
    import { Alert, Button, Checkbox, Icon, IconButton, Input, Tooltip } from 'tool-roll';

    import type { WorktreeSetup } from '../lib/types';

    interface Props {
        setup: WorktreeSetup | null;
        onSave: (copy: string[], overwrite: boolean) => Promise<void>;
        onApply: () => Promise<{ worktrees: number; copied: number; errors: string[] }>;
    }

    const { setup, onSave, onApply }: Props = $props();

    const defaults = ['.env', '.env.local', '.env.*.local'];

    let patterns = $state<string[]>([...defaults]);
    let overwrite = $state(false);
    let dirty = $state(false);
    let saving = $state(false);
    let applying = $state(false);
    let error = $state<string | null>(null);
    let message = $state<string | null>(null);
    let lastSignature = '';

    const runRules = $derived(setup?.run ?? []);

    $effect(() => {
        const signature = JSON.stringify(setup ?? null);
        if (signature === lastSignature) return;
        lastSignature = signature;
        if (dirty) return;
        if (setup) {
            patterns = setup.copy.map(rule => rule.path);
            overwrite = setup.copy.some(rule => rule.overwrite);
        } else {
            patterns = [...defaults];
            overwrite = false;
        }
    });

    function markDirty(): void {
        dirty = true;
        error = null;
        message = null;
    }

    function addPattern(): void {
        patterns = [...patterns, ''];
        markDirty();
    }

    function removePattern(index: number): void {
        patterns = patterns.filter((_, position) => position !== index);
        markDirty();
    }

    async function save(): Promise<void> {
        if (saving || applying) return;
        saving = true;
        error = null;
        message = null;
        try {
            const cleaned = Array.from(
                new Set(
                    patterns
                        .map(pattern => pattern.trim())
                        .filter(pattern => pattern.length > 0)
                )
            );
            await onSave(cleaned, overwrite);
            patterns = cleaned;
            dirty = false;
            message = 'Saved. New worktrees use these copy rules.';
        } catch (cause) {
            error = cause instanceof Error ? cause.message : 'could not save the copy rules';
        } finally {
            saving = false;
        }
    }

    async function apply(): Promise<void> {
        if (saving || applying || dirty) return;
        applying = true;
        error = null;
        message = null;
        try {
            const result = await onApply();
            const files = `${result.copied} file${result.copied === 1 ? '' : 's'}`;
            const worktrees = `${result.worktrees} worktree${result.worktrees === 1 ? '' : 's'}`;
            message = `Copied ${files} into ${worktrees}.`;
            if (result.errors.length > 0) {
                error = `${result.errors.length} worktree(s) failed: ${result.errors[0]}`;
            }
        } catch (cause) {
            error = cause instanceof Error ? cause.message : 'could not apply the copy rules';
        } finally {
            applying = false;
        }
    }
</script>

<details class="collapsible-card">
    <summary class="collapsible-card__head">
        <span class="collapsible-card__title">Worktree setup</span>
        <span class="collapsible-card__count tr-mono">{patterns.length} copies</span>
        <span class="collapsible-card__caret"><Icon name="chevron-right" size={14} /></span>
    </summary>
    <div class="collapsible-card__body">
        <p class="hint">
            Files copied from the main worktree into every new worktree. Patterns are relative and
            support <code>*</code>, <code>?</code> and <code>[]</code>; a pattern without a match is
            skipped.
        </p>

        <ul class="setup-list">
            {#each patterns as _, index (index)}
                <li class="setup-row">
                    <label class="tr-sr-only" for={`setup-pattern-${index}`}>
                        Copy pattern {index + 1}
                    </label>
                    <Input
                        id={`setup-pattern-${index}`}
                        placeholder=".env or config/*.local"
                        bind:value={patterns[index]}
                        oninput={markDirty}
                        disabled={saving || applying}
                        mono
                    />
                    <Tooltip text="Remove pattern">
                        <IconButton
                            icon="trash"
                            label="Remove pattern"
                            size="sm"
                            disabled={saving || applying}
                            onclick={() => removePattern(index)}
                        />
                    </Tooltip>
                </li>
            {/each}
        </ul>

        {#if patterns.length === 0}
            <p class="hint">No files are copied into new worktrees.</p>
        {/if}

        <div class="setup-actions">
            <Button variant="ghost" size="sm" disabled={saving || applying} onclick={addPattern}>
                <Icon name="plus" size={14} />
                Add pattern
            </Button>
            <span onchange={markDirty}>
                <Checkbox bind:checked={overwrite} disabled={saving || applying}>
                    Overwrite existing files
                </Checkbox>
            </span>
            <span class="setup-spacer"></span>
            <Tooltip
                text={dirty
                    ? 'Save the copy rules first'
                    : 'Copy missing files into existing worktrees'}
            >
                <Button
                    variant="ghost"
                    size="sm"
                    loading={applying}
                    disabled={saving || dirty}
                    onclick={apply}
                >
                    Apply to existing
                </Button>
            </Tooltip>
            <Button
                variant="primary"
                size="sm"
                loading={saving}
                disabled={applying || !dirty}
                onclick={save}
            >
                Save
            </Button>
        </div>

        {#if message}
            <Alert tone="success">{message}</Alert>
        {/if}
        {#if error}
            <Alert tone="danger">{error}</Alert>
        {/if}

        {#if runRules.length > 0}
            <p class="hint">
                Setup commands stay in <span class="tr-mono">config.yaml</span>:
                <span class="tr-mono">{runRules.map(rule => rule.command).join(' · ')}</span>
            </p>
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

    .collapsible-card__head:hover .collapsible-card__title,
    .collapsible-card__head:hover .collapsible-card__caret {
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
        margin-left: auto;
        color: var(--tr-faint);
        font-size: 11px;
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
        max-width: 46rem;
        margin: 0;
        color: var(--tr-muted);
        font-size: 12px;
        line-height: 1.5;
    }

    .hint code {
        font-family: var(--tr-font-mono);
        font-size: 10.5px;
    }

    .setup-list {
        display: flex;
        flex-direction: column;
        gap: 6px;
        margin: 0;
        padding: 0;
        list-style: none;
    }

    .setup-row {
        display: flex;
        align-items: center;
        gap: 6px;
    }

    .setup-actions {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: 10px;
    }

    .setup-spacer {
        flex: 1;
    }
</style>
