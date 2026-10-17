<script lang="ts">
  import { tick } from 'svelte';
  import { calendarDate, daysInMonth, firstWeekday, formatCalendarDate, parseCalendarDate } from './calendar-date.ts';

  let { value = $bindable(''), label, id, disabled = false, compact = false }: {
    value?: string; label: string; id: string; disabled?: boolean; compact?: boolean;
  } = $props();

  const months = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];
  const weekdays = ['Su', 'Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa'];
  const currentYear = new Date().getFullYear();
  let maximumYear = $derived(Math.max(currentYear + 100, parseCalendarDate(value)?.year ?? 0));
  let years = $derived(Array.from({ length: maximumYear }, (_, index) => maximumYear - index));
  let trigger = $state<HTMLButtonElement | null>(null);
  let calendar = $state<HTMLDivElement | null>(null);
  let monthSelect = $state<HTMLSelectElement | null>(null);
  let open = $state(false);
  let calendarMounted = $state(false);
  let year = $state(currentYear);
  let month = $state(new Date().getMonth());
  let cells = $derived(Array.from({ length: firstWeekday(year, month) + daysInMonth(year, month) }, (_, index) => {
    const day = index - firstWeekday(year, month) + 1;
    return day > 0 ? day : null;
  }));

  async function openCalendar() {
    if (disabled || !trigger) return;
    if (calendar?.matches(':popover-open')) { calendar.hidePopover(); return; }
    const selected = parseCalendarDate(value);
    year = selected?.year ?? currentYear;
    month = selected?.month ?? new Date().getMonth();
    calendarMounted = true;
    await tick();
    const bounds = trigger.getBoundingClientRect();
    if (!calendar) return;
    calendar.style.left = `${Math.max(8, Math.min(bounds.left, window.innerWidth - 312))}px`;
    calendar.style.top = `${bounds.bottom + 356 > window.innerHeight ? Math.max(8, bounds.top - 352) : bounds.bottom + 6}px`;
    calendar.showPopover();
    await tick();
    monthSelect?.focus();
  }

  function moveMonth(delta: number) {
    const next = year * 12 + month + delta;
    if (next < 12 || next > maximumYear * 12 + 11) return;
    year = Math.floor(next / 12);
    month = next % 12;
  }

  function choose(day: number) {
    value = calendarDate(year, month, day);
    calendar?.hidePopover();
    trigger?.focus();
  }
</script>

<div class="calendar-field">
  <button bind:this={trigger} class="calendar-trigger" class:compact type="button" {disabled} aria-label={label} aria-haspopup="dialog" aria-expanded={open} aria-controls={calendarMounted ? id : undefined} onclick={openCalendar}>
    <span class:placeholder={!value}>{value ? formatCalendarDate(value) : 'Choose a date'}</span>
    <svg aria-hidden="true" viewBox="0 0 24 24"><rect x="3" y="5" width="18" height="16" rx="2"/><path d="M7 3v4M17 3v4M3 10h18"/></svg>
  </button>
  {#if calendarMounted}<div bind:this={calendar} {id} popover="auto" role="dialog" aria-label={`${label} calendar`} class="calendar-popover" ontoggle={(event) => { open = event.newState === 'open'; if (!open) calendarMounted = false; }}>
    <div class="calendar-toolbar">
      <button type="button" aria-label="Previous month" disabled={year === 1 && month === 0} onclick={() => moveMonth(-1)}>‹</button>
      <select bind:this={monthSelect} aria-label="Month" value={month} onchange={(event) => month = Number(event.currentTarget.value)}>
        {#each months as name, index}<option value={index}>{name}</option>{/each}
      </select>
      <select aria-label="Year" value={year} onchange={(event) => year = Number(event.currentTarget.value)}>
        {#each years as option}<option value={option}>{option}</option>{/each}
      </select>
      <button type="button" aria-label="Next month" disabled={year === maximumYear && month === 11} onclick={() => moveMonth(1)}>›</button>
    </div>
    <div class="calendar-days">
      {#each weekdays as day}<span class="weekday">{day}</span>{/each}
      {#each cells as day}
        {#if day}<button type="button" class:selected={value === calendarDate(year, month, day)} aria-label={`${months[month]} ${day}, ${year}`} onclick={() => choose(day)}>{day}</button>
        {:else}<span></span>{/if}
      {/each}
    </div>
    <div class="calendar-footer">
      <button type="button" onclick={() => { value = ''; calendar?.hidePopover(); trigger?.focus(); }}>Clear</button>
      <button type="button" onclick={() => { const today = new Date(); value = calendarDate(today.getFullYear(), today.getMonth(), today.getDate()); calendar?.hidePopover(); trigger?.focus(); }}>Today</button>
    </div>
  </div>{/if}
</div>

<style>
  .calendar-field { min-width: 0; }
  .calendar-trigger { width: 100%; min-height: 2.8rem; display: flex; align-items: center; justify-content: space-between; gap: .5rem; border: 1px solid var(--line); border-radius: .35rem; padding: .65rem .8rem; background: var(--paper); color: var(--ink); font: inherit; font-weight: 600; text-align: left; cursor: pointer; }
  .calendar-trigger.compact { width: auto; min-height: 1.8rem; padding: .25rem .45rem; font-size: .75rem; }
  .calendar-trigger:focus-visible { outline: 2px solid var(--forest-light); outline-offset: 2px; }
  .calendar-trigger:disabled { opacity: .6; cursor: not-allowed; }
  .calendar-trigger .placeholder { color: var(--muted); font-weight: 500; }
  .calendar-trigger svg { width: 1rem; height: 1rem; flex: 0 0 1rem; fill: none; stroke: currentColor; stroke-width: 1.7; stroke-linecap: round; }
  .calendar-popover { position: fixed; z-index: 30; width: min(19rem, calc(100vw - 1rem)); margin: 0; border: 1px solid var(--line); border-radius: .7rem; padding: .7rem; background: var(--paper); color: var(--ink); box-shadow: 0 18px 42px rgba(0,0,0,.22); }
  .calendar-toolbar { display: grid; grid-template-columns: 1.8rem minmax(0,1fr) 4.7rem 1.8rem; align-items: center; gap: .3rem; }
  .calendar-toolbar select { min-width: 0; width: 100%; padding: .35rem .25rem; border: 1px solid var(--line); border-radius: .35rem; background: var(--paper); color: var(--ink); font: inherit; font-size: .75rem; }
  .calendar-toolbar button { border: 0; background: transparent; color: var(--ink); font-size: 1.3rem; cursor: pointer; }
  .calendar-toolbar button:disabled { opacity: .35; }
  .calendar-days { display: grid; grid-template-columns: repeat(7, 1fr); gap: .15rem; margin-top: .6rem; text-align: center; }
  .calendar-days span, .calendar-days button { min-height: 2rem; display: grid; place-items: center; }
  .calendar-days .weekday { color: var(--muted); font-size: .66rem; font-weight: 800; }
  .calendar-days button { border: 0; border-radius: .35rem; background: transparent; color: var(--ink); font: inherit; font-size: .75rem; cursor: pointer; }
  .calendar-days button:hover, .calendar-days button.selected { background: var(--forest); color: white; }
  .calendar-footer { display: flex; justify-content: space-between; margin-top: .45rem; border-top: 1px solid var(--line); padding-top: .45rem; }
  .calendar-footer button { border: 0; padding: .25rem; background: transparent; color: var(--forest-light); font-size: .73rem; font-weight: 750; cursor: pointer; }
</style>
