import { test } from 'node:test';
import assert from 'node:assert/strict';
import { Chunk } from '@codemirror/merge';
import { Text } from '@codemirror/state';
import { diffConfig } from './dist/diff-editor.js';

test('the diff of a long file with changes far apart marks only the changed lines', () => {
  const lines = Array.from({ length: 6000 }, (_, i) => `Line ${i} of a long synthetic document with a few more words.`);
  const changed = Array.from({ length: 12 }, (_, i) => 10 + i * 500);
  const older = Text.of(lines);
  const newer = Text.of(lines.map((line, i) => changed.includes(i) ? `${line} Changed.` : line));
  assert.ok(older.length > 300_000);
  const chunks = Chunk.build(older, newer, diffConfig);
  const rows = chunks.map(chunk => [
    older.lineAt(chunk.fromA).number, older.lineAt(chunk.endA).number,
    newer.lineAt(chunk.fromB).number, newer.lineAt(chunk.endB).number,
  ]);
  assert.deepEqual(rows, changed.map(i => [i + 1, i + 1, i + 1, i + 1]));
});
