<script lang="ts">
    import {
        Alert,
        Badge,
        Button,
        Checkbox,
        Dialog,
        FormField,
        Icon,
        KeyValueList,
        Select,
        type KeyValueItem,
        type SelectOption,
    } from 'tool-roll';

    import { apiCall, errorText } from '../lib/api';
    import { relativeTime } from '../lib/format';
    import type { ThemeMode } from '../lib/theme.svelte';
    import type { Status, UpdateResult, UpdateStatus } from '../lib/types';

    interface Props {
        open: boolean;
        status: Status | null;
        theme: ThemeMode;
        now: number;
        autostartBusy?: boolean;
        onThemeChange: (mode: ThemeMode) => void;
        onToggleAutostart: (enabled: boolean) => void;
        onRefreshStatus: () => Promise<void> | void;
        onClose: () => void;
    }

    let {
        open,
        status,
        theme,
        now,
        autostartBusy = false,
        onThemeChange,
        onToggleAutostart,
        onRefreshStatus,
        onClose,
    }: Props = $props();

    const themeOptions: SelectOption[] = [
        { value: 'auto', label: 'Follow system' },
        { value: 'light', label: 'Light' },
        { value: 'dark', label: 'Dark' },
    ];

    let autostart = $state(false);
    let checkForUpdates = $state(true);
    let openOnStart = $state(true);
    let settingsBusy = $state('');
    let operationError = $state('');
    let checkingUpdates = $state(false);
    let installingUpdate = $state(false);
    let updateError = $state('');
    let updateNotice = $state('');

    $effect(() => {
        autostart = status?.autostart ?? false;
        checkForUpdates = status?.checkForUpdates ?? true;
        openOnStart = status?.openOnStart ?? true;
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
    const update = $derived<UpdateStatus>(
        status?.update ?? {
            current: status?.version ?? '',
            releaseVerified: false,
            available: false,
        }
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

    async function toggleCheckForUpdates(enabled: boolean): Promise<void> {
        if (settingsBusy) return;
        settingsBusy = 'check';
        operationError = '';
        try {
            await apiCall('PUT', '/api/v1/update/check', { enabled });
            await onRefreshStatus();
        } catch (cause) {
            checkForUpdates = status?.checkForUpdates ?? !enabled;
            operationError = errorText(cause);
        } finally {
            settingsBusy = '';
        }
    }

    async function toggleOpenOnStart(enabled: boolean): Promise<void> {
        if (settingsBusy) return;
        settingsBusy = 'open';
        operationError = '';
        try {
            await apiCall('PUT', '/api/v1/ui/open', { enabled });
            await onRefreshStatus();
        } catch (cause) {
            openOnStart = status?.openOnStart ?? !enabled;
            operationError = errorText(cause);
        } finally {
            settingsBusy = '';
        }
    }

    async function checkUpdates(): Promise<void> {
        if (checkingUpdates) return;
        checkingUpdates = true;
        updateError = '';
        updateNotice = '';
        try {
            const next = await apiCall<UpdateStatus>('POST', '/api/v1/update/check');
            await onRefreshStatus();
            if (next.lastError) {
                updateError = next.lastError;
            } else if (next.available) {
                updateNotice = `Tachograph ${next.version ?? ''} is available.`.trim();
            } else {
                updateNotice = 'Tachograph is up to date.';
            }
        } catch (cause) {
            updateError = errorText(cause);
        } finally {
            checkingUpdates = false;
        }
    }

    async function installSelfUpdate(): Promise<void> {
        if (installingUpdate) return;
        installingUpdate = true;
        updateError = '';
        updateNotice = '';
        try {
            const result = await apiCall<UpdateResult>('POST', '/api/v1/update/install');
            await onRefreshStatus();
            if (!result.success) {
                updateError = result.error || 'Tachograph update failed';
            } else {
                updateNotice = result.output || 'Update installed — restarting';
                if (result.warnings?.length) {
                    updateNotice += ` (${result.warnings.join('; ')})`;
                }
            }
        } catch (cause) {
            updateError = errorText(cause);
        } finally {
            installingUpdate = false;
        }
    }

    async function openRelease(): Promise<void> {
        if (!update.releaseUrl) return;
        try {
            await apiCall('POST', '/api/v1/open-url', { url: update.releaseUrl });
        } catch (cause) {
            updateError = errorText(cause);
        }
    }
</script>

<Dialog
    {open}
    title="Settings"
    description="Interface preferences, recorder environment and Tachograph updates."
    width="620px"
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
            <h3>Startup &amp; updates</h3>
            <span onchange={() => void toggleOpenOnStart(openOnStart)}>
                <Checkbox
                    bind:checked={openOnStart}
                    disabled={settingsBusy !== '' || !status}
                    description="When off, Tachograph starts in the tray without showing the window."
                >
                    Open the window on launch
                </Checkbox>
            </span>
            <span onchange={() => void toggleCheckForUpdates(checkForUpdates)}>
                <Checkbox
                    bind:checked={checkForUpdates}
                    disabled={settingsBusy !== '' || !status}
                    description="Looks up the latest Tachograph GitHub release every 6 hours."
                >
                    Check for updates every 6 hours
                </Checkbox>
            </span>
            <span onchange={() => onToggleAutostart(autostart)}>
                <Checkbox
                    bind:checked={autostart}
                    disabled={autostartBusy || settingsBusy !== '' || !status}
                    description="Start Tachograph in the tray after login without opening the window."
                >
                    Start at login
                </Checkbox>
            </span>
            {#if operationError}
                <Alert tone="danger" title="Could not save settings">{operationError}</Alert>
            {/if}
        </section>

        <section class="settings-section">
            <div class="settings-section__head">
                <h3>Installation &amp; self update</h3>
                {#if update.available}
                    <Badge tone="accent">Update available</Badge>
                {:else if update.lastCheck && !update.lastError}
                    <Badge tone="success">Up to date</Badge>
                {:else}
                    <Badge>Not checked yet</Badge>
                {/if}
            </div>
            <div class="settings-update">
                <p class="settings-text">
                    {#if update.available}
                        Tachograph {update.version ?? ''} is available. The update is downloaded from GitHub
                        Releases, replaced in place, and restarts Tachograph with the tray.
                    {:else if update.releaseVerified}
                        Tachograph was installed from a GitHub release. The regular check looks for a newer
                        release; none is available right now.
                    {:else}
                        This build is not a published GitHub release. The regular check still looks for newer
                        releases on GitHub; none is available right now.
                    {/if}
                </p>
                <span class="settings-update__meta">
                    Last checked {relativeTime(update.lastCheck, now)}
                </span>
                {#if update.lastError}
                    <Alert tone="warning" title="Update check reported a problem">
                        {update.lastError}
                    </Alert>
                {/if}
                {#if updateNotice}
                    <Alert tone="info">{updateNotice}</Alert>
                {/if}
                {#if update.available}
                    {#if update.notes}
                        <pre class="settings-release-notes">{update.notes}</pre>
                    {/if}
                    <div class="settings-update__actions">
                        <Button
                            variant="primary"
                            size="sm"
                            loading={installingUpdate}
                            disabled={checkingUpdates}
                            onclick={() => void installSelfUpdate()}
                        >
                            <Icon name="download" size={14} />
                            Install {update.version ?? ''}
                        </Button>
                        {#if update.releaseUrl}
                            <Button variant="secondary" size="sm" onclick={() => void openRelease()}>
                                <Icon name="external" size={14} />
                                Release
                            </Button>
                        {/if}
                    </div>
                {/if}
                <div class="settings-update__actions">
                    <Button
                        variant="secondary"
                        size="sm"
                        loading={checkingUpdates}
                        disabled={installingUpdate}
                        onclick={() => void checkUpdates()}
                    >
                        <Icon name="refresh" size={14} />
                        Check now
                    </Button>
                </div>
                {#if updateError}
                    <Alert tone="danger" title="Tachograph update failed">{updateError}</Alert>
                {/if}
            </div>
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

    .settings-section__head {
        display: flex;
        align-items: center;
        justify-content: space-between;
        gap: 12px;
    }

    .settings-update {
        display: flex;
        flex-direction: column;
        gap: 10px;
    }

    .settings-text {
        margin: 0;
        color: var(--tr-muted);
        font-size: 12.5px;
        line-height: 1.55;
    }

    .settings-update__meta {
        color: var(--tr-faint);
        font-size: 11px;
    }

    .settings-update__actions {
        display: flex;
        align-items: center;
        flex-wrap: wrap;
        gap: 8px;
    }

    .settings-release-notes {
        max-height: 140px;
        margin: 0;
        padding: 8px 10px;
        overflow: auto;
        border: 1px solid var(--tr-line);
        border-radius: var(--tr-radius-sm);
        background: var(--tr-bg);
        color: var(--tr-ink-2);
        font-family: var(--tr-font-mono);
        font-size: 11px;
        line-height: 1.5;
        white-space: pre-wrap;
        overflow-wrap: anywhere;
    }
</style>
