<script lang="ts">
    import { Alert, Button, Checkbox, Dialog } from 'tool-roll';
    import { fetchPushAllPreview, pushAllWorktrees } from '../lib/git';
    import type { GitOperation, GitPushAllPreview, GitPushCandidate } from '../lib/git';
    import { baseName } from '../lib/format';

    interface Props {
        projectID: string;
        operations: GitOperation[];
        onClose: () => void;
        onFinished: () => void;
    }

    const { projectID, operations, onClose, onFinished }: Props = $props();

    const terminalStates = new Set(['succeeded', 'failed', 'rejected', 'conflicted', 'cancelled']);

    let preview = $state<GitPushAllPreview | null>(null);
    let selected = $state<string[]>([]);
    let loading = $state(true);
    let error = $state('');
    let output = $state('');
    let submitting = $state(false);
    let pendingOperation = $state('');

    const busy = $derived(submitting || pendingOperation !== '');
    const eligible = $derived((preview?.worktrees ?? []).filter(item => item.eligible));
    const canPush = $derived(!loading && !busy && selected.length > 0);

    function close(): void {
        if (!busy) onClose();
    }

    function toggleCandidate(path: string, checked: boolean): void {
        if (checked) {
            if (!selected.includes(path)) selected = [...selected, path];
            return;
        }
        selected = selected.filter(item => item !== path);
    }

    function candidateLabel(item: GitPushCandidate): string {
        return item.branch || 'detached HEAD';
    }

    function actionLabel(item: GitPushCandidate): string {
        if (item.action === 'publish') return 'publish';
        if (item.action === 'push') return 'push';
        return 'blocked';
    }

    $effect(() => {
        let cancelled = false;
        loading = true;
        error = '';
        void fetchPushAllPreview(projectID)
            .then(result => {
                if (cancelled) return;
                preview = result;
                // Every clean worktree starts selected; the checkboxes are the
                // per-branch confirmation before anything is pushed.
                selected = result.worktrees.filter(item => item.eligible).map(item => item.path);
            })
            .catch(cause => {
                if (!cancelled) {
                    preview = null;
                    error =
                        cause instanceof Error
                            ? cause.message
                            : 'could not inspect the project worktrees';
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
        if (!canPush) return;
        submitting = true;
        error = '';
        output = '';
        void pushAllWorktrees(projectID, selected)
            .then(result => {
                pendingOperation = result.operation.id;
            })
            .catch(cause => {
                submitting = false;
                error =
                    cause instanceof Error ? cause.message : 'could not start the batch push';
            });
    }

    $effect(() => {
        const id = pendingOperation;
        if (!id) return;
        const operation = operations.find(item => item.id === id);
        if (!operation || !terminalStates.has(operation.state)) return;
        pendingOperation = '';
        submitting = false;
        output = (operation.output ?? '').trim();
        onFinished();
        if (operation.state === 'succeeded') {
            onClose();
            return;
        }
        error = operation.error || operation.output || operation.state;
    });
</script>

<Dialog
    open={true}
    title="Push all clean worktrees"
    description="Choose the branches to push"
    width="600px"
    onClose={close}
>
    <div class="push-body">
        {#if loading}
            <p class="muted note">Inspecting the worktrees…</p>
        {:else if preview}
            <p class="muted note">
                Only clean worktrees are offered. Each selected branch is pushed on its own; a
                rejected branch leaves the remote untouched and does not stop the others.
                Tachograph never force-pushes.
            </p>

            <div class="list-head">
                <span class="faint">
                    {eligible.length} of {preview.worktrees.length}
                    {preview.worktrees.length === 1 ? 'worktree' : 'worktrees'} ready
                </span>
                {#if preview.remotes.length > 0}
                    <span class="faint mono">remotes: {preview.remotes.join(', ')}</span>
                {/if}
            </div>

            {#if preview.worktrees.length === 0}
                <p class="muted pane-note">This project has no worktrees.</p>
            {:else}
                <ul class="candidate-list">
                    {#each preview.worktrees as item (item.path)}
                        <li class={["candidate", (!item.eligible) && "blocked"]}>
                            <span
                                class="candidate__choice"
                                onchange={event =>
                                    toggleCandidate(
                                        item.path,
                                        (event.target as HTMLInputElement).checked
                                    )}
                            >
                                <Checkbox
                                    checked={selected.includes(item.path)}
                                    disabled={!item.eligible || busy}
                                >
                                    <span class="candidate__name">
                                        <span class="mono">{candidateLabel(item)}</span>
                                        <span class={`ref ${item.eligible ? 'ref--local' : 'ref--danger'}`}>
                                            {actionLabel(item)}
                                        </span>
                                        {#if item.dirty}
                                            <span class="ref ref--tag">dirty</span>
                                        {/if}
                                    </span>
                                    <span class="candidate__path mono faint truncate" title={item.path}>
                                        {baseName(item.path)}
                                    </span>
                                </Checkbox>
                            </span>
                            <span class="candidate__meta mono faint">
                                {#if item.eligible}
                                    {#if item.upstream}
                                        → {item.upstream}
                                    {:else}
                                        → {item.remote ?? 'origin'} · new upstream
                                    {/if}
                                    {#if item.ahead}<span class="sync-ahead">↑{item.ahead}</span>{/if}
                                    {#if item.behind}<span class="sync-behind">↓{item.behind}</span>{/if}
                                {:else}
                                    {item.reason}
                                {/if}
                            </span>
                        </li>
                    {/each}
                </ul>
            {/if}

            {#if eligible.length === 0}
                <Alert tone="warning">
                    No clean worktree can be pushed. Commit or stash the changes first.
                </Alert>
            {/if}
        {/if}

        {#if output}
            <pre class="mono operation-output tr-selectable">{output}</pre>
        {/if}
        {#if error}
            <div class="operation-error"><Alert tone="danger">{error}</Alert></div>
        {/if}

        <div class="actions">
            <Button variant="ghost" size="sm" onclick={close} disabled={busy}>Cancel</Button>
            <Button variant="primary" size="sm" loading={busy} onclick={submit} disabled={!canPush}>
                Push {selected.length} {selected.length === 1 ? 'branch' : 'branches'}
            </Button>
        </div>
    </div>
</Dialog>

<style>
    .push-body {
        display: flex;
        flex-direction: column;
        gap: 12px;
    }

    .note {
        margin: 0;
        font-size: 11.5px;
        line-height: 1.5;
    }

    .list-head {
        display: flex;
        flex-wrap: wrap;
        gap: 8px;
        justify-content: space-between;
        font-size: 10px;
    }

    .candidate-list {
        display: flex;
        flex-direction: column;
        gap: 4px;
        max-height: 340px;
        margin: 0;
        padding: 0;
        overflow-y: auto;
        list-style: none;
    }

    .candidate {
        display: flex;
        gap: 10px;
        align-items: center;
        justify-content: space-between;
        padding: 6px 8px;
        border: 1px solid var(--tr-line);
        border-radius: var(--tr-radius-sm);
        background: var(--tr-bg);
    }

    .candidate.blocked {
        opacity: 0.62;
    }

    .candidate__choice {
        display: flex;
        flex: 1;
        min-width: 0;
    }

    .candidate__choice :global(.tr-checkbox) {
        flex: 1;
        align-items: flex-start;
        min-width: 0;
    }

    .candidate__choice :global(.tr-checkbox__text) {
        flex: 1;
        gap: 2px;
        min-width: 0;
        line-height: 1.35;
    }

    .candidate.blocked :global(.tr-checkbox) {
        cursor: default;
    }

    .candidate__name {
        display: flex;
        flex-wrap: wrap;
        gap: 6px;
        align-items: center;
        font-size: 12px;
    }

    .candidate__path {
        font-size: 10px;
    }

    .candidate__meta {
        display: flex;
        flex: none;
        flex-wrap: wrap;
        gap: 6px;
        align-items: center;
        justify-content: flex-end;
        max-width: 46%;
        font-size: 10px;
        text-align: right;
        overflow-wrap: anywhere;
    }

    .sync-ahead {
        color: var(--tr-warning);
    }

    .sync-behind {
        color: var(--tr-info);
    }

    .operation-output {
        max-height: 160px;
        margin: 0;
        overflow-y: auto;
        font-size: 9.5px;
        white-space: pre-wrap;
    }

    .operation-error :global(.tr-alert__text) {
        white-space: pre-wrap;
    }

    .actions {
        display: flex;
        justify-content: flex-end;
        gap: 7px;
        padding-top: 2px;
    }
</style>
