import { applyTheme, type ThemeMode as ToolRollThemeMode } from 'tool-roll';

export type ThemeMode = 'auto' | 'light' | 'dark';

const STORAGE_KEY = 'tachograph-theme';

function storedMode(): ThemeMode {
    try {
        const value = localStorage.getItem(STORAGE_KEY);
        if (value === 'light' || value === 'dark' || value === 'auto') return value;
    } catch {
        /* storage can be unavailable */
    }
    return 'auto';
}

export const theme = $state<{ mode: ThemeMode }>({ mode: storedMode() });

let systemDark = $state(false);

function apply(mode: ThemeMode): void {
    applyTheme(mode as ToolRollThemeMode);
    try {
        localStorage.setItem(STORAGE_KEY, mode);
    } catch {
        /* storage can be unavailable */
    }
}

/** Persist a mode chosen by AppLayout or the settings dialog. */
export function rememberTheme(mode: ThemeMode): void {
    theme.mode = mode;
    apply(mode);
}

export function initTheme(): void {
    apply(theme.mode);
    if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
        const query = window.matchMedia('(prefers-color-scheme: dark)');
        systemDark = query.matches;
        query.addEventListener('change', event => {
            systemDark = event.matches;
        });
    }
}

/** The effective light/dark appearance, resolving auto against the OS. */
export function resolvedTheme(): 'light' | 'dark' {
    if (theme.mode === 'light' || theme.mode === 'dark') return theme.mode;
    return systemDark ? 'dark' : 'light';
}
