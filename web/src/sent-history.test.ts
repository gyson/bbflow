import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mountPage, node } from './test/page.js';
import type { call, ServerInfo, SentMessage } from './protocol.js';
import { SentHistory, type SentHost, showButton, showMessage, terminalHeadingText } from './sent-history.js';

const terminal = (number: number, status: string, started: string, ended: string) => ({ inputs: {}, number, run: `run-${number}`, tool: number === 2 ? 'Claude' : 'Codex', status, started, ended });
const terminals = [
  terminal(1, 'exited', '2026-11-23T10:00:00Z', '2026-11-23T11:00:00Z'),
  terminal(2, 'stopped', '2026-11-23T11:05:00Z', '2026-11-23T12:00:00Z'),
  terminal(3, 'running', '2026-11-23T12:10:00Z', ''),
];
const first = terminals[0]!, live = terminals[2]!;
const inFirst = '2026-11-23T10:30:00Z', inLive = '2026-11-23T12:30:00Z';

test('the button scrolls the shown terminal to a message that it shows', () => {
  for (const state of ['found', 'current'] as const) {
    const button = showButton(state, terminals, live, inLive);
    assert.equal(button.text, 'Show in terminal');
    assert.equal(button.disabled, false);
  }
});

test('the button names the terminal of a message from another terminal', () => {
  const saved = showButton('missing', terminals, live, inFirst);
  assert.equal(saved.text, 'Show in terminal 1');
  assert.equal(saved.disabled, false);
  assert.match(saved.title, /saved final screen of terminal 1.*Input and Send are off/);
  const back = showButton('missing', terminals, first, inLive);
  assert.equal(back.text, 'Show in terminal 3');
  assert.match(back.title, /^Open terminal 3, the live terminal,/);
  // An ended latest terminal is a saved screen too.
  const ended = terminals.map(item => item === live ? { ...item, status: 'exited', ended: '2026-11-23T13:00:00Z' } : item);
  assert.match(showButton('missing', ended, ended[0], inLive).title, /saved final screen of terminal 3/);
});

test('the button is off when the shown terminal no longer shows its own message', () => {
  const button = showButton('missing', terminals, live, inLive);
  assert.equal(button.text, 'Show in terminal');
  assert.equal(button.disabled, true);
  // Without the terminal list, the view cannot name another terminal.
  assert.equal(showButton('missing', [], undefined, inFirst).disabled, true);
  assert.equal(showButton('missing', terminals, undefined, inFirst).disabled, true);
});

test('a heading names the terminal, its tool, and its status', () => {
  assert.equal(terminalHeadingText(terminals[1]), 'Terminal 2 · Claude · stopped');
  assert.equal(terminalHeadingText({ ...first, tool: '' }), 'Terminal 1 · Unknown tool · exited');
  assert.equal(terminalHeadingText(undefined), 'Unknown terminal');
});

test('after a failed read of the sent messages, the button of a message of the shown terminal reads them again', () => {
  const button = showButton('missing', terminals, live, inLive, true);
  assert.equal(button.text, 'Show in terminal');
  assert.equal(button.disabled, false);
  assert.match(button.title, /could not read the sent messages of this terminal/);
  // A message of another terminal still names its terminal.
  assert.equal(showButton('missing', terminals, live, inFirst, true).text, 'Show in terminal 1');
  assert.equal(showButton('missing', terminals, live, inLive, false).disabled, true);
});

test('a click scrolls the shown terminal, opens another terminal, or reads the sent messages again', () => {
  const calls: string[] = [];
  const host = (found: boolean, unread: boolean): SentHost => ({
    state: () => 'missing', terminals: () => terminals, shown: () => live,
    go: revision => { calls.push(`go ${revision}`); return found; },
    open: (revision, terminal) => calls.push(`open ${revision} in ${terminal.number}`),
    unread: () => unread,
    retry: revision => calls.push(`retry ${revision}`),
  });
  assert.equal(showMessage(host(true, false), { revision: 4, created: inLive }), true);
  assert.equal(showMessage(host(false, false), { revision: 1, created: inFirst }), true);
  assert.equal(showMessage(host(false, true), { revision: 4, created: inLive }), true);
  assert.equal(showMessage(host(false, false), { revision: 4, created: inLive }), false);
  assert.deepEqual(calls, ['go 4', 'go 1', 'open 1 in 1', 'go 4', 'retry 4', 'go 4']);
});

test('Messages prepends older pages and keeps the current row and plain text', async () => {
  mountPage();
  const server: ServerInfo = { pid: 1, executable: '', protocol: 'test', instance: 'test', port: 1234, dataDir: '/fixture' };
  const newest: SentMessage = { revision: 2, text: '<b>new</b>', created: inLive, attachments: [], confirmed: true };
  const older = { ...newest, revision: 1, created: inFirst, confirmed: false, text: '',
    attachments: [{ id: 1, name: 'note.txt', mediaType: 'text/plain', path: '/note.txt', size: 1 }] };
  const pages = [{ messages: [newest], more: true }, { messages: [older], more: false }];
  const send = (async () => pages.shift()!) as typeof call;
  const opened: number[] = [];
  const view = new SentHistory(() => server, {
    terminals: () => terminals, shown: () => live, state: revision => revision === 2 ? 'current' : 'missing',
    go: () => false, open: revision => opened.push(revision), unread: () => false, retry() {},
  }, send);
  view.select('session');
  view.setShown(true);
  await new Promise<void>(resolve => setImmediate(resolve));
  const list = node('sent-list');
  const current = list.querySelector('.current');
  assert.ok(current);
  assert.equal(current.querySelector('.sent-text')?.textContent, newest.text);
  assert.ok(!current.querySelector('b'));
  node('sent-more').click();
  await new Promise<void>(resolve => setImmediate(resolve));
  assert.ok(list.querySelector('.current') === current);
  assert.equal(list.querySelectorAll('.sent-terminal').length, 2);
  assert.equal(list.querySelector('.unconfirmed')?.textContent, 'Not confirmed');
  assert.equal(list.querySelector('.composer-file')?.textContent, 'note.txt');
  assert.equal(list.querySelectorAll('button')[1]?.disabled, true);
  list.querySelector('button')!.click();
  assert.deepEqual(opened, [1]);
  assert.ok(node('sent-more').hidden);
});

test('Messages positions both pages after the fold buttons take up space', async t => {
  mountPage();
  const list = node('sent-list');
  // Simulate 12 lines of text and the extra height of each visible fold control.
  Object.defineProperty(window.HTMLDivElement.prototype, 'scrollHeight', { configurable: true, value: 240 });
  t.after(() => { Reflect.deleteProperty(window.HTMLDivElement.prototype, 'scrollHeight'); });
  const height = () => list.querySelectorAll('.sent-item').length * 160 + list.querySelectorAll('.sent-fold:not([hidden])').length * 35;
  Object.defineProperty(list, 'scrollHeight', { get: height });
  const server: ServerInfo = { pid: 1, executable: '', protocol: 'test', instance: 'test', port: 1234, dataDir: '/fixture' };
  const message: SentMessage = { revision: 2, text: 'line\n'.repeat(12), created: inLive, attachments: [], confirmed: true };
  const pages = [{ messages: [message], more: true }, { messages: [{ ...message, revision: 1 }], more: false }];
  const view = new SentHistory(() => server, {
    terminals: () => [live], shown: () => live, state: () => 'missing',
    go: () => false, open() {}, unread: () => false, retry() {},
  }, (async () => pages.shift()!) as typeof call);
  view.select('session');
  view.setShown(true);
  await new Promise<void>(resolve => setImmediate(resolve));
  assert.equal(list.scrollHeight, 195);
  assert.equal(list.scrollTop, list.scrollHeight);
  list.scrollTop = 0;
  const anchor = list.querySelector<HTMLElement>('.sent-item')!;
  anchor.getBoundingClientRect = () => new window.DOMRect(0, height() - 195 - list.scrollTop, 450, 195);
  node('sent-more').click();
  await new Promise<void>(resolve => setImmediate(resolve));
  assert.equal(list.scrollHeight, 390);
  assert.equal(anchor.getBoundingClientRect().top, 0);
});
