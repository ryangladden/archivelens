<script lang="ts">
  let { ariaLabel, items }: {
    ariaLabel: string;
    items: { href: string; label: string; count?: number }[];
  } = $props();
</script>

<nav class="section-navigation" aria-label={ariaLabel}>
  {#each items as item (item.href)}
    <a href={item.href}>
      <span>{item.label}</span>
      {#if item.count !== undefined}<span class="section-count">{item.count}</span>{/if}
    </a>
  {/each}
</nav>

<style>
  .section-navigation {
    position: sticky;
    top: 1rem;
    display: grid;
    gap: .2rem;
    padding: .4rem;
    border: 1px solid var(--line);
    border-radius: .7rem;
    background: var(--paper);
    box-shadow: 0 8px 24px rgba(23, 38, 28, .04);
  }

  .section-navigation a {
    min-height: 2.65rem;
    display: flex;
    align-items: center;
    gap: .75rem;
    padding: .55rem .7rem;
    border-radius: .4rem;
    color: var(--muted);
    font-size: .8rem;
    font-weight: 650;
    text-decoration: none;
    transition: background .15s, color .15s;
  }

  .section-navigation a:hover {
    background: color-mix(in srgb, var(--forest-light) 9%, transparent);
    color: var(--ink);
  }

  .section-navigation a:focus-visible { outline-offset: -2px; }

  .section-count {
    min-width: 1.5rem;
    margin-left: auto;
    padding: .15rem .4rem;
    border-radius: 99px;
    background: var(--cream);
    color: var(--muted);
    font-size: .68rem;
    font-variant-numeric: tabular-nums;
    text-align: center;
  }

  @media (max-width: 800px) {
    .section-navigation { position: static; grid-template-columns: repeat(auto-fit, minmax(8rem, 1fr)); }
  }
</style>
