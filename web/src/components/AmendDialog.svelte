<script lang="ts">
    import { Alert, Button, Checkbox, Chip, Dialog, Textarea } from 'tool-roll';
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

<Dialog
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
            <Alert tone="danger">{error}</Alert>
        {:else if preview}
            <div class="summary">
                <Chip tone="accent">{preview.branch}</Chip>
                <Chip mono>tip {preview.head.slice(0, 8)}</Chip>
                {#if preview.parent}
                    <Chip mono>parent {preview.parent.slice(0, 8)}</Chip>
                {/if}
                <Chip>{preview.staged} staged</Chip>
                {#if preview.published}
                    <Chip tone="warning">published</Chip>
                {/if}
            </div>

            <p class="muted subject tr-selectable">Current subject: {preview.subject || '(empty message)'}</p>
            {#if headChanged}
                <Alert tone="danger">
                    This commit is no longer the branch tip. The preview shows
                    <span class="mono">{preview.head.slice(0, 8)}</span>; reload the History and try
                    again.
                </Alert>
            {/if}

            <Alert tone="warning">
                Amending rewrites the last commit. Its hash changes and the old commit stays
                recoverable only through Git's reflog until it is pruned.
            </Alert>
            {#if preview.published}
                <div class="published">
                    <Alert tone="warning">
                        <p>
                            This commit already exists on the upstream branch. Rewriting it changes local
                            history only; a later push will not be a fast-forward.
                        </p>
                        <Checkbox bind:checked={allowPublished} disabled={busy}>
                            Rewrite the published commit
                        </Checkbox>
                    </Alert>
                </div>
            {/if}
            {#if preview.unstaged > 0}
                <Alert tone="warning">
                    {preview.unstaged} tracked
                    {preview.unstaged === 1 ? 'file has' : 'files have'} unstaged changes. They stay
                    in the worktree and are not part of the amended commit.
                </Alert>
            {/if}

            <span class="sign-option" onchange={() => (signTouched = true)}>
                <Checkbox bind:checked={sign} disabled={busy}>
                    Sign the rewritten commit (GPG or SSH)
                </Checkbox>
            </span>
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
                <Textarea
                    class="message"
                    rows={6}
                    bind:value={message}
                    oninput={() => (messageTouched = true)}
                    disabled={busy}
                    placeholder="Describe the amended commit"
                    mono
                />
            </label>
        {/if}

        {#if operationOutput}
            <p class="muted mono operation-output tr-selectable">{operationOutput}</p>
        {/if}
        {#if operationError}
            <div class="operation-error"><Alert tone="danger">{operationError}</Alert></div>
        {/if}

        <div class="actions">
            <Button variant="ghost" size="sm" onclick={close} disabled={busy}>Cancel</Button>
            <Button variant="danger" size="sm" onclick={submit} disabled={!canAmend}>
                {busy ? 'Amending…' : 'Amend commit'}
            </Button>
        </div>
    </div>
</Dialog>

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
        color: var(--tr-faint);
        font-size: 9.5px;
        text-transform: uppercase;
        letter-spacing: 0.05em;
    }

    .amend-body :global(.message) {
        min-height: 140px;
        font-size: 11.5px;
        line-height: 1.45;
    }

    .operation-output {
        margin: 0;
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
