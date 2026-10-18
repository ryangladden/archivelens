import assert from 'node:assert/strict';
import { test } from 'node:test';

import { loadPersonList, personLifeDates } from '../src/lib/person-list-presenter.ts';

test('person life dates preserve missing and partial date labels', () => {
  assert.equal(personLifeDates({}), 'Dates unknown');
  assert.equal(personLifeDates({ date_of_birth: '1900-01-01' }), '1900–');
  assert.equal(personLifeDates({ date_of_death: '1980-01-01' }), '?–1980');
  assert.equal(personLifeDates({ date_of_birth: '1900-01-01', date_of_death: '1980-01-01' }), '1900–1980');
});

test('person list loads portraits only for available people', async () => {
  const calls = [];
  const page = { items: [{ id: 'person-1', portrait_state: 'available' }, { id: 'person-2', portrait_state: 'created' }], page: 2, limit: 20, total: 40, total_pages: 2 };
  const result = await loadPersonList(2, 20, {
    list: async (...args) => { calls.push(['list', ...args]); return page; },
    portrait: async (...args) => { calls.push(['portrait', ...args]); return { url: '/portrait' }; }
  });
  assert.equal(result.page, page);
  assert.deepEqual(result.portraitUrls, { 'person-1': '/portrait' });
  assert.deepEqual(calls, [['list', 2, 20], ['portrait', 'person-1']]);
});

test('portrait failure does not hide the person list', async () => {
  const page = { items: [{ id: 'person-1', portrait_state: 'available' }], page: 1, limit: 20, total: 1, total_pages: 1 };
  const result = await loadPersonList(1, 20, {
    list: async () => page,
    portrait: async () => { throw new Error('unavailable'); }
  });
  assert.equal(result.page, page);
  assert.deepEqual(result.portraitUrls, {});
});

test('list request failure propagates rather than showing an empty list', async () => {
  await assert.rejects(loadPersonList(1, 20, {
    list: async () => { throw new Error('unavailable'); },
    portrait: async () => ({ url: '' })
  }), /unavailable/);
});
