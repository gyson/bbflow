import { test } from 'node:test';
import assert from 'node:assert/strict';
import { sortedBuiltins, toolGroups } from './dist/tool-menu.js';

const tool = (id, name, origin, enabled = true) => ({ id, name, command: id, type: origin === 'custom' ? 'custom' : id, origin, model: '', effort: '', permission: '', enabled, path: '' });
const tools = [
  tool('codex', 'Codex', 'builtin'), tool('claude', 'Claude Code', 'builtin'), tool('agy', 'Antigravity', 'builtin', false),
  tool('acme/puppy', 'Code Puppy', 'external'),
  tool('zeta', 'Zeta script', 'custom'), tool('alpha', 'alpha wrapper', 'custom'), tool('off', 'Off script', 'custom', false),
];

test('a tool menu has built-in and external plugin tools by name, then custom tools in saved order', () => {
  const groups = toolGroups(tools, true);
  // Shell and external plugins sort with the built-in tools. A tool that is off is no choice.
  assert.deepEqual(groups.builtin.map(choice => choice.name), ['Claude Code', 'Code Puppy', 'Codex', 'Shell']);
  assert.deepEqual(groups.custom.map(choice => choice.id), ['zeta', 'alpha']);
  assert.deepEqual(toolGroups(tools, false).builtin.map(choice => choice.id), ['claude', 'acme/puppy', 'codex']);
});

test('the table of Settings sorts the plugin tools by name too', () => {
  assert.deepEqual(sortedBuiltins([{ id: '', name: 'Shell' }, { id: 'codex', name: 'Codex' }, { id: 'agy', name: 'Antigravity' }]).map(choice => choice.name), ['Antigravity', 'Codex', 'Shell']);
});
