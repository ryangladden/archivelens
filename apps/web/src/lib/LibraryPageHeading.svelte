<script lang="ts">
  import type { Snippet } from 'svelte';

  let { title, children }: { title: string; children: Snippet } = $props();
</script>

<div class="library-heading">
  <div>
    <p class="eyebrow">Your archive</p>
    <h1>{title}</h1>
  </div>
  <div class="heading-actions">{@render children()}</div>
</div>
