import { tick } from 'svelte';

const FOCUSABLE_SELECTOR = [
    'a[href]',
    'area[href]',
    'button:not([disabled])',
    'input:not([disabled]):not([type="hidden"])',
    'select:not([disabled])',
    'textarea:not([disabled])',
    'iframe',
    'object',
    'embed',
    '[contenteditable]:not([contenteditable="false"])',
    '[tabindex]:not([tabindex="-1"])',
].join(',');

function isVisible(element: HTMLElement): boolean {
    if (element.hidden || element.closest('[hidden], [inert]')) return false;
    const style = window.getComputedStyle(element);

    return (
        style.display !== 'none' &&
        style.visibility !== 'hidden' &&
        element.getClientRects().length > 0
    );
}

function focusableElements(container: HTMLElement): HTMLElement[] {
    return Array.from(container.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR)).filter(
        element => element.tabIndex >= 0 && element.matches(':not(:disabled)') && isVisible(element)
    );
}

function topmostModal(): HTMLElement | null {
    const dialogs = document.querySelectorAll<HTMLElement>('[role="dialog"][aria-modal="true"]');
    for (let index = dialogs.length - 1; index >= 0; index -= 1) {
        if (isVisible(dialogs[index])) return dialogs[index];
    }

    return null;
}

function cycleModalFocus(modal: HTMLElement, event: KeyboardEvent): void {
    const focusable = focusableElements(modal);
    if (focusable.length === 0) {
        event.preventDefault();
        if (document.activeElement !== modal) modal.focus();

        return;
    }
    const active = document.activeElement;
    const activeIndex = active instanceof HTMLElement ? focusable.indexOf(active) : -1;
    const nextIndex =
        activeIndex === -1
            ? event.shiftKey
                ? focusable.length - 1
                : 0
            : (activeIndex + (event.shiftKey ? -1 : 1) + focusable.length) % focusable.length;
    event.preventDefault();
    focusable[nextIndex].focus();
}

/**
 * Installs Tachograph's modal focus trap once for the whole app. It owns Tab
 * navigation for the topmost open dialog or drawer so focus can never escape to
 * the page behind an overlay, including dialogs from Tool Roll and Tachograph's
 * own drawers.
 */
export function installModalFocusTrap(): () => void {
    const onKeydown = (event: KeyboardEvent): void => {
        if (event.key !== 'Tab' || event.defaultPrevented) return;
        if (event.altKey || event.ctrlKey || event.metaKey) return;
        const modal = topmostModal();
        if (!modal) return;
        event.stopImmediatePropagation();
        cycleModalFocus(modal, event);
    };
    window.addEventListener('keydown', onKeydown, true);

    return () => window.removeEventListener('keydown', onKeydown, true);
}

/**
 * Keeps Tab and Shift+Tab inside the topmost modal panel. Other open panels
 * (nested dialogs or a sibling confirm dialog) keep ownership while focus is
 * inside them.
 */
export function trapModalFocus(container: HTMLElement, event: KeyboardEvent): void {
    if (event.key !== 'Tab' || event.defaultPrevented) return;
    const active = document.activeElement;
    if (active instanceof HTMLElement) {
        const activeDialog = active.closest<HTMLElement>('[role="dialog"]');
        if (activeDialog && activeDialog !== container) return;
    }
    if (container.querySelector('[role="dialog"]')) return;
    cycleModalFocus(container, event);
}

/**
 * Focuses a modal drawer on mount and keeps its Tab cycle inside. Drawers are
 * mounted only while open, so unmounting removes the listener and focus.
 */
export function modalFocus(node: HTMLElement): () => void {
    void tick().then(() => {
        if (node.isConnected) node.focus();
    });
    const onKeydown = (event: KeyboardEvent): void => {
        trapModalFocus(node, event);
    };
    window.addEventListener('keydown', onKeydown);

    return () => window.removeEventListener('keydown', onKeydown);
}
