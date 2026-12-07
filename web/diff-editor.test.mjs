import { test } from 'node:test';
import assert from 'node:assert/strict';
import { Chunk, getChunks, getOriginalDoc } from '@codemirror/merge';
import { EditorState } from '@codemirror/state';
import { changesFromLines, unifiedDiff } from './dist/diff-editor.js';

const doc = text => EditorState.create({ doc: text }).doc;
// A clock that passes the time limit of the marks after its first call.
const late = () => { let calls = 0; return () => calls++ * 1000; };
const spans = changes => changes.map(change => [change.fromA, change.toA, change.fromB, change.toB]);

// The line numbers, from 1, of each chunk in the old and the new document.
function chunkLines(oldText, newText, lines) {
  const older = doc(oldText), newer = doc(newText);
  const chunks = Chunk.build(older, newer, { override: (a, b) => changesFromLines(oldText, newText, a, b, lines) });
  return chunks.map(chunk => [
    older.lineAt(chunk.fromA).number, older.lineAt(chunk.endA).number,
    newer.lineAt(chunk.fromB).number, newer.lineAt(chunk.endB).number,
  ]);
}

test('the diff of a long file marks only the lines that Git found', () => {
  const lines = Array.from({ length: 6000 }, (_, i) => `Line ${i} of a long synthetic document with a few more words.\n`);
  const changed = Array.from({ length: 12 }, (_, i) => 10 + i * 500);
  const oldText = lines.join('');
  const newText = lines.map((line, i) => changed.includes(i) ? line.replace('words', 'changed words') : line).join('');
  const ranges = changed.map(i => ({ oldFrom: i, oldTo: i + 1, newFrom: i, newTo: i + 1 }));
  assert.ok(oldText.length > 300_000);
  assert.deepEqual(chunkLines(oldText, newText, ranges), changed.map(i => [i + 1, i + 1, i + 1, i + 1]));
  // The mark of changed text covers the new word only.
  const marks = changesFromLines(oldText, newText, oldText, newText, ranges);
  assert.deepEqual(marks.map(change => newText.slice(change.fromB, change.toB)), changed.map(() => 'changed '));
});

test('the lines of Git find the same lines in a document with CRLF or a lone CR', () => {
  // A document has one line break for each CRLF. Git counts the lone CR as text of its line.
  assert.deepEqual(chunkLines('a\r\nb\r\nc\r\n', 'a\r\nB\r\nc\r\n', [{ oldFrom: 1, oldTo: 2, newFrom: 1, newTo: 2 }]), [[2, 2, 2, 2]]);
  assert.deepEqual(chunkLines('p\rq\nr\n', 'p\rq\nR\n', [{ oldFrom: 1, oldTo: 2, newFrom: 1, newTo: 2 }]), [[3, 3, 3, 3]]);
  // A last line without a line break ends at the end of the document.
  assert.deepEqual(chunkLines('a\r\nb', 'a\r\nc', [{ oldFrom: 1, oldTo: 2, newFrom: 1, newTo: 2 }]), [[2, 2, 2, 2]]);
});

test('Unified finds the same lines as Split in a file with a lone CR', () => {
  // Git counts "a\rb" as one line. CodeMirror shows "a" and "b" as two lines.
  const oldText = 'a\rb\nc\n', newText = 'a\rB\nc\n';
  const lines = [{ oldFrom: 0, oldTo: 1, newFrom: 0, newTo: 1 }];
  const state = EditorState.create({ doc: newText, extensions: unifiedDiff(oldText, newText, lines) });
  const original = getOriginalDoc(state);
  const unified = getChunks(state).chunks.map(chunk => [
    original.lineAt(chunk.fromA).number, original.lineAt(chunk.endA).number,
    state.doc.lineAt(chunk.fromB).number, state.doc.lineAt(chunk.endB).number,
  ]);
  assert.deepEqual(unified, [[2, 2, 2, 2]]);
  assert.deepEqual(chunkLines(oldText, newText, lines), unified);
});

test('without the lines of Git, the whole text is one change', () => {
  assert.deepEqual(spans(changesFromLines('', 'new\n', '', 'new\n', null, late())), [[0, 0, 0, 4]]);
  assert.deepEqual(spans(changesFromLines('old\n', '', 'old\n', '', null, late())), [[0, 4, 0, 0]]);
  assert.deepEqual(changesFromLines('same\n', 'same\n', 'same\n', 'same\n', null), []);
});

test('blocks less than 3 characters apart become one block before the marks', () => {
  const oldText = 'a\n\nb\n\nlong line\nc\n', newText = 'A\n\nB\n\nlong line\nC\n';
  const lines = [0, 2, 5].map(line => ({ oldFrom: line, oldTo: line + 1, newFrom: line, newTo: line + 1 }));
  assert.deepEqual(spans(changesFromLines(oldText, newText, oldText, newText, lines, late())), [[0, 5, 0, 5], [16, 18, 16, 18]]);
});

test('a large block and the blocks after the time limit have no marks of changed text', () => {
  const big = 'x '.repeat(2100) + '\n', other = 'y '.repeat(2100) + '\n';
  const block = [{ oldFrom: 0, oldTo: 1, newFrom: 0, newTo: 1 }];
  assert.deepEqual(spans(changesFromLines(big, other, big, other, block)), [[0, big.length, 0, other.length]]);
  const small = 'one two\n', changed = 'one TWO\n';
  assert.deepEqual(spans(changesFromLines(small, changed, small, changed, block)), [[4, 7, 4, 7]]);
  assert.deepEqual(spans(changesFromLines(small, changed, small, changed, block, late())), [[0, 8, 0, 8]]);
});
