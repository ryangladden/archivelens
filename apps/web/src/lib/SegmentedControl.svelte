<script lang="ts" generics="T extends string">
  type Option = { value: T; label: string; disabled?: boolean };

  let { label, options, value = $bindable<T>(), onchange }: {
    label: string;
    options: readonly Option[];
    value: T;
    onchange?: (value: T) => void;
  } = $props();
</script>

<div class="segmented-control" role="group" aria-label={label}>
  {#each options as option (option.value)}
    <button
      class:active={value === option.value}
      type="button"
      aria-pressed={value === option.value}
      disabled={option.disabled}
      onclick={() => { value = option.value; onchange?.(option.value); }}
    >{option.label}</button>
  {/each}
</div>

<style>
  .segmented-control {
    min-width: 0;
    display: inline-flex;
    overflow: hidden;
    border: 1px solid var(--line);
    border-radius: .45rem;
    background: var(--paper);
  }

  .segmented-control button {
    min-height: 2.25rem;
    border: 0;
    border-right: 1px solid var(--line);
    padding: .45rem .7rem;
    background: transparent;
    color: var(--muted);
    font: inherit;
    font-size: .74rem;
    font-weight: 650;
    white-space: nowrap;
    transition: background .15s, color .15s;
  }

  .segmented-control button:last-child { border-right: 0; }
  .segmented-control button:hover:not(:disabled):not(.active) { background: var(--cream); color: var(--ink); }
  .segmented-control button.active { background: var(--forest); color: white; }
  .segmented-control button:disabled { opacity: .45; }

  @media (max-width: 520px) {
    .segmented-control button { padding-inline: .55rem; font-size: .68rem; }
  }
</style>
