import assert from 'node:assert/strict';
import { test } from 'node:test';

import { formatDocumentDate, saveDocumentDate, saveDocumentYear, saveDocumentLocation, saveDocumentType } from '../src/lib/document-metadata-presenter.ts';

const document = { id: 'document-1', date: undefined, location: undefined };

test('metadata presenter formats calendar dates in UTC', () => {
  assert.equal(formatDocumentDate('1960-01-02'), 'Jan 2, 1960');
  assert.equal(formatDocumentDate('1960-01-01', 'year'), '1960'); // do not imply a known January 1
});

test('metadata presenter saves date and returns an updated document without mutating the input', async () => {
  const calls = [];
  const result = await saveDocumentDate(document, '1960-01-02', true, async (...args) => calls.push(args));

  assert.deepEqual(calls, [['document-1', '1960-01-02']]);
  assert.deepEqual(result, { status: 'saved', document: { ...document, date: '1960-01-02', date_precision: 'day' } });
  assert.equal(document.date, undefined);
});

test('metadata presenter saves explicit year precision without guessing a day', async () => {
  const calls=[];
  const result=await saveDocumentYear(document,'1960',true,async (...args)=>calls.push(args));
  assert.deepEqual(calls,[['document-1','1960']]);
  assert.deepEqual(result,{ status:'saved',document:{...document,date:'1960-01-01',date_precision:'year'} });
  assert.equal(formatDocumentDate(result.document.date,result.document.date_precision),'1960');
  assert.equal((await saveDocumentYear(document,'1960-01-01',true,async()=>{throw new Error('called')})).status,'failed');
  assert.equal((await saveDocumentYear(document,'0000',true,async()=>{throw new Error('called')})).status,'failed');
});

test('metadata presenter saves supported document types without mutating the input', async () => {
  const calls = [];
  const result = await saveDocumentType({ ...document, document_type: 'letter' }, 'journal', true, async (...args) => calls.push(args));
  assert.deepEqual(calls, [['document-1', 'journal']]);
  assert.equal(result.status, 'saved');
  assert.equal(result.document.document_type, 'journal');
});

test('metadata presenter trims locations before saving', async () => {
  const calls = [];
  const result = await saveDocumentLocation(document, '  Denver  ', true, async (...args) => calls.push(args));

  assert.deepEqual(calls, [['document-1', 'Denver']]);
  assert.deepEqual(result, { status: 'saved', document: { ...document, location: 'Denver' } });
});

test('metadata presenter does not call the model for unauthorized or empty input', async () => {
  let called = false;
  const save = async () => { called = true; };

  assert.deepEqual(await saveDocumentDate(document, '1960-01-02', false, save), { status: 'ignored' });
  assert.deepEqual(await saveDocumentDate(document, '', true, save), { status: 'ignored' });
  assert.deepEqual(await saveDocumentLocation(document, '   ', true, save), { status: 'ignored' });
  assert.equal(called, false);
});

test('metadata presenter returns actionable fallback errors when a save fails', async () => {
  const result = await saveDocumentLocation(document, 'Denver', true, async () => {
    throw new Error('transport detail');
  });

  assert.equal(result.status, 'failed');
  assert.match(result.message, /could not be saved/i);
  assert.doesNotMatch(result.message, /transport detail/);
});
