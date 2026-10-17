import assert from 'node:assert/strict';
import { test } from 'node:test';
import { calendarDate, daysInMonth, firstWeekday, parseCalendarDate } from '../src/lib/calendar-date.ts';

test('calendar dates support historical years and leap days', () => {
  assert.equal(calendarDate(1824, 1, 29), '1824-02-29');
  assert.deepEqual(parseCalendarDate('1824-02-29'), { year: 1824, month: 1, day: 29 });
  assert.equal(daysInMonth(1900, 1), 28);
  assert.equal(daysInMonth(2000, 1), 29);
  assert.equal(firstWeekday(2026, 9), 4);
});

test('calendar dates reject malformed and impossible values', () => {
  for (const value of ['', '2026-2-01', '0000-01-01', '2026-02-30', '2026-13-01', 'not-a-date']) {
    assert.equal(parseCalendarDate(value), null);
  }
});
