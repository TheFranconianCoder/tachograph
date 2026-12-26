<script lang="ts">
    import { ConfirmDialog as ToolRollConfirmDialog } from 'tool-roll';

    import { confirmDialog, settleConfirm } from '../../lib/confirm.svelte';

    const request = $derived(confirmDialog.request);

    $effect(() => {
        if (!request) return;
        const onKey = (event: KeyboardEvent): void => {
            if (event.key === 'Enter' && !(event.target instanceof HTMLButtonElement)) {
                event.preventDefault();
                settleConfirm(true);
            }
        };
        window.addEventListener('keydown', onKey);
        return () => window.removeEventListener('keydown', onKey);
    });
</script>

<ToolRollConfirmDialog
    open={!!request}
    title={request?.title ?? ''}
    message={request?.message}
    confirmLabel={request?.confirmLabel ?? 'Confirm'}
    cancelLabel={request?.cancelLabel ?? 'Cancel'}
    tone={request?.danger ? 'danger' : 'primary'}
    onConfirm={() => settleConfirm(true)}
    onClose={() => settleConfirm(false)}
/>
