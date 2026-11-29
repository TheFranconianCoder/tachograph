<script lang="ts">
    import Modal from './ui/Modal.svelte';
    import { amendCommit, fetchAmendPreview } from '../lib/git';
    import type { GitAmendPreview, GitOperation } from '../lib/git';

    interface Props {
        worktree: string;
        operations: GitOperation[];
        expectedHead?: string;
        onClose: () => void;
        onFinished: (commit?: string) => void;
    }

    const { worktree, operations, expectedHead = '', onClose, onFinished }: Props = $props();

    const terminalStates = new Set(['succeeded', 'failed', 'rejected', 'conflicted', 'cancelled']);

    let preview = $state<GitAmendPreview | null>(null);
    let loading = $state(false);
    let error = $state<string | null>(null);
    let message = $state('');
    let messageTouched = $state(false);
    let sign = $state(false);
    let signTouched = $state(false);
    let allowPublished = $state(false);
    let submitting = $state(false);
    let pendingOperation = $state('');
    let operationError = $state('');
    let operationOutput = $state('');

    const busy = $derived(submitting || pendingOperation !== '');
    const headChanged = $derived(Boolean(preview && expectedHead && preview.head !== expectedHead));
    const signing = $derived(Boolean(preview && sign && !preview.signed));
    const canAmend = $derived(
        Boolean(
            preview &&
                message.trim() !== '' &&
                !headChanged &&
                (preview.staged > 0 || message.trim() !== preview.message.trim() || signing) &&
                (!preview.published || allowPublished) &&
                !busy
        )
    );

    function close(): void {
        if (!busy) onClose();
    }

    function submit(): void {
        if (!canAmend) return;
        submitting = true;
        operationError = '';
        operationOutput = '';
        void amendCommit(worktree, message, { allowPublished, sign, expectedHead })
            .then(result => {
                pendingOperation = result.operation.id;
            })
            .catch(cause => {
                submitting = false;
                operationError =
                    cause instanceof Error ? cause.message : 'the amend could not be started';
            });
    }

    $effect(() => {
        const current = worktree;
        if (!current) return;
        loading = true;
        error = null;
        let cancelled = false;
        void (async () => {
            try {
                const result = await fetchAmendPreview(current);
                if (cancelled) return;
                preview = result;
                if (!messageTouched) message = result.message;
                if (!signTouched) sign = !result.signed && result.signingConfigured;
            } catch (cause) {
                if (!cancelled) {
                    preview = null;
                    error = cause instanceof Error ? cause.message : 'could not read the current tip';
                }
            } finally {
                if (!cancelled) loading = false;
            }
        })();
        return () => {
            cancelled = true;
        };
    });

    $effect(() => {
        const id = pendingOperation;
        if (!id) return;
        const operation = operations.find(item => item.id === id);
        if (!operation || !terminalStates.has(operation.state)) return;
        pendingOperation = '';
        submitting = false;
        operationOutput = (operation.output ?? '').trim();
        onFinished(operation.commit);
        if (operation.state === 'succeeded') {
            onClose();
            return;
        }
        operationError = operation.error || operation.output || operation.state;
    });
</script>

<Modal
    open={true}
    title="Amend last commit"
    description={preview
        ? `Rewrite ${preview.branch} at ${preview.head.slice(0, 8)}`
        : 'Rewrite the current branch tip'}
    width="640px"
    onClose={close}
>
    <div class="amend-body">
        {#if loading}
            <p class="muted">Reading the current tip…</p>
        {:else if error}
            <p class="notice notice--error">{error}</p>
        {:else if preview}
            <div class="summary">
                <span class="chip chip--accent">{preview.branch}</span>
                <span class="chip mono">tip {preview.head.slice(0, 8)}</span>
                {#if preview.parent}
                    <span class="chip mono">parent {preview.parent.slice(0, 8)}</span>
                {/if}
                <span class="chip">{preview.staged} staged</span>
                {#if preview.published}
                    <span class="chip chip--warn">published</span>
                {/if}
            </div>

            <p class="muted subject">Current subject: {preview.subject || '(empty message)'}</p>
            {#if headChanged}
                <p class="notice notice--error">
                    This commit is no longer the branch tip. The preview shows
                    <span class="mono">{preview.head.slice(0, 8)}</span>; reload the History and try
                    again.
                </p>
            {/if}

            <p class="notice notice--warn">
                Amending rewrites the last commit. Its hash changes and the old commit stays
                recoverable only through Git's reflog until it is pruned.
            </p>
            {#if preview.published}
                <div class="notice notice--warn published">
                    <p>
                        This commit already exists on the upstream branch. Rewriting it changes local
                        history only; a later push will not be a fast-forward.
                    </p>
                    <label class="checkbox">
                        <input type="checkbox" bind:checked={allowPublished} disabled={busy} />
                        Rewrite the published commit
                    </label>
                </div>
            {/if}
            {#if preview.unstaged > 0}
                <p class="notice notice--warn">
                    {preview.unstaged} tracked
                    {preview.unstaged === 1 ? 'file has' : 'files have'} unstaged changes. They stay
                    in the worktree and are not part of the amended commit.
                </p>
            {/if}

            <label class="checkbox sign-option">
                <input
                    type="checkbox"
                    bind:checked={sign}
                    onchange={() => (signTouched = true)}
                    disabled={busy}
                />
                <span>Sign the rewritten commit (GPG or SSH)</span>
            </label>
            {#if preview.signed}
                <p class="muted sign-hint">The current commit is already signed.</p>
            {:else if !preview.signingConfigured}
                <p class="muted sign-hint">
                    The current commit is unsigned and no <span class="mono">user.signingkey</span> is
                    configured. Enabling this passes <span class="mono">-S</span> and fails if Git
                    cannot find a usable key.
                </p>
            {:else}
                <p class="muted sign-hint">
                    The current commit is unsigned. Signing is pre-selected because a signing key is
                    configured.
                </p>
            {/if}

            <label class="field">
                <span class="field-label">Commit message</span>
                <textarea
                    class="input message"
                    rows="6"
                    bind:value={message}
                    oninput={() => (messageTouched = true)}
                    disabled={busy}
                    placeholder="Describe the amended commit"
                ></textarea>
            </label>
        {/if}

        {#if operationOutput}
            <p class="muted mono operation-output">{operationOutput}</p>
        {/if}
        {#if operationError}
            <p class="notice notice--error operation-error">{operationError}</p>
        {/if}

        <div class="actions">
            <button type="button" class="btn btn--ghost btn--sm" onclick={close} disabled={busy}>
                Cancel
            </button>
            <button type="button" class="btn btn--danger btn--sm" onclick={submit} disabled={!canAmend}>
                {busy ? 'Amending…' : 'Amend commit'}
            </button>
        </div>
    </div>
</Modal>

<style>
    .amend-body {
        display: flex;
        flex-direction: column;
        gap: 12px;
    }

    .summary {
        display: flex;
        flex-wrap: wrap;
        gap: 6px;
    }

    .subject {
        margin: 0;
        font-size: 11.5px;
    }

    .published p {
        margin: 0 0 6px;
    }

    .checkbox {
        display: flex;
        gap: 6px;
        align-items: center;
        font-size: 11.5px;
    }

    .sign-option {
        font-weight: 600;
    }

    .sign-hint {
        margin: -6px 0 0;
        font-size: 10.5px;
    }

    .field {
        display: flex;
        flex-direction: column;
        gap: 4px;
    }

    .field-label {
        color: var(--faint);
        font-size: 9.5px;
        text-transform: uppercase;
        letter-spacing: 0.05em;
    }

    .message {
        min-height: 140px;
        resize: vertical;
        font-family: var(--font-mono);
        font-size: 11.5px;
        line-height: 1.45;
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
