import type { Terminal } from '@xterm/xterm';

// While the on-screen keyboard shows, a terminal keeps its PTY size. The session
// terminal also keeps its rows when the text of the message editor gets more lines. A
// new size at each of these changes would make the terminal application draw its
// screen again, and the recording keeps that output. Thus the container is lower than
// the terminal and shows a part of its rows.

// Return the scroll position of a container that is lower than its terminal. All
// values are in CSS pixels from the top of the container content. The container shows
// the last rows. When the cursor is above them, the cursor row is the last shown row.
export function clipTop(value: { cursorTop: number; cursorBottom: number; contentHeight: number; height: number }): number {
  const last = Math.max(0, value.contentHeight - value.height);
  return value.cursorTop >= last ? last : Math.max(0, Math.round(value.cursorBottom - value.height));
}

// The scroll position that showCursor gave to each container. Another position comes
// from a drag of the user.
const positions = new WeakMap<HTMLElement, number>();

// showCursor scrolls a container that is lower than its terminal to the part with the
// cursor row. It has no effect on a container that shows all rows.
export function showCursor(container: HTMLElement, view: Terminal): void {
  const screen = container.querySelector('.xterm-screen');
  if (!screen || container.scrollHeight <= container.clientHeight) return;
  const cell = screen.clientHeight / view.rows;
  const top = screen.getBoundingClientRect().top - container.getBoundingClientRect().top + container.scrollTop;
  const cursorTop = top + view.buffer.active.cursorY * cell;
  container.scrollTop = clipTop({ cursorTop, cursorBottom: cursorTop + cell, contentHeight: container.scrollHeight, height: container.clientHeight });
  positions.set(container, container.scrollTop);
}

// showRow scrolls a container that is lower than its terminal to the part with a row of
// the buffer, after a jump to that row. The row is the first shown row, or the part ends
// with the last rows. followCursor then keeps this part, as after a drag.
export function showRow(container: HTMLElement, view: Terminal, row: number): void {
  const screen = container.querySelector('.xterm-screen');
  if (!screen || container.scrollHeight <= container.clientHeight) return;
  const index = Math.max(0, row - view.buffer.active.viewportY);
  container.scrollTop = Math.min(container.scrollHeight - container.clientHeight, Math.round(index * screen.clientHeight / view.rows));
}

// followCursor does the work of showCursor after a frame or a cursor movement. It keeps
// the part that a drag of the user shows. Many terminal applications write output and
// move the cursor all the time, and the user could not read other rows.
export function followCursor(container: HTMLElement, view: Terminal): void {
  const position = positions.get(container);
  // A higher container moves a later position to its last position. That is not a drag.
  const last = container.scrollHeight - container.clientHeight;
  const moved = position !== undefined && position > last && container.scrollTop >= last - 1;
  if (position === undefined || moved || Math.abs(container.scrollTop - position) < 1) showCursor(container, view);
}
