<script lang="ts">
  import type { Snippet } from 'svelte';

  let { id, title, expanded = $bindable(true), level = 3, children, actions }: {
    id: string;
    title: string;
    expanded?: boolean;
    level?: 2 | 3;
    children?: Snippet;
    actions?: Snippet;
  } = $props();
</script>

<section class="collapsible-section">
  <header class="collapsible-heading">
    <svelte:element this={level === 2 ? 'h2' : 'h3'}>
      <button class="collapse-toggle" type="button" aria-expanded={expanded} aria-controls={id} onclick={() => expanded = !expanded}>
        <span class:expanded aria-hidden="true">›</span>{title}
      </button>
    </svelte:element>
    <div class="collapsible-actions">{@render actions?.()}</div>
  </header>
  <div id={id} class="collapsible-content" hidden={!expanded}>
    {@render children?.()}
  </div>
</section>

<style>
  .collapsible-section { min-width: 0; }
  .collapsible-heading { display: flex; align-items: center; justify-content: space-between; gap: .75rem; }
  h2, h3 { min-width: 0; margin: 0; }
  .collapse-toggle {
    min-height: 2rem;
    display: inline-flex;
    align-items: center;
    gap: .45rem;
    border: 0;
    padding: .15rem 0;
    background: transparent;
    color: var(--ink);
    font-family: Georgia, serif;
    font-size: 1.15rem;
    font-weight: 600;
    text-align: left;
  }
  h2 .collapse-toggle { font-size: 1.35rem; }
  .collapse-toggle > span { width: .8rem; color: var(--forest-light); font-family: system-ui, sans-serif; font-size: 1.2rem; line-height: 1; transition: transform .15s; }
  .collapse-toggle > span.expanded { transform: rotate(90deg); }
  .collapsible-actions { display: flex; align-items: center; gap: .4rem; }
  .collapsible-content { min-width: 0; display: grid; gap: .5rem; }
  .collapsible-content[hidden] { display: none; }
</style>
