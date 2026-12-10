import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ChatPages, messageNode } from './dist/chat.js';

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

const turn = number => ({ number, run: `run-${number}` });
const page = (numbers, more) => ({ turns: numbers.map(turn), more });
const numbers = pages => pages.turns.map(item => item.number);

test('a refresh keeps the earlier turns that the view read, without a gap', () => {
  const pages = new ChatPages();
  pages.latest(page([3, 4], true));
  pages.earlier(page([1, 2], false), 3);
  assert.deepEqual([numbers(pages), pages.more], [[1, 2, 3, 4], false]);
  // A new turn moves the latest page.
  pages.latest(page([4, 5], true));
  assert.deepEqual([numbers(pages), pages.more], [[1, 2, 3, 4, 5], false]);
  // After many new turns, the list starts again with the latest page.
  pages.latest(page([9, 10], true));
  assert.deepEqual([numbers(pages), pages.more], [[9, 10], true]);
});

test('an earlier page that does not reach the first turn is out of date', () => {
  const pages = new ChatPages();
  pages.latest(page([3, 4], true));
  pages.earlier(page([1, 2], false), 3);
  // A second read of the same page.
  pages.earlier(page([1, 2], false), 3);
  assert.deepEqual(numbers(pages), [1, 2, 3, 4]);
  // A page that ends before another turn.
  pages.latest(page([7, 8], true));
  pages.earlier(page([1, 2], false), 3);
  assert.deepEqual([numbers(pages), pages.more], [[7, 8], true]);
});
