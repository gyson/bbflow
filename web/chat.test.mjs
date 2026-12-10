import { test } from 'node:test';
import assert from 'node:assert/strict';
import { messageNode } from './dist/chat.js';

// A small fake DOM: the message uses only these parts of it.
class Node {
  children = []; textContent = ''; className = ''; title = '';
  append(...nodes) { this.children.push(...nodes); }
}
globalThis.document = { createElement: tag => Object.assign(new Node(), { tag }) };

const texts = node => [node.textContent, ...node.children.flatMap(texts)].filter(Boolean);
const message = (confirmed, text = 'Run the tests') => ({ revision: 1, created: '2026-12-10T10:00:00Z', text, attachments: [{ id: 1, name: 'log.txt' }], confirmed });

test('a message without a receipt shows that its delivery is not confirmed', () => {
  const node = messageNode(message(false), '');
  const badge = node.children[0];
  assert.equal(badge.className, 'badge unconfirmed');
  assert.equal(badge.textContent, 'Not confirmed');
  assert.match(badge.title, /receipt/);
  assert.deepEqual(texts(node), ['Not confirmed', 'Run the tests', 'log.txt']);
});

test('a confirmed message has no badge', () => {
  assert.deepEqual(texts(messageNode(message(true), '')), ['Run the tests', 'log.txt']);
});

test('a message that starts with the handoff prompt shows the prompt as a block', () => {
  const node = messageNode(message(true, 'Read the handoff.\n\nRun the tests'), 'Read the handoff.');
  assert.equal(node.children[0].className, 'chat-handoff');
  assert.deepEqual(texts(node), ['Handoff prompt', 'Read the handoff.', 'Run the tests', 'log.txt']);
});
