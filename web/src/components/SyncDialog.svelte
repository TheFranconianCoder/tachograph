<script lang="ts">
    import Modal from './ui/Modal.svelte';
    import { pullBranch, pushBranch } from '../lib/git';
    import type { GitBranch, GitOperation } from '../lib/git';

    interface Props {
        kind: 'pull' | 'push';
        branch: GitBranch;
        worktree: string;
        dirty: boolean;
        pullBlocked: boolean;
        remote: string;
        operations: GitOperation[];
        onClose: () => void;
        onFinished: () => void;
    }

    const { kind, branch, worktree, dirty, pullBlocked, remote, operations, onClose, onFinished }: Props =
        $props();

    const terminalStates = new Set(['succeeded', 'failed', 'rejected', 'conflicted', 'cancelled']);

    let submitting = $state(false);
    let pendingOperation = $state('');
    let error = $state('');
    let output = $state('');

    const publish = $derived(kind === 'push' && !branch.upstream);
    const busy = $derived(submitting || pendingOperation !== '');
    const ahead = $derived(branch.ahead ?? 0);
    const behind = $derived(branch.behind ?? 0);
    const remoteName = $derived(
        remote || branch.upstream?.split('/')[0] || 'origin'
    );
    const canRun = $derived(
        !busy &&
            (kind === 'push' ? true : Boolean(branch.upstream) && !pullBlocked)
    );

    function close(): void {
        if (!busy) onClose();
    }

    async function runOperation(operation: Promise<{ operation: GitOperation }>): Promise<void> {
        submitting = true;
        error = '';
        output = '';
        try {
            const result = await operation;
            pendingOperation = result.operation.id;
        } catch (cause) {
            submitting = false;
            error = cause instanceof Error ? cause.message : 'the Git operation could not be started';
        }
    }

    function submit(): void {
        if (!canRun) return;
        if (kind === 'pull') {
            void runOperation(pullBranch(worktree));
            return;
        }
        void runOperation(pushBranch(worktree, publish, remoteName));
    }

    $effect(() => {
        const id = pendingOperation;
        if (!id) return;
        const operation = operations.find(item => item.id === id);
        if (!operation || !terminalStates.has(operation.state)) return;
        pendingOperation = '';
        submitting = false;
        onFinished();
        if (operation.state === 'succeeded') {
            onClose();
            return;
        }
        error = operation.error || operation.output || operation.state;
        output = (operation.output ?? '').trim();
    });
</script>

<Modal
    open={true}
    title={kind === 'pull' ? 'Pull branch' : publish ? 'Publish branch' : 'Push branch'}
    description={kind === 'pull'
        ? `Fast-forward ${branch.name} from ${branch.upstream ?? 'its upstream'}`
        : `${publish ? 'Publish' : 'Push'} ${branch.name} to ${remoteName}`}
    width="480px"
    onClose={close}
>
    <div class="sync-body">
        <div class="summary">
            <span class="chip chip--accent">{branch.name}</span>
            {#if kind === 'pull' && branch.upstream}
                <span class="chip mono">← {branch.upstream}</span>
            {:else if kind === 'push'}
                <span class="chip mono">→ {remoteName}</span>
            {/if}
            {#if kind === 'pull' && behind > 0}
                <span class="chip chip--warn">↓{behind}</span>
            {/if}
            {#if kind === 'push' && ahead > 0}
                <span class="chip chip--warn">↑{ahead}</span>
            {/if}
            {#if publish}
                <span class="chip">new upstream</span>
            {/if}
        </div>

        {#if kind === 'pull'}
            <p class="muted note">
                Pull only fast-forwards. Tachograph fetches first and stops if the branch diverged;
                resolving that stays in the terminal.
            </p>
            <p class="muted note">
                A checkpoint snapshot is taken before the pull when the worktree has something to record.
            </p>
            {#if !branch.upstream}
                <p class="notice notice--warn">
                    This branch has no upstream yet. Publish it first, then pull.
                </p>
            {/if}
            {#if pullBlocked}
                <p class="notice notice--warn">
                    The worktree has staged or unstaged tracked changes. Pull is rejected until they
                    are committed or stashed in a terminal. Untracked files do not block a pull.
                </p>
            {/if}
        {:else}
            <p class="muted note">
                Tachograph never force-pushes. A rejected non-fast-forward stops and leaves the remote
                untouched.
            </p>
            {#if publish}
                <p class="muted note">
                    The branch has no upstream. Publishing pushes it and sets its tracking branch.
                </p>
            {/if}
            {#if dirty}
                <p class="notice notice--warn">
                    The worktree has uncommitted changes. Only commits are pushed; the changes stay local.
                </p>
            {/if}
            {#if ahead === 0 && behind === 0}
                <p class="muted note">
                    No ahead/behind counts are known yet. The push still asks the remote whether it is
                    up to date.
                </p>
            {/if}
        {/if}

        {#if output}
            <p class="muted mono operation-output">{output}</p>
        {/if}
        {#if error}
            <p class="notice notice--error operation-error">{error}</p>
        {/if}

        <div class="actions">
            <button type="button" class="btn btn--ghost btn--sm" onclick={close} disabled={busy}>
                Cancel
            </button>
            <button type="button" class="btn btn--primary btn--sm" onclick={submit} disabled={!canRun}>
                {#if busy}
                    Working…
                {:else if kind === 'pull'}
                    Pull
                {:else if publish}
                    Publish
                {:else}
                    Push
                {/if}
            </button>
        </div>
    </div>
</Modal>

<style>
    .sync-body {
        display: flex;
        flex-direction: column;
        gap: 12px;
    }

    .summary {
        display: flex;
        flex-wrap: wrap;
        gap: 6px;
    }

    .note {
        margin: 0;
        font-size: 11.5px;
        line-height: 1.5;
    }

    .operation-output {
        margin: 0;
        font-size: 9.5px;
        white-space: pre-wrap;
    }

    .operation-error {
        margin: 0;
        white-space: pre-wrap;
    }

    .actions {
        display: flex;
        justify-content: flex-end;
        gap: 7px;
        padding-top: 2px;
    }
</style>
