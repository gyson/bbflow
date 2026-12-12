import { test } from 'node:test';
import assert from 'node:assert/strict';
import xterm from '@xterm/xterm';
import { noteEvent, onTerminalInput } from './dist/terminal-input.js';
import { KeyBar, controlData, keyData } from './dist/key-bar.js';

class Node {
  children = [];
  attributes = {};
  listeners = {};
  disabled = false;
  append(node) { this.children.push(node); }
  setAttribute(name, value) { this.attributes[name] = value; }
  addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener); }
  querySelectorAll() { return this.children; }
  // A disabled button gets no click.
  click() { if (!this.disabled) this.onclick(); }
  fire(type) { for (const listener of this.listeners[type] ?? []) listener({ preventDefault() {} }); }
}

const write = (view, data) => new Promise(resolve => view.write(data, resolve));

// open makes a terminal with its key bar. sent has the text of each input, with a mark
// for a report.
function open(t, options) {
  const original = Object.getOwnPropertyDescriptor(globalThis, 'document');
  Object.defineProperty(globalThis, 'document', { value: { createElement: () => new Node() }, configurable: true });
  const view = new xterm.Terminal({ cols: 20, rows: 5, ...options });
  let focused = 0;
  view.focus = () => { focused++; };
  const bar = new Node();
  const keys = new KeyBar(bar, () => view);
  const sent = [];
  onTerminalInput(view, input => { sent.push((input.report ? 'report ' : '') + String.fromCharCode(...input.data)); return true; }, data => keys.typed(data));
  keys.setEnabled(!view.options.disableStdin);
  t.after(() => {
    view.dispose();
    if (original) Object.defineProperty(globalThis, 'document', original);
    else delete globalThis.document;
  });
  const key = label => bar.children.find(button => button.attributes['aria-label'] === label);
  return { view, bar, keys, sent, key, focused: () => focused };
}

test('each key has the input of the same key of a keyboard', () => {
  const data = key => keyData(key, false);
  assert.deepEqual(['escape', 'tab', 'back-tab', 'enter'].map(data), ['\x1b', '\t', '\x1b[Z', '\r']);
  assert.deepEqual(['up', 'down', 'right', 'left'].map(data), ['\x1b[A', '\x1b[B', '\x1b[C', '\x1b[D']);
  assert.deepEqual(['up', 'down', 'right', 'left'].map(key => keyData(key, true)), ['\x1bOA', '\x1bOB', '\x1bOC', '\x1bOD']);
  assert.equal(keyData('enter', true), '\r');
});

test('Ctrl gives the control character of one typed character', () => {
  assert.deepEqual(['c', 'C', 'd', 'z', '@', '[', '\\', ']', '^', '_', ' ', '?'].map(controlData),
    ['\x03', '\x03', '\x04', '\x1a', '\x00', '\x1b', '\x1c', '\x1d', '\x1e', '\x1f', '\x00', '\x7f']);
  // Other data stays as it is.
  assert.deepEqual(['1', 'é', 'cd', '\x1b[A', ''].map(controlData), ['1', 'é', 'cd', '\x1b[A', '']);
  // The capital form of these letters starts with an ASCII letter.
  assert.deepEqual(['ß', 'ı', 'ŉ', 'ǰ'].map(controlData), ['ß', 'ı', 'ŉ', 'ǰ']);
});

test('the bar has one button for each key, in order', t => {
  const { bar } = open(t);
  assert.deepEqual(bar.children.map(button => button.textContent), ['Esc', 'Tab', '⇧Tab', 'Ctrl', '←', '↑', '↓', '→', '⏎']);
  assert.deepEqual(bar.children.map(button => button.type), Array(9).fill('button'));
});

test('a tap sends the key through the input of the terminal', t => {
  const { sent, key, focused } = open(t);
  for (const label of ['Escape', 'Tab', 'Shift+Tab', 'Left', 'Up', 'Down', 'Right', 'Enter']) key(label).click();
  assert.deepEqual(sent, ['\x1b', '\t', '\x1b[Z', '\x1b[D', '\x1b[A', '\x1b[B', '\x1b[C', '\r']);
  assert.equal(focused(), 0, 'a key does not move the focus');
});

test('the arrow keys follow the cursor key mode of the application', async t => {
  const { view, sent, key } = open(t);
  await write(view, '\x1b[?1h');
  key('Up').click();
  await write(view, '\x1b[?1l');
  key('Up').click();
  assert.deepEqual(sent, ['\x1bOA', '\x1b[A']);
});

test('a terminal with its input off gets no key', t => {
  const { view, keys, bar, sent, key } = open(t, { disableStdin: true });
  assert.deepEqual(bar.children.map(button => button.disabled), Array(9).fill(true));
  key('Enter').click();
  // xterm.js also sends no input when a key is on by error.
  keys.setEnabled(true);
  key('Enter').click();
  assert.deepEqual(sent, []);
  view.options.disableStdin = false;
  key('Enter').click();
  assert.deepEqual(sent, ['\r']);
});

test('Ctrl applies to the next typed character and gives the focus to the terminal', t => {
  const { view, sent, key, focused } = open(t);
  const control = key('Control');
  control.click();
  assert.equal(control.attributes['aria-pressed'], 'true');
  assert.equal(focused(), 1);
  view.input('c');
  assert.equal(control.attributes['aria-pressed'], 'false');
  view.input('c');
  assert.deepEqual(sent, ['\x03', 'c']);
});

test('a report does not use Ctrl', async t => {
  const { view, sent, key } = open(t);
  await write(view, '\x1b[?1004h');
  key('Control').click();
  // The focus of the terminal makes a focus report.
  const target = new EventTarget();
  target.addEventListener('focus', event => { noteEvent(event); view.input('\x1b[I', false); });
  target.dispatchEvent(new Event('focus'));
  view.input('d');
  assert.deepEqual(sent, ['report \x1b[I', '\x04']);
});

test('a second tap on Ctrl, a key of the bar, and input that goes off turn Ctrl off', t => {
  const { view, keys, sent, key } = open(t);
  const control = key('Control');
  control.click();
  control.click();
  view.input('c');
  control.click();
  key('Up').click();
  view.input('c');
  control.click();
  keys.setEnabled(false);
  assert.equal(control.attributes['aria-pressed'], 'false');
  keys.setEnabled(true);
  view.input('c');
  // A paste with Ctrl stays as it is, and Ctrl goes off.
  control.click();
  view.input('cd');
  view.input('c');
  assert.deepEqual(sent, ['c', '\x1b[A', 'c', 'c', 'cd', 'c']);
});

test('a held arrow key repeats, and its release sends no other key', t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const { sent, key } = open(t);
  const down = key('Down');
  down.onpointerdown();
  t.mock.timers.tick(399);
  assert.deepEqual(sent, [], 'a short touch sends its key at the click');
  t.mock.timers.tick(1);
  t.mock.timers.tick(80);
  t.mock.timers.tick(80);
  assert.deepEqual(sent, Array(3).fill('\x1b[B'));
  down.fire('pointerup');
  down.click();
  t.mock.timers.tick(1000);
  assert.deepEqual(sent, Array(3).fill('\x1b[B'));
  // The next tap sends one key.
  down.onpointerdown();
  down.fire('pointerup');
  down.click();
  t.mock.timers.tick(1000);
  assert.deepEqual(sent, Array(4).fill('\x1b[B'));
});

test('a hold that ends without a click does not drop the next tap', t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const { sent, key } = open(t);
  const up = key('Up');
  up.onpointerdown();
  t.mock.timers.tick(400);
  // The finger left the key, so the browser sends no click.
  up.fire('pointerleave');
  up.onpointerdown();
  up.fire('pointerup');
  up.click();
  assert.deepEqual(sent, Array(2).fill('\x1b[A'));
});

test('a hold that ends without a click does not drop the tap on another key', t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  for (const end of ['pointercancel', 'pointerleave']) {
    const { sent, key } = open(t);
    const down = key('Down');
    down.onpointerdown();
    t.mock.timers.tick(400);
    down.fire(end);
    key('Enter').click();
    assert.deepEqual(sent, ['\x1b[B', '\r'], end);
  }
});

test('a click of another key does not use up the click of a hold', t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const { sent, key } = open(t);
  const down = key('Down');
  down.onpointerdown();
  t.mock.timers.tick(400);
  // The release comes on the key, so its click follows.
  down.fire('pointerup');
  down.fire('pointerleave');
  down.click();
  key('Enter').click();
  assert.deepEqual(sent, ['\x1b[B', '\r']);
});

test('input that goes off stops a held key', t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const { keys, sent, key } = open(t);
  key('Up').onpointerdown();
  t.mock.timers.tick(400);
  keys.setEnabled(false);
  t.mock.timers.tick(1000);
  assert.deepEqual(sent, ['\x1b[A']);
});

test('Tab does not repeat', t => {
  const { key } = open(t);
  assert.equal(key('Tab').onpointerdown, undefined);
});

test('an added button is not a key of the terminal', t => {
  const { view, keys, bar, sent, key } = open(t);
  let runs = 0;
  const button = keys.add('✎', 'Message editor', () => { runs++; });
  assert.equal(bar.children.at(-1), button);
  assert.equal(button.attributes['aria-label'], 'Message editor');
  keys.setEnabled(false);
  assert.equal(button.disabled, false, 'the button stays on while the keys are off');
  keys.setEnabled(true);
  // Its tap turns Ctrl off and sends no key.
  key('Control').click();
  button.click();
  assert.equal(runs, 1);
  assert.equal(key('Control').attributes['aria-pressed'], 'false');
  view.input('c');
  assert.deepEqual(sent, ['c']);
});
