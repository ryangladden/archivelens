<script lang="ts">
  import type { Snippet } from 'svelte';

  let { eyebrow, title, count, level = 2, children }: {
    eyebrow?: string;
    title: string;
    count?: number;
    level?: 1 | 2 | 3;
    children?: Snippet;
  } = $props();
</script>

<header class="section-heading">
  <div class="section-heading-copy">
    {#if eyebrow}<p class="section-eyebrow">{eyebrow}</p>{/if}
    <svelte:element this={level === 3 ? 'h3' : level === 1 ? 'h1' : 'h2'}>{title}</svelte:element>
  </div>
  <div class="section-heading-actions">
    {#if count !== undefined}<span class="section-count" aria-label={`${count} items`}>{count}</span>{/if}
    {@render children?.()}
  </div>
</header>

<style>
  .section-heading {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
  }

  .section-heading-copy { min-width: 0; }
  .section-eyebrow { margin: 0 0 .25rem; }
  h1, h2, h3 { margin: 0; color: var(--ink); overflow-wrap: anywhere; }
  h1 { font-size: clamp(1.25rem, 2vw, 1.7rem); }
  h2 { font-size: clamp(1.45rem, 2.7vw, 1.9rem); }
  h3 { font-size: 1.15rem; }
  .section-heading-actions { display: flex; align-items: center; gap: .5rem; }
  .section-count {
    min-width: 1.7rem;
    height: 1.7rem;
    display: inline-grid;
    place-items: center;
    padding: 0 .45rem;
    border: 1px solid var(--line);
    border-radius: 99px;
    background: var(--cream);
    color: var(--muted);
    font-size: .72rem;
    font-weight: 750;
    font-variant-numeric: tabular-nums;
  }
</style>
