import { test } from 'node:test';
import assert from 'node:assert/strict';
import { clipTop, followCursor, showCursor, showRow, wheelTop } from './dist/terminal-clip.js';

// A terminal of 30 rows with cells of 20 pixels, in a container of 200 pixels.
const view = { contentHeight: 600, height: 200 };
const row = index => ({ ...view, cursorTop: index * 20, cursorBottom: index * 20 + 20 });

test('a lower container shows the last rows when the cursor is in them', () => {
  assert.equal(clipTop(row(29)), 400);
  assert.equal(clipTop(row(20)), 400);
});

test('a lower container shows the cursor row last when the cursor is above the last rows', () => {
  assert.equal(clipTop(row(19)), 200);
  assert.equal(clipTop(row(12)), 60);
});

test('a lower container shows the first rows when the cursor is in them', () => {
  assert.equal(clipTop(row(0)), 0);
  assert.equal(clipTop(row(9)), 0);
});

test('a container that shows all rows does not scroll', () => {
  assert.equal(clipTop({ contentHeight: 200, height: 200, cursorTop: 180, cursorBottom: 200 }), 0);
  assert.equal(clipTop({ contentHeight: 100, height: 200, cursorTop: 0, cursorBottom: 20 }), 0);
});

// A terminal of 30 rows with cells of 20 pixels, in a view of 200 pixels. shift is the
// transform of a finger drag on the screen.
function clipped(cursorY) {
  const screen = {
    clientHeight: 600, offsetTop: 0, shift: 0,
    offsetParent: { getBoundingClientRect: () => ({ top: 100 - container.scrollTop }) },
    getBoundingClientRect: () => ({ top: 100 - container.scrollTop + screen.shift }),
  };
  const container = {
    scrollTop: 0, scrollHeight: 600, clientHeight: 200,
    getBoundingClientRect() { return { top: 100 }; },
    querySelector: () => screen,
  };
  return { container, screen, view: { rows: 30, buffer: { active: { cursorY, viewportY: 100 } } } };
}

test('the shift of a finger drag does not move the shown part', () => {
  // The cursor is on the first of the last rows that the container shows.
  const { container, screen, view } = clipped(20);
  showCursor(container, view);
  assert.equal(container.scrollTop, 400);
  for (const shift of [-16, 16]) {
    screen.shift = shift;
    followCursor(container, view);
    assert.equal(container.scrollTop, 400, `shift ${shift}`);
  }
});

test('a frame and a cursor movement show the cursor row again', () => {
  const { container, view } = clipped(29);
  followCursor(container, view);
  assert.equal(container.scrollTop, 400);
  view.buffer.active.cursorY = 12;
  followCursor(container, view);
  assert.equal(container.scrollTop, 60);
});

test('a frame and a cursor movement keep the part that a drag shows', () => {
  const { container, view } = clipped(29);
  showCursor(container, view);
  assert.equal(container.scrollTop, 400);
  // A drag of the user.
  container.scrollTop = 250;
  followCursor(container, view);
  view.buffer.active.cursorY = 12;
  followCursor(container, view);
  assert.equal(container.scrollTop, 250);
  // Typed input and a change of the view size show the cursor row.
  showCursor(container, view);
  assert.equal(container.scrollTop, 60);
  followCursor(container, view);
  assert.equal(container.scrollTop, 60);
});

test('a drag back to the shown cursor row follows the cursor again', () => {
  const { container, view } = clipped(29);
  showCursor(container, view);
  container.scrollTop = 250;
  followCursor(container, view);
  container.scrollTop = 400;
  view.buffer.active.cursorY = 12;
  followCursor(container, view);
  assert.equal(container.scrollTop, 60);
});

test('a jump shows its row first, or the last rows when the row is in them', () => {
  const { container, view } = clipped(29);
  showRow(container, view, 100);
  assert.equal(container.scrollTop, 0);
  showRow(container, view, 107);
  assert.equal(container.scrollTop, 140);
  showRow(container, view, 125);
  assert.equal(container.scrollTop, 400);
});

test('a frame keeps the part that a jump shows, and typed input shows the cursor row again', () => {
  const { container, view } = clipped(29);
  showCursor(container, view);
  assert.equal(container.scrollTop, 400);
  showRow(container, view, 105);
  followCursor(container, view);
  assert.equal(container.scrollTop, 100);
  showCursor(container, view);
  assert.equal(container.scrollTop, 400);
});

test('a jump does not scroll a container that shows all rows', () => {
  const { container, view } = clipped(29);
  container.scrollHeight = 200;
  showRow(container, view, 110);
  assert.equal(container.scrollTop, 0);
});

test('a higher container that moved the shown part to its end follows the cursor', () => {
  const { container, view } = clipped(29);
  showCursor(container, view);
  assert.equal(container.scrollTop, 400);
  // The container gets higher, and the browser moves the position to its new end.
  container.clientHeight = 300;
  container.scrollTop = 300;
  view.buffer.active.cursorY = 12;
  followCursor(container, view);
  assert.equal(container.scrollTop, 0);
});

test('a wheel first moves the shown part of a lower container, then leaves the history to xterm.js', () => {
  assert.equal(wheelTop(400, 400, -50), 350);
  assert.equal(wheelTop(10, 400, -50), 0);
  assert.equal(wheelTop(0, 400, -50), undefined);
  assert.equal(wheelTop(380, 400, 50), 400);
  assert.equal(wheelTop(400, 400, 50), undefined);
  // A container that shows all rows does not move.
  assert.equal(wheelTop(0, 0, 50), undefined);
});
