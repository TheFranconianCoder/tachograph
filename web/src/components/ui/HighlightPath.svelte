<script lang="ts">
    import { highlightParts } from '../../lib/filter';
    import { compactPath, type WidthMeasure } from '../../lib/path';
    import { tooltipAttachment } from '../../lib/tooltip.svelte';

    interface Props {
        text: string;
        query?: string;
    }

    let { text, query = '' }: Props = $props();

    let element: HTMLSpanElement | undefined = $state();
    let displayText = $state('');

    let measureCanvas: HTMLCanvasElement | null = null;

    function createMeasurer(style: CSSStyleDeclaration): WidthMeasure {
        if (!measureCanvas) measureCanvas = document.createElement('canvas');
        const context = measureCanvas.getContext('2d');
        const letterSpacing = Number.parseFloat(style.letterSpacing) || 0;
        if (context) {
            context.font = `${style.fontStyle} ${style.fontWeight} ${style.fontSize} ${style.fontFamily}`;
        }
        const cache = new Map<string, number>();

        return (value: string): number => {
            const cached = cache.get(value);
            if (cached !== undefined) return cached;
            const width = context
                ? context.measureText(value).width +
                  Math.max(0, value.length - 1) * letterSpacing
                : value.length * 7.2;
            cache.set(value, width);

            return width;
        };
    }

    function update(): void {
        const node = element;
        if (!node) return;
        const width = node.clientWidth;
        if (width <= 0) {
            displayText = text;

            return;
        }
        const measure = createMeasurer(getComputedStyle(node));
        const next = compactPath(text, Math.max(0, width - 1), measure);
        if (next !== displayText) displayText = next;
    }

    $effect(() => {
        const node = element;
        if (!node) return;
        text;
        update();
        const observer = new ResizeObserver(update);
        observer.observe(node);
        let active = true;
        const fonts = document.fonts;
        if (fonts) {
            void fonts.ready.then(() => {
                if (active) update();
            });
            fonts.addEventListener('loadingdone', update);
        }

        return () => {
            active = false;
            observer.disconnect();
            fonts?.removeEventListener('loadingdone', update);
        };
    });

    const shownText = $derived(displayText || text);
    const shortened = $derived(shownText !== text);
    const parts = $derived(highlightParts(shownText, query));
</script>

<span
    class="path mono"
    bind:this={element}
    {@attach tooltipAttachment(() => (shortened ? text : ''))}
>
    {#each parts as part}{#if part.match}<mark class="filter-match">{part.text}</mark>{:else}{part.text}{/if}{/each}
</span>

<style>
    .path {
        display: block;
        flex: 1 1 auto;
        min-width: 0;
        overflow: hidden;
        white-space: nowrap;
    }

    .filter-match {
        padding: 0 1px;
        border-radius: 2px;
        background: var(--tr-accent-soft);
        color: var(--tr-accent);
    }
</style>
