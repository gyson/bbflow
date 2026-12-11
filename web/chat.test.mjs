import { test } from 'node:test';
import assert from 'node:assert/strict';
import { callTime, ChatPages, detailsNodes, messageNode, runningTime, switchNode, workChoice, workText } from './dist/chat.js';

// A small fake DOM: the chat nodes use only these parts of it.
class Node {
  children = []; textContent = ''; className = ''; title = ''; dataset = {}; attributes = {}; hidden = false; innerHTML = '';
  append(...nodes) { this.children.push(...nodes); }
  setAttribute(name, value) { this.attributes[name] = value; }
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

const at = seconds => new Date(Date.UTC(2026, 11, 10, 10, 0, 0) + seconds * 1000).toISOString();
const call = (start, end) => ({ kind: 'tool', name: 'Bash', input: 'make race', done: end !== undefined, started: at(start), ended: end === undefined ? undefined : at(end) });

test('a tool call shows its time, and a long call stands out', () => {
  assert.deepEqual(callTime(call(0, 0.42), 0), { text: '0.4 s', long: false });
  assert.deepEqual(callTime(call(0, 0.04), 0), { text: '<0.1 s', long: false });
  assert.deepEqual(callTime(call(0, 7.4), 0), { text: '7.4 s', long: true });
  assert.deepEqual(callTime(call(0, 14.6), 0), { text: '15 s', long: true });
  assert.deepEqual(callTime(call(0, 125), 0), { text: '2 min 5 s', long: true });
  // The seconds round before the split into minutes.
  assert.deepEqual(callTime(call(0, 119.8), 0), { text: '2 min 0 s', long: true });
  // A running call counts whole seconds to now.
  assert.deepEqual(callTime(call(10), Date.parse(at(16.8))), { text: '6 s', long: true });
  // A call without times, such as a call that was done in its first line, has no time.
  assert.equal(callTime({ kind: 'tool', name: 'file_change', done: true }, 0), null);
  // A duration that the CLI reported wins over the time between the lines, which can
  // include a wait for an earlier call.
  assert.deepEqual(callTime({ ...call(0, 6.1), durationMs: 3022 }, 0), { text: '3.0 s', long: false });
});

test('a running call stands out when it reaches the time of a long call', () => {
  const classes = new Set();
  const cell = { dataset: { since: at(10) }, textContent: '', classList: { toggle: (name, on) => (on ? classes.add(name) : classes.delete(name)) } };
  runningTime(cell, Date.parse(at(13)));
  assert.equal(cell.textContent, '3 s');
  assert.equal(classes.has('chat-time-long'), false);
  runningTime(cell, Date.parse(at(16)));
  assert.equal(cell.textContent, '6 s');
  assert.equal(classes.has('chat-time-long'), true);
});

const chatTurn = (fields = {}) => ({ number: 1, run: 'run-1', status: 'exited', started: at(0), ended: at(9), tool: 'Codex', toolId: 'codex', toolType: 'codex', steps: [], reply: 'Done.', result: true, durationMs: 9000, ...fields });

test('the work line counts the tool calls, and a turn without steps has only its time', () => {
  const steps = [{ kind: 'thinking', text: 'Look first.' }, call(1, 2), { ...call(3, 4), name: 'Read' }];
  assert.equal(workText(chatTurn({ steps })), 'Worked for 9 s · 2 tool calls: Bash, Read');
  assert.equal(workText(chatTurn()), 'Worked for 9 s');
  assert.equal(workText(chatTurn({ durationMs: undefined })), '');
  assert.equal(workText(chatTurn({ durationMs: 59600 })), 'Worked for 1 min 0 s');
  assert.equal(workText(chatTurn({ ended: '', steps: [call(1)] })), 'Working · 1 tool call: Bash');
});

test('the steps keep the open state that the user chose, also after the end of the turn', () => {
  const choices = new Map();
  // A render opens the steps of a running turn. That is no choice.
  const details = { open: true, dataset: { run: 'run-1', shown: 'true' } };
  workChoice(choices, details);
  assert.equal(choices.has('run-1'), false);
  details.open = false;
  workChoice(choices, details);
  details.open = true;
  workChoice(choices, details);
  assert.equal(choices.get('run-1'), true);
  // After the end, the default is closed, and the choice of the user wins.
  assert.equal(choices.get('run-1') ?? false, true);
});

test('a rule marks each change of tool, with the handoff prompt when the message has it', () => {
  const claude = chatTurn({ tool: 'Claude Code', toolId: 'claude', toolType: 'claude' });
  const codex = chatTurn({ message: { revision: 1, created: at(0), text: 'Read the handoff.\n\nRun the tests', attachments: [], confirmed: true } });
  assert.equal(switchNode(undefined, codex, 'Read the handoff.'), null);
  assert.equal(switchNode(codex, { ...codex, number: 2 }, 'Read the handoff.'), null);
  assert.deepEqual(texts(switchNode(claude, codex, 'Read the handoff.')), ['C', 'Codex', '· new session with the handoff prompt']);
  assert.deepEqual(texts(switchNode(codex, claude, 'Read the handoff.')), ['C', 'Claude Code', '· new session']);
});

test('the details of a turn list only the known choices', () => {
  const [button, list] = detailsNodes(chatTurn({ choices: { model: 'gpt-5.3-codex', effort: '', permission: 'read-only' } }), 'Read Only', false);
  assert.equal(button.attributes['aria-expanded'], 'false');
  assert.equal(button.dataset.tip, 'Codex · gpt-5.3-codex · Read Only · 9 s');
  assert.equal(list.hidden, true);
  assert.deepEqual(texts(list), ['Tool', 'Codex', 'Model', 'gpt-5.3-codex', 'Permissions', 'Read Only', 'Time', '9 s']);
  assert.equal(detailsNodes(chatTurn({ ended: '' }), '', true)[1].hidden, false);
});
