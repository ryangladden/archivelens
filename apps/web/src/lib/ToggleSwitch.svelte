<script lang="ts">
  let { label, checked = $bindable(false), disabled = false, onchange }: {
    label: string;
    checked?: boolean;
    disabled?: boolean;
    onchange?: (checked: boolean) => void;
  } = $props();
</script>

<label class="toggle-switch" class:disabled>
  <span>{label}</span>
  <input type="checkbox" role="switch" bind:checked {disabled} onchange={(event) => onchange?.(event.currentTarget.checked)} />
</label>

<style>
  .toggle-switch {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: .8rem;
    margin: 0;
    color: var(--ink);
    font-size: .76rem;
    font-weight: 700;
    letter-spacing: 0;
    cursor: pointer;
  }

  .toggle-switch.disabled { opacity: .55; cursor: not-allowed; }
  .toggle-switch input {
    appearance: none;
    box-sizing: border-box;
    position: relative;
    flex: 0 0 auto;
    width: 2.25rem;
    min-width: 2.25rem;
    height: 1.25rem;
    min-height: 0;
    margin: 0;
    padding: 0;
    border: 1px solid var(--line);
    border-radius: 99px;
    background: var(--cream);
    cursor: inherit;
  }

  .toggle-switch input::before {
    content: '';
    position: absolute;
    top: 50%;
    left: .15rem;
    width: .82rem;
    height: .82rem;
    border-radius: 50%;
    background: var(--muted);
    transform: translateY(-50%);
    transition: transform .15s, background .15s;
  }

  .toggle-switch input:checked { border-color: var(--forest-light); background: var(--forest); }
  .toggle-switch input:checked::before { transform: translate(.98rem, -50%); background: white; }
  .toggle-switch input:focus-visible { outline: 2px solid var(--forest-light); outline-offset: 2px; }
</style>
