import { test } from 'node:test';
import assert from 'node:assert/strict';
import { setPlugins } from './dist/plugins.js';
import { ToolCards, badgeColor, toolDetail } from './dist/tool-cards.js';

// A small fake DOM: the cards use only these parts of it.
class Node {
  children = []; attributes = {}; textContent = ''; disabled = false; className = ''; type = '';
  replaceChildren(...nodes) { this.children = nodes; }
  setAttribute(key, value) { this.attributes[key] = value; }
  getAttribute(key) { return this.attributes[key] ?? null; }
  contains(node) { return node === this || this.children.some(child => child.contains?.(node)); }
  focus() { globalThis.document.activeElement = this; }
}
globalThis.document = { createElement: () => new Node(), activeElement: null };

const plugins = [
  { id: 'claude', name: 'Claude Code', origin: 'builtin', program: 'claude', hasSession: true, models: { source: 'static', effort: { style: 'separate' } }, permissions: [{ value: 'auto', label: 'Auto' }] },
  { id: 'demo/agent', name: 'Demo agent', origin: 'external', program: 'demo', hasSession: true },
];
const tool = (id, type, name, profiles = [], defaultProfile = '') => ({ id, type, name, command: type, origin: 'builtin', profiles, defaultProfile, enabled: true, path: '', firstMessage: 'argument' });
const claude = tool('builtin-claude', 'claude', 'Claude Code', [{ id: 'daily', name: 'Daily', model: 'opus', effort: 'high', permission: 'auto' }], 'daily');
const demo = tool('plugin-demo/agent', 'demo/agent', 'Demo agent');
const none = { model: '', effort: '', permission: '' };

test('a tool keeps the color of its badge, and Shell is gray', () => {
  assert.equal(badgeColor('claude'), badgeColor('claude'));
  assert.notEqual(badgeColor('claude'), badgeColor('codex'));
  assert.equal(badgeColor('demo/agent'), badgeColor('demo/agent'));
  assert.equal(badgeColor(''), '#666a70');
});

test('a card shows the choices of the selected tool and the default profile of another', () => {
  setPlugins(plugins, 1);
  assert.equal(toolDetail(claude, true, { model: 'sonnet', effort: '', permission: 'auto' }), 'sonnet · Auto');
  assert.equal(toolDetail(claude, false, none), 'Daily');
  assert.equal(toolDetail({ ...claude, defaultProfile: '' }, false, none), 'CLI defaults');
  assert.equal(toolDetail(demo, true, none), 'No options');
  assert.equal(toolDetail(undefined, true, none), 'No options');
});

test('one click on a card picks its tool, and a refresh with the same content keeps the cards', () => {
  setPlugins(plugins, 2);
  const root = new Node(), picked = [];
  const cards = new ToolCards(root, id => picked.push(id));
  const choices = [{ id: 'builtin-claude', name: 'Claude Code', type: 'claude', tool: claude }, { id: '', name: 'Shell', type: '' }, { id: 'gone', name: 'Old (saved command)', type: 'old', disabled: true }];
  cards.show(choices, 'builtin-claude', { model: 'opus', effort: 'high', permission: 'auto' });
  const [first, shell, gone] = root.children;
  assert.deepEqual(root.children.map(card => card.getAttribute('aria-pressed')), ['true', 'false', 'false']);
  assert.equal(shell.children[0].textContent, '$');
  assert.equal(gone.disabled, true);
  // The selected card stays selected. Another card selects its tool.
  first.onclick();
  shell.onclick();
  assert.deepEqual(picked, ['']);
  cards.show(choices, 'builtin-claude', { model: 'opus', effort: 'high', permission: 'auto' });
  assert.equal(root.children[0], first);
  // A blocked view turns each card off.
  cards.show(choices, 'builtin-claude', { model: 'opus', effort: 'high', permission: 'auto' }, true);
  assert.ok(root.children.every(card => card.disabled));
});
