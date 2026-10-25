<script lang="ts">
  let { href, title, detail }: { href: string; title: string; detail: string } = $props();
</script>

<a class="archive-document-link" {href}>
  <span class="document-icon" aria-hidden="true">▤</span>
  <strong>{title}</strong>
  <span class="document-detail">{detail}</span>
</a>

<style>
  .archive-document-link {
    min-width: 0;
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    align-items: center;
    gap: .7rem;
    padding: .75rem 0;
    border-top: 1px solid var(--line);
    color: var(--ink);
    text-decoration: none;
  }

  .archive-document-link:hover strong { color: var(--forest-light); }
  .document-icon { color: var(--clay); }
  strong { min-width: 0; overflow: hidden; font-size: .82rem; text-overflow: ellipsis; white-space: nowrap; }
  .document-detail { color: var(--muted); font-size: .7rem; text-align: right; white-space: nowrap; }

  @media (max-width: 520px) {
    .archive-document-link { grid-template-columns: auto minmax(0, 1fr); gap: .45rem .7rem; }
    .document-detail { grid-column: 2; text-align: left; }
  }
</style>
