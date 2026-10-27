<script lang="ts">
  import type { Snippet } from 'svelte';
  import SectionHeading from '#lib/SectionHeading.svelte';

  let { id, title, eyebrow, className = '', headingLevel = 1, closeable = true, element = $bindable<HTMLElement | undefined>(), onclose, children }: {
    id: string;
    title: string;
    eyebrow?: string;
    className?: string;
    headingLevel?: 1 | 2 | 3;
    closeable?: boolean;
    element?: HTMLElement;
    onclose?: () => void;
    children?: Snippet;
  } = $props();
</script>

<aside {id} class="details-menu {className}" aria-label={title} bind:this={element}>
  <SectionHeading {title} {eyebrow} level={headingLevel}>
    {#if closeable && onclose}<button class="panel-close" type="button" aria-label={`Close ${title.toLowerCase()}`} onclick={onclose}>×</button>{/if}
  </SectionHeading>
  <div class="details-menu-content">{@render children?.()}</div>
</aside>

<style>
  .details-menu {
    min-width: 0;
    min-height: 0;
    overflow-y: auto;
    padding: 1rem;
    border: 1px solid var(--line);
    border-radius: .75rem;
    background: var(--paper);
    box-shadow: 0 10px 28px rgba(23, 38, 28, .06);
  }

  .details-menu > :global(.section-heading) {
    position: sticky;
    z-index: 3;
    top: -1rem;
    margin: -1rem -1rem .75rem;
    padding: 1rem;
    border-bottom: 1px solid var(--line);
    background: var(--paper);
  }

  .details-menu-content { min-width: 0; }

  .panel-close {
    width: 2rem;
    height: 2rem;
    display: grid;
    place-items: center;
    border: 1px solid var(--line);
    border-radius: .45rem;
    background: var(--cream);
    color: var(--muted);
    font-size: 1.25rem;
  }

  .panel-close:hover { border-color: var(--forest-light); color: var(--ink); }
</style>
