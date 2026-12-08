import { test } from 'node:test';
import assert from 'node:assert/strict';
import { sortedBuiltins, toolChoices } from './dist/tool-menu.js';

const tool = (id, name, origin, enabled = true) => ({ id, name, command: id, type: id, origin, profiles: [], defaultProfile: '', enabled, path: '', firstMessage: 'manual' });
const tools = [
  tool('codex', 'Codex', 'builtin'), tool('claude', 'Claude Code', 'builtin'), tool('agy', 'Antigravity', 'builtin', false),
  tool('acme/puppy', 'Code Puppy', 'external'),
];

test('a tool menu has the plugin tools and Shell by name', () => {
  // Shell and external plugins sort with the built-in tools. A tool that is off is no choice.
  assert.deepEqual(toolChoices(tools, true).map(choice => choice.name), ['Claude Code', 'Code Puppy', 'Codex', 'Shell']);
  assert.deepEqual(toolChoices(tools, false).map(choice => choice.id), ['claude', 'acme/puppy', 'codex']);
});

test('the table of Settings sorts the plugin tools by name too', () => {
  assert.deepEqual(sortedBuiltins([{ id: '', name: 'Shell' }, { id: 'codex', name: 'Codex' }, { id: 'agy', name: 'Antigravity' }]).map(choice => choice.name), ['Antigravity', 'Codex', 'Shell']);
});
