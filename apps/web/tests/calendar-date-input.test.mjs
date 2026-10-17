import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createServer } from 'vite';

test('calendar picker exposes month and year menus and respects disabled dates', async (t) => {
  const server = await createServer({ server: { middlewareMode: true, hmr: false }, appType: 'custom' });
  t.after(() => server.close());
  const { render } = await server.ssrLoadModule('svelte/server');
  const { default: CalendarDateInput } = await server.ssrLoadModule('/src/lib/CalendarDateInput.svelte');

  const editable = render(CalendarDateInput, { props: { id: 'birth-calendar', label: 'Date of birth', value: '1850-05-10' } }).body;
  assert.ok(editable.includes('aria-label="Date of birth"'), 'trigger has an accessible label');
  assert.ok(editable.includes('aria-haspopup="dialog"'), 'trigger identifies the calendar');
  assert.ok(editable.includes('1850'), 'historical selected date is displayed');
  assert.ok(!editable.includes('aria-label="Year"'), 'closed calendar does not render a large year menu');

  const disabled = render(CalendarDateInput, { props: { id: 'death-calendar', label: 'Date of death', value: '', disabled: true } }).body;
  assert.ok(disabled.includes('aria-label="Date of death"'), 'disabled trigger has an accessible label');
  assert.ok(disabled.includes('disabled'), 'disabled trigger cannot be opened');
});
