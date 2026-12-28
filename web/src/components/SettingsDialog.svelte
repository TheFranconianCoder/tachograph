<script lang="ts">
    import {
        Button,
        Checkbox,
        Dialog,
        FormField,
        KeyValueList,
        Select,
        type KeyValueItem,
        type SelectOption,
    } from 'tool-roll';

    import type { ThemeMode } from '../lib/theme.svelte';
    import type { Status } from '../lib/types';

    interface Props {
        open: boolean;
        status: Status | null;
        theme: ThemeMode;
        autostartBusy?: boolean;
        onThemeChange: (mode: ThemeMode) => void;
        onToggleAutostart: (enabled: boolean) => void;
        onClose: () => void;
    }

    let {
        open,
        status,
        theme,
        autostartBusy = false,
        onThemeChange,
        onToggleAutostart,
        onClose,
    }: Props = $props();

    const themeOptions: SelectOption[] = [
        { value: 'auto', label: 'Follow system' },
        { value: 'light', label: 'Light' },
        { value: 'dark', label: 'Dark' },
    ];

    let autostart = $state(false);
    $effect(() => {
        autostart = status?.autostart ?? false;
    });

    const projects = $derived(status?.projects ?? []);
    const worktrees = $derived(projects.reduce((total, project) => total + project.worktrees.length, 0));
    const snapshots = $derived(
        projects.reduce(
            (total, project) =>
                total + project.worktrees.reduce((sum, worktree) => sum + (worktree.snapshots ?? 0), 0),
            0
        )
    );

    const runtime = $derived<KeyValueItem[]>([
        { key: 'Version', value: status?.version || '—', mono: true },
        {
            key: 'Watcher',
            value: status?.watcherEngine === 'watchexec' ? 'watchexec' : 'polling',
            mono: true,
        },
        {
            key: 'Diff renderer',
            value:
                status?.diffTool === 'difft'
                    ? 'difftastic'
                    : status?.diffTool === 'delta'
                      ? 'delta'
                      : 'git diff',
            mono: true,
        },
        { key: 'Roots', value: String(status?.roots.length ?? 0), mono: true },
        { key: 'Projects', value: String(projects.length), mono: true },
        { key: 'Worktrees', value: String(worktrees), mono: true },
        { key: 'Snapshots', value: String(snapshots), mono: true },
    ]);
</script>

<Dialog
    {open}
    title="Settings"
    description="Interface preferences and the current recorder environment."
    width="560px"
    {onClose}
>
    <div class="settings-body">
        <section class="settings-section">
            <h3>Appearance</h3>
            <FormField label="Interface theme" forId="tachograph-theme">
                <Select
                    id="tachograph-theme"
                    value={theme}
                    options={themeOptions}
                    ariaLabel="Interface theme"
                    onchange={value => onThemeChange(value as ThemeMode)}
                />
            </FormField>
        </section>

        <section class="settings-section">
            <h3>Startup</h3>
            <span onchange={() => onToggleAutostart(autostart)}>
                <Checkbox
                    bind:checked={autostart}
                    disabled={autostartBusy || !status}
                    description="Start Tachograph in the tray after login without opening the window."
                >
                    Start at login
                </Checkbox>
            </span>
        </section>

        <section class="settings-section">
            <h3>Runtime</h3>
            <KeyValueList items={runtime} />
        </section>
    </div>

    {#snippet footer()}
        <Button variant="secondary" size="sm" onclick={onClose}>Close</Button>
    {/snippet}
</Dialog>

<style>
    .settings-body {
        display: flex;
        flex-direction: column;
        gap: 16px;
    }

    .settings-section {
        display: flex;
        flex-direction: column;
        gap: 8px;
        min-width: 0;
    }

    .settings-section + .settings-section {
        padding-top: 14px;
        border-top: 1px solid var(--tr-line);
    }

    .settings-section h3 {
        margin: 0;
        color: var(--tr-ink);
        font-size: 12.5px;
        font-weight: 650;
    }

</style>
