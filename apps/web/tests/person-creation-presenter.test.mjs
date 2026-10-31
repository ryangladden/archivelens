import assert from 'node:assert/strict';
import { test } from 'node:test';

import { keepPersonWithoutPortrait, portraitFileError, submitPersonCreation } from '../src/lib/person-creation-presenter.ts';

const person = { id: 'person-1', first_name: 'Ada', last_name: 'Lovelace', portrait_state: 'pending', portrait_filename: 'portrait.webp' };
const portrait = new File(['image'], 'portrait.webp', { type: 'image/webp' });
const input = { createdPerson: null, firstName: 'Ada', lastName: 'Lovelace', dateOfBirth: '', dateOfDeath: '', gender: 'female', selectedFileCount: 0 };
const dependencies = (overrides = {}) => ({ create: async () => person, upload: async () => {}, cancelPortrait: async () => person, ...overrides });

test('portrait file validation rejects unsupported types and oversized files', () => {
  assert.equal(portraitFileError(new File(['x'], 'a.gif', { type: 'image/gif' })), 'Choose a PNG, JPEG, or WebP photo.');
  assert.equal(portraitFileError({ type: 'image/png', size: 25 * 1024 * 1024 + 1 }), 'Choose a photo smaller than 25 MB.');
  assert.equal(portraitFileError(portrait), '');
});

test('person validation fails before creating a record', async () => {
  let created = false;
  const deps = dependencies({ create: async () => { created = true; return person; } });
  const invalidDates = await submitPersonCreation({ ...input, dateOfBirth: '2000-01-02', dateOfDeath: '2000-01-01' }, () => {}, deps);
  const uncropped = await submitPersonCreation({ ...input, selectedFileCount: 1, cropSource: portrait }, () => {}, deps);
  assert.match(invalidDates.message, /Date of death/);
  assert.match(uncropped.message, /Finish cropping/);
  assert.equal(created, false);
});

test('person creation uploads a cropped portrait and preserves payload/progress', async () => {
  const calls = []; const steps = [];
  const result = await submitPersonCreation({ ...input, selectedFileCount: 1, cropSource: portrait, portrait, thumbnail: portrait },
    (step) => steps.push(step), dependencies({
      create: async (payload) => { calls.push(['create', payload]); return person; },
      upload: async (...args) => { calls.push(['upload', ...args]); }
    }));
  assert.equal(result.status, 'created');
  assert.equal(result.person, person);
  assert.deepEqual(steps, ['Creating Person…', 'Uploading portrait…']);
  assert.deepEqual(calls[0], ['create', {
    first_name: 'Ada', last_name: 'Lovelace', date_of_birth: undefined, date_of_death: undefined,
    gender: 'female', relationship_to_you: undefined, portrait_filename: 'portrait.webp', portrait_mime_type: 'image/webp'
  }]);
  assert.deepEqual(calls[1], ['upload', person, portrait, portrait]);
});

test('person creation sends relationship to the current user', async () => {
  let payload;
  await submitPersonCreation({ ...input, relationshipToYou: 'sister' }, () => {}, dependencies({ create: async (value) => { payload = value; return person; } }));
  assert.equal(payload.relationship_to_you, 'sister');
});

test('a failed portrait upload retains the created Person for retry', async () => {
  const result = await submitPersonCreation({ ...input, selectedFileCount: 1, cropSource: portrait, portrait, thumbnail: portrait },
    () => {}, dependencies({ upload: async () => { throw new Error('private detail'); } }));
  assert.equal(result.status, 'failed');
  assert.equal(result.createdPerson, person);
  assert.match(result.message, /Person was added, but the portrait upload was not confirmed/);
  assert.doesNotMatch(result.message, /private detail/);
});

test('portrait retry uses the saved Person and never creates a second record', async () => {
  let created = false;
  const result = await submitPersonCreation({ ...input, createdPerson: person, selectedFileCount: 1, cropSource: portrait, portrait, thumbnail: portrait },
    () => {}, dependencies({ create: async () => { created = true; return person; } }));
  assert.equal(result.status, 'created');
  assert.equal(created, false);
});

test('creation failure does not claim a Person was added', async () => {
  const result = await submitPersonCreation(input, () => {}, dependencies({ create: async () => { throw new Error('private detail'); } }));
  assert.equal(result.status, 'failed');
  assert.equal(result.createdPerson, null);
  assert.match(result.message, /could not be created/i);
  assert.doesNotMatch(result.message, /private detail/);
});

test('keep-without-portrait reports the actual state and failure safely', async () => {
  const kept = await keepPersonWithoutPortrait('person-1', dependencies({ cancelPortrait: async () => ({ ...person, portrait_state: 'created' }) }));
  assert.equal(kept.status, 'kept');
  assert.match(kept.message, /without a portrait/i);
  const failed = await keepPersonWithoutPortrait('person-1', dependencies({ cancelPortrait: async () => { throw new Error('private detail'); } }));
  assert.equal(failed.status, 'failed');
  assert.doesNotMatch(failed.message, /private detail/);
});
