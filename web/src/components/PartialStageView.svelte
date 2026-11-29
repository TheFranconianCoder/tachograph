<script lang="ts">
    import Icon from './ui/Icon.svelte';
    import {
        applyFilePatch,
        fetchFilePatch,
    } from '../lib/git';
    import type { GitFilePatch, GitHunkSelection, GitOperation, GitPatchHunk } from '../lib/git';

    interface Props {
        worktree: string;
        file: string;
        staged: boolean;
        revision: number;
        operations: GitOperation[];
        onClose: () => void;
        onStarted: (id: string) => void;
    }

    const { worktree, file, staged, revision, operations, onClose, onStarted }: Props = $props();

    const terminalStates = new Set(['succeeded', 'failed', 'rejected', 'conflicted', 'cancelled']);

    let patch = $state<GitFilePatch | null>(null);
    let loading = $state(true);
    let error = $state('');
    let selection = $state<string[]>([]);
    let submitting = $state(false);
    let pendingOperation = $state('');
    let operationError = $state('');
    let operationOutput = $state('');
    let reload = $state(0);

    const busy = $derived(submitting || pendingOperation !== '');
    const action = $derived(staged ? 'Unstage' : 'Stage');
    const selectedCount = $derived(selection.length);
    const canApply = $derived(
        selectedCount > 0 && !busy && !loading && Boolean(patch) && !patch?.unsupported
    );

    function key(hunk: GitPatchHunk, line: number): string {
        return `${hunk.index}:${line}`;
    }

    function changeLines(hunk: GitPatchHunk): number[] {
        return hunk.lines
            .filter(line => line.kind === 'add' || line.kind === 'del')
            .map(line => line.index);
    }

    function isSelected(hunk: GitPatchHunk, line: number): boolean {
        return selection.includes(key(hunk, line));
    }

    function toggleLine(hunk: GitPatchHunk, line: number): void {
        const item = key(hunk, line);
        selection = selection.includes(item)
            ? selection.filter(value => value !== item)
            : [...selection, item];
    }

    function hunkSelected(hunk: GitPatchHunk): boolean {
        const lines = changeLines(hunk);
        return lines.length > 0 && lines.every(line => isSelected(hunk, line));
    }

    function hunkPartial(hunk: GitPatchHunk): boolean {
        const lines = changeLines(hunk);
        return lines.some(line => isSelected(hunk, line)) && !lines.every(line => isSelected(hunk, line));
    }

    function toggleHunk(hunk: GitPatchHunk, checked: boolean): void {
        const keys = changeLines(hunk).map(line => key(hunk, line));
        selection = checked
            ? [...new Set([...selection, ...keys])]
            : selection.filter(value => !keys.includes(value));
    }

    function selectAll(): void {
        if (!patch) return;
        selection = patch.hunks.flatMap(hunk => changeLines(hunk).map(line => key(hunk, line)));
    }

    function clearSelection(): void {
        selection = [];
    }

    function selectedHunks(): GitHunkSelection[] {
        if (!patch) return [];
        const grouped: GitHunkSelection[] = [];
        for (const hunk of patch.hunks) {
            const lines = changeLines(hunk).filter(line => isSelected(hunk, line));
            if (lines.length > 0) grouped.push({ hunk: hunk.index, lines });
        }
        return grouped;
    }

    $effect(() => {
        const currentFile = file;
        const currentStaged = staged;
        const currentRevision = revision;
        const currentReload = reload;
        void currentRevision;
        void currentReload;
        let cancelled = false;
        loading = true;
        error = '';
        operationError = '';
        void fetchFilePatch(worktree, currentFile, currentStaged)
            .then(result => {
                if (cancelled) return;
                patch = result;
                selection = [];
            })
            .catch(cause => {
                if (!cancelled) {
                    patch = null;
                    selection = [];
                    error =
                        cause instanceof Error ? cause.message : 'could not load the file patch';
                }
            })
            .finally(() => {
                if (!cancelled) loading = false;
            });
        return () => {
            cancelled = true;
        };
    });

    function submit(): void {
        if (!patch || !canApply) return;
        submitting = true;
        operationError = '';
        operationOutput = '';
        void applyFilePatch(worktree, patch.file, staged, patch.fingerprint, selectedHunks())
            .then(result => {
                pendingOperation = result.operation.id;
                onStarted(result.operation.id);
            })
            .catch(cause => {
                submitting = false;
                operationError =
                    cause instanceof Error ? cause.message : 'could not start partial staging';
            });
    }

    $effect(() => {
        const id = pendingOperation;
        if (!id) return;
        const operation = operations.find(item => item.id === id);
        if (!operation || !terminalStates.has(operation.state)) return;
        pendingOperation = '';
        submitting = false;
        operationOutput = (operation.output ?? '').trim();
        if (operation.state === 'succeeded') {
            operationError = '';
            selection = [];
            return;
        }
        operationError = operation.error || operation.output || operation.state;
    });
</script>

<div class="partial-view">
    <div class="partial-head">
        <div class="partial-title">
            <span class="faint">{action} selected lines</span>
            <span class="mono faint truncate" title={file}>{file}</span>
            {#if staged}
                <span class="chip chip--accent">staged side</span>
            {/if}
        </div>
        <div class="partial-tools">
            <button
                type="button"
                class="btn btn--ghost btn--sm"
                onclick={() => (reload += 1)}
                disabled={loading || busy}
            >
                Reload
            </button>
            <button type="button" class="btn btn--ghost btn--sm" onclick={selectAll} disabled={loading || busy}>
                Select all
            </button>
            <button
                type="button"
                class="btn btn--ghost btn--sm"
                onclick={clearSelection}
                disabled={loading || busy || selectedCount === 0}
            >
                Clear
            </button>
            <button type="button" class="icon-btn" aria-label="Close partial staging" onclick={onClose}>
                <Icon name="close" size={16} />
            </button>
        </div>
    </div>

    {#if loading}
        <p class="muted pane-note">Loading the file patch…</p>
    {:else if error}
        <div class="partial-notice">
            <p class="notice notice--error">{error}</p>
        </div>
    {:else if patch}
        {#if patch.unsupported}
            <div class="partial-notice">
                <p class="notice notice--warn">
                    <Icon name="warning" size={13} />
                    {patch.unsupported}. Use the whole-file action for this change.
                </p>
            </div>
        {:else if patch.hunks.length === 0}
            <p class="muted partial-note">No remaining changes on this side.</p>
        {:else}
            <div class="hunk-scroll">
                {#each patch.hunks as hunk (hunk.index)}
                    <section class="hunk" class:has-selection={hunkSelected(hunk)}>
                        <label class="hunk-head">
                            <input
                                type="checkbox"
                                checked={hunkSelected(hunk)}
                                disabled={busy}
                                onchange={event =>
                                    toggleHunk(hunk, event.currentTarget.checked)}
                            />
                            <span class="mono hunk-title">{hunk.header}</span>
                            {#if hunkPartial(hunk)}
                                <span class="chip">partial</span>
                            {/if}
                        </label>
                        <div class="hunk-lines">
                            {#each hunk.lines as line (line.index)}
                                {#if line.kind === 'add' || line.kind === 'del'}
                                    <label
                                        class={`patch-line patch-line--${line.kind}`}
                                        class:selected={isSelected(hunk, line.index)}
                                        class:busy
                                    >
                                        <input
                                            type="checkbox"
                                            checked={isSelected(hunk, line.index)}
                                            disabled={busy}
                                            onchange={() => toggleLine(hunk, line.index)}
                                        />
                                        <span class="line-number mono">
                                            {line.oldLine ?? ''}
                                        </span>
                                        <span class="line-number mono">
                                            {line.newLine ?? ''}
                                        </span>
                                        <span class="line-sign">{line.kind === 'add' ? '+' : '-'}</span>
                                        <span class="line-text mono">{line.text || ' '}</span>
                                    </label>
                                {:else if line.kind === 'context'}
                                    <div class="patch-line patch-line--context">
                                        <span class="line-check"></span>
                                        <span class="line-number mono">{line.oldLine ?? ''}</span>
                                        <span class="line-number mono">{line.newLine ?? ''}</span>
                                        <span class="line-sign"> </span>
                                        <span class="line-text mono">{line.text || ' '}</span>
                                    </div>
                                {:else}
                                    <div class="patch-line patch-line--nonewline">
                                        <span class="line-check"></span>
                                        <span class="line-text mono">{line.text || '\\ No newline at end of file'}</span>
                                    </div>
                                {/if}
                            {/each}
                        </div>
                    </section>
                {/each}
            </div>
        {/if}
    {/if}

    {#if operationOutput && operationError === ''}
        <p class="muted partial-output mono">{operationOutput}</p>
    {/if}
    {#if operationError}
        <p class="notice notice--error partial-output">{operationError}</p>
    {/if}

    <div class="partial-foot">
        <span class="faint">
            {selectedCount}
            {selectedCount === 1 ? 'line' : 'lines'} selected
        </span>
        <div class="partial-actions">
            <button type="button" class="btn btn--ghost btn--sm" onclick={onClose} disabled={busy}>
                Close
            </button>
            <button type="button" class="btn btn--primary btn--sm" onclick={submit} disabled={!canApply}>
                {#if busy}
                    Working…
                {:else}
                    {action} {selectedCount} {selectedCount === 1 ? 'line' : 'lines'}
                {/if}
            </button>
        </div>
    </div>
</div>

<style>
    .partial-view {
        display: flex;
        flex: 1;
        flex-direction: column;
        gap: 8px;
        min-height: 0;
        margin-top: 6px;
    }

    .partial-head {
        display: flex;
        flex-wrap: wrap;
        gap: 8px;
        align-items: center;
        justify-content: space-between;
        padding: 6px 9px;
        border: 1px solid var(--line);
        border-radius: var(--radius-sm);
        background: var(--bg);
    }

    .partial-title,
    .partial-tools {
        display: flex;
        flex-wrap: wrap;
        gap: 7px;
        align-items: center;
        min-width: 0;
        font-size: 11px;
    }

    .partial-note,
    .partial-output {
        margin: 0 2px;
        font-size: 10px;
        white-space: pre-wrap;
    }

    .partial-notice {
        padding: 4px 2px;
    }

    .partial-notice .notice {
        display: flex;
        gap: 6px;
        align-items: flex-start;
        margin: 0;
    }

    .hunk-scroll {
        flex: 1;
        min-height: 0;
        overflow: auto;
        border: 1px solid var(--line);
        border-radius: var(--radius-sm);
        background: var(--bg);
    }

    .hunk {
        border-bottom: 1px solid var(--line);
    }

    .hunk:last-child {
        border-bottom: 0;
    }

    .hunk.has-selection {
        box-shadow: inset 3px 0 0 var(--accent);
    }

    .hunk-head {
        display: flex;
        position: sticky;
        top: 0;
        z-index: 1;
        gap: 8px;
        align-items: center;
        padding: 5px 9px;
        border-bottom: 1px solid var(--line);
        background: var(--bg-raised, var(--bg));
        cursor: pointer;
    }

    .hunk-title {
        min-width: 0;
        overflow: hidden;
        color: var(--info);
        font-size: 10px;
        text-overflow: ellipsis;
        white-space: nowrap;
    }

    .hunk-lines {
        display: flex;
        flex-direction: column;
    }

    .patch-line {
        display: grid;
        grid-template-columns: 22px 42px 42px 16px minmax(0, 1fr);
        gap: 0;
        align-items: start;
        min-height: 20px;
        color: var(--ink-2);
        font-size: 12px;
        line-height: 1.5;
    }

    .patch-line--context {
        grid-template-columns: 22px 42px 42px 16px minmax(0, 1fr);
    }

    .patch-line--nonewline {
        grid-template-columns: 22px minmax(0, 1fr);
        color: var(--faint);
        font-size: 10px;
        font-style: italic;
    }

    .patch-line input[type='checkbox'] {
        margin: 3px 0 0 5px;
    }

    .patch-line--add {
        background: color-mix(in srgb, var(--success) 7%, transparent);
        color: var(--success);
    }

    .patch-line--del {
        background: color-mix(in srgb, var(--danger) 7%, transparent);
        color: var(--danger);
    }

    .patch-line.selected {
        background: var(--accent-soft);
    }

    .patch-line.busy {
        cursor: default;
    }

    label.patch-line {
        cursor: pointer;
    }

    .line-check {
        width: 22px;
    }

    .line-number {
        padding-right: 6px;
        color: var(--faint);
        font-size: 9.5px;
        text-align: right;
        user-select: none;
    }

    .line-sign {
        color: var(--faint);
        text-align: center;
        user-select: none;
    }

    .patch-line--add .line-sign {
        color: var(--success);
    }

    .patch-line--del .line-sign {
        color: var(--danger);
    }

    .line-text {
        padding-right: 10px;
        white-space: pre-wrap;
        overflow-wrap: anywhere;
    }

    .partial-foot {
        display: flex;
        flex: none;
        flex-wrap: wrap;
        gap: 8px;
        align-items: center;
        justify-content: space-between;
        font-size: 11px;
    }

    .partial-actions {
        display: flex;
        gap: 7px;
    }
</style>
