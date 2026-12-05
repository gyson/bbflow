import { test } from 'node:test';
import assert from 'node:assert/strict';
import { followKeyboard, hideKeyboard, keyboardHeight, keyboardShown } from './dist/keyboard.js';

test('the keyboard covers the page below the visual viewport', () => {
  // The sizes of an iPhone 17 simulator in Safari.
  assert.equal(keyboardHeight(714, { height: 384, scale: 1 }), 330);
  assert.equal(keyboardHeight(714, { height: 714, scale: 1 }), 0);
  // The visual viewport is higher than the page while the browser toolbar is small.
  assert.equal(keyboardHeight(714, { height: 749, scale: 1 }), 0);
});

test('a low bar is not a keyboard', () => {
  // The bar of a hardware keyboard, and a browser toolbar.
  assert.equal(keyboardHeight(749, { height: 694, scale: 1 }), 0);
  assert.equal(keyboardHeight(749, { height: 600, scale: 1 }), 0);
  assert.equal(keyboardHeight(749, { height: 599, scale: 1 }), 150);
});

test('a zoomed page has no keyboard height', () => {
  assert.equal(keyboardHeight(749, { height: 374, scale: 2 }), 0);
  assert.equal(keyboardHeight(749, { height: 374, scale: 1.005 }), 375);
});

test('no keyboard shows before a page follows it', () => {
  assert.equal(keyboardShown(), false);
});

// The page of the tests below has the sizes of an iPhone 17 simulator in Safari. A text
// field has the focus. The tests run in order, because the module keeps the keyboard
// state of the page.
const page = { listeners: [], blurs: 0 };
const viewport = { height: 714, scale: 1, pageTop: 0, addEventListener: (_, listener) => page.listeners.push(listener) };

class Field {
  blur() {
    page.blurs++;
    globalThis.document.activeElement = null;
  }
}

// Give the visual viewport this height, and send its event to the page.
function viewportHeight(height) {
  viewport.height = height;
  for (const listener of page.listeners) listener();
}

// Let the resolved promises run their callbacks.
const settle = () => new Promise(resolve => setImmediate(resolve));

test('hideKeyboard does not wait without a keyboard', async () => {
  globalThis.HTMLElement = Field;
  globalThis.window = { visualViewport: viewport, addEventListener: (_, listener) => page.listeners.push(listener) };
  globalThis.document = {
    documentElement: { clientHeight: 714, style: { setProperty() {}, removeProperty() {} }, classList: { toggle() {} } },
    activeElement: new Field(),
  };
  followKeyboard();
  assert.equal(keyboardShown(), false);
  await hideKeyboard();
  assert.equal(page.blurs, 0);
});

test('hideKeyboard takes the focus and waits until the keyboard goes away', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  viewportHeight(384);
  assert.equal(keyboardShown(), true);
  document.activeElement = new Field();
  let resolved = 0;
  for (let i = 0; i < 2; i++) void hideKeyboard().then(() => { resolved++; });
  assert.equal(page.blurs, 1);
  // A scroll of the visual viewport while the keyboard shows does not end the wait.
  viewportHeight(384);
  await settle();
  assert.equal(resolved, 0);
  viewportHeight(714);
  await settle();
  assert.equal(resolved, 2);
  assert.equal(keyboardShown(), false);
});

test('hideKeyboard stops the wait after its limit', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  viewportHeight(384);
  let resolved = false;
  void hideKeyboard(1000).then(() => { resolved = true; });
  t.mock.timers.tick(999);
  await settle();
  assert.equal(resolved, false);
  t.mock.timers.tick(1);
  await settle();
  assert.equal(resolved, true);
  assert.equal(keyboardShown(), true);
  viewportHeight(714);
});
